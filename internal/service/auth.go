package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// ErrUnauthorized reports credentials that do not match a known user.
var ErrUnauthorized = errors.New("unauthorized")

// ErrAmbiguousUser reports a password reset that omitted a username while
// more than one user exists, so the target account cannot be inferred.
var ErrAmbiguousUser = errors.New("multiple users exist; specify --username")

const (
	sessionSecretKey = "session_secret"
	passwordMinBytes = 8
	passwordMaxBytes = 72 // bcrypt ignores input beyond 72 bytes
	usernameMaxLen   = 40
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// dummyPasswordHash is a bcrypt hash of an unrelated password. Unknown
// usernames are checked against it so failed logins take the same bcrypt time
// whether or not the username exists.
var dummyPasswordHash = []byte("$2a$10$5ueCxeAd4uEIHiyTJNgv/.SQ70ymCWTxUfQohESLywZVAulJ86bjy")

// AuthService manages database-backed user accounts and password credentials.
type AuthService struct {
	db *db.DB
}

// NewAuthService builds an AuthService backed by d.
func NewAuthService(d *db.DB) *AuthService {
	return &AuthService{db: d}
}

// EnsureSessionSecret returns the persistent session signing secret, creating
// it once when absent. Concurrent first boots converge on the stored value.
func (s *AuthService) EnsureSessionSecret(ctx context.Context) (string, error) {
	var secret string
	query := `SELECT value FROM app_settings WHERE key = ?`
	err := s.db.QueryRow(ctx, query, sessionSecretKey).Scan(&secret)
	if err == nil {
		return secret, nil
	}
	if !errors.Is(err, db.ErrNoRows) {
		return "", fmt.Errorf("read session secret: %w", err)
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate session secret: %w", err)
	}
	if _, err := s.db.Exec(ctx,
		`INSERT OR IGNORE INTO app_settings (key, value) VALUES (?, ?)`,
		sessionSecretKey, hex.EncodeToString(raw)); err != nil {
		return "", fmt.Errorf("store session secret: %w", err)
	}
	// Re-select so racing callers all return the row that won the insert.
	if err := s.db.QueryRow(ctx, query, sessionSecretKey).Scan(&secret); err != nil {
		return "", fmt.Errorf("read stored session secret: %w", err)
	}
	return secret, nil
}

// UserCount returns the number of local user accounts.
func (s *AuthService) UserCount(ctx context.Context) (int, error) {
	return countUsers(ctx, s.db)
}

// PasskeyCount returns the number of enrolled passkeys across all users.
func (s *AuthService) PasskeyCount(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM passkeys`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count passkeys: %w", err)
	}
	return count, nil
}

// GetUserByID returns the user with id, or ErrNotFound.
func (s *AuthService) GetUserByID(ctx context.Context, id int64) (*model.User, error) {
	user, _, err := s.getUser(ctx, s.db, `WHERE id = ?`, id)
	return user, err
}

// GetUserByUsername returns the user whose username matches case-insensitively.
func (s *AuthService) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	user, _, err := s.getUser(ctx, s.db, `WHERE lower(username) = ?`, normalizeUsername(username))
	return user, err
}

// SetupOwner creates the first owner account. It returns ErrConflict when any
// user already exists, so onboarding can never run twice.
func (s *AuthService) SetupOwner(ctx context.Context, username, password string) (*model.User, error) {
	username = normalizeUsername(username)
	if !validUsername(username) || !validPassword(password) {
		return nil, ErrInvalidInput
	}
	// Fast-path check on the read pool so post-setup requests do not burn
	// bcrypt work; the write transaction re-checks atomically below.
	if count, err := countUsers(ctx, s.db); err != nil {
		return nil, err
	} else if count > 0 {
		return nil, ErrConflict
	}
	// Hash before opening the write transaction so the lock is held only for
	// the existence check and insert.
	hash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin setup transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	count, err := countUsers(ctx, tx)
	if err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, ErrConflict
	}

	var user model.User
	if err := tx.WriteQueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, session_version)
		VALUES (?, ?, 'owner', 1)
		RETURNING id, username, display_name, role, session_version, created_at, updated_at`,
		username, hash).Scan(&user.ID, &user.Username, &user.DisplayName, &user.Role,
		&user.SessionVersion, db.ScanTime(&user.CreatedAt), db.ScanTime(&user.UpdatedAt)); err != nil {
		return nil, fmt.Errorf("insert owner: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit setup: %w", err)
	}
	return &user, nil
}

// AuthenticatePassword verifies password against the stored bcrypt hash. An
// empty username selects the only user when exactly one exists.
func (s *AuthService) AuthenticatePassword(ctx context.Context, username, password string) (*model.User, error) {
	user, hash, err := s.resolveUser(ctx, username)
	if err != nil {
		if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrInvalidInput) && !errors.Is(err, ErrAmbiguousUser) {
			return nil, err
		}
		// Unknown user: burn the same bcrypt time as a wrong password.
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		return nil, ErrUnauthorized
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return nil, ErrUnauthorized
	}
	return user, nil
}

// ChangePassword verifies the current password before storing newPassword and
// invalidating every existing session of the user.
func (s *AuthService) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) (*model.User, error) {
	if !validPassword(newPassword) {
		return nil, ErrInvalidInput
	}
	_, hash, err := s.getUser(ctx, s.db, `WHERE id = ?`, userID)
	if err != nil {
		return nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(currentPassword)); err != nil {
		return nil, ErrUnauthorized
	}
	return s.storePassword(ctx, userID, newPassword)
}

// ResetPassword replaces a user's password without the current one, for the
// edition reset-password CLI. An empty username selects the only user.
func (s *AuthService) ResetPassword(ctx context.Context, username, newPassword string) (*model.User, error) {
	if !validPassword(newPassword) {
		return nil, ErrInvalidInput
	}
	user, _, err := s.resolveUser(ctx, username)
	if err != nil {
		return nil, err
	}
	return s.storePassword(ctx, user.ID, newPassword)
}

// BumpSessionVersion invalidates every existing session cookie of the user.
func (s *AuthService) BumpSessionVersion(ctx context.Context, userID int64) error {
	result, err := s.db.Exec(ctx,
		`UPDATE users SET session_version = session_version + 1, updated_at = ? WHERE id = ?`,
		db.Now(), userID)
	if err != nil {
		return fmt.Errorf("bump session version: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("bump session version rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// resolveUser selects a user by username, or the only user when username is
// empty. More than one user with an empty username is ErrAmbiguousUser.
func (s *AuthService) resolveUser(ctx context.Context, username string) (*model.User, string, error) {
	if username = normalizeUsername(username); username != "" {
		return s.getUser(ctx, s.db, `WHERE lower(username) = ?`, username)
	}
	count, err := countUsers(ctx, s.db)
	if err != nil {
		return nil, "", err
	}
	switch {
	case count == 0:
		return nil, "", ErrNotFound
	case count > 1:
		return nil, "", ErrAmbiguousUser
	}
	return s.getUser(ctx, s.db, `ORDER BY id LIMIT 1`)
}

// userColumns selects the public user fields plus the password hash. The
// passkey count is derived so list views never expose key material.
const userColumns = `
	SELECT id, username, display_name, role, session_version,
	       (SELECT count(*) FROM passkeys WHERE user_id = users.id),
	       created_at, updated_at, password_hash
	FROM users`

// getUser loads one user matching where and returns it with its password hash.
func (s *AuthService) getUser(ctx context.Context, q db.Querier, where string, args ...any) (*model.User, string, error) {
	var (
		user model.User
		hash string
	)
	err := q.QueryRow(ctx, userColumns+" "+where, args...).Scan(
		&user.ID, &user.Username, &user.DisplayName, &user.Role, &user.SessionVersion,
		&user.PasskeyCount, db.ScanTime(&user.CreatedAt), db.ScanTime(&user.UpdatedAt), &hash)
	if errors.Is(err, db.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("load user: %w", err)
	}
	return &user, hash, nil
}

// storePassword hashes newPassword, writes it, bumps session_version, and
// returns the updated user.
func (s *AuthService) storePassword(ctx context.Context, userID int64, newPassword string) (*model.User, error) {
	hash, err := hashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `
		UPDATE users
		SET password_hash = ?, session_version = session_version + 1, updated_at = ?
		WHERE id = ?`, hash, db.Now(), userID); err != nil {
		return nil, fmt.Errorf("update password: %w", err)
	}
	user, _, err := s.getUser(ctx, s.db, `WHERE id = ?`, userID)
	return user, err
}

func countUsers(ctx context.Context, q db.Querier) (int, error) {
	var count int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return count, nil
}

func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func validUsername(username string) bool {
	return len(username) >= 1 && len(username) <= usernameMaxLen && usernamePattern.MatchString(username)
}

func validPassword(password string) bool {
	return len(password) >= passwordMinBytes && len(password) <= passwordMaxBytes
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}
