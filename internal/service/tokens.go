package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

const (
	apiTokenPrefix      = "ed_"
	apiTokenRawBytes    = 32
	apiTokenNameMaxLen  = 80
	apiTokenPrefixLen   = 10
	apiTokenUseThrottle = 5 * time.Minute
)

// TokenService manages hashed API tokens used by Bearer-authenticated clients.
type TokenService struct {
	db *db.DB
}

// NewTokenService builds a TokenService backed by d.
func NewTokenService(d *db.DB) *TokenService {
	return &TokenService{db: d}
}

// CreateToken mints a new API token, stores only its SHA-256 hash, and returns
// the token record plus a plaintext value that can never be retrieved again.
// A non-nil userID binds the token to a local account.
func (s *TokenService) CreateToken(ctx context.Context, name string, userID *int64) (model.APIToken, string, error) {
	return s.CreateTokenTx(ctx, s.db, name, userID)
}

// CreateTokenTx mints a token on exec so callers that already hold a write
// transaction (such as device-code approval) insert it atomically. userID may
// be nil for tokens that are not bound to a local account.
func (s *TokenService) CreateTokenTx(ctx context.Context, exec db.DBTX, name string, userID *int64) (model.APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > apiTokenNameMaxLen {
		return model.APIToken{}, "", ErrInvalidInput
	}

	raw := make([]byte, apiTokenRawBytes)
	if _, err := rand.Read(raw); err != nil {
		return model.APIToken{}, "", fmt.Errorf("generate api token: %w", err)
	}
	plaintext := apiTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)

	token := model.APIToken{
		Name:        name,
		TokenPrefix: plaintext[:apiTokenPrefixLen],
	}
	if err := exec.WriteQueryRow(ctx, `
		INSERT INTO api_tokens (name, token_prefix, token_hash, user_id)
		VALUES (?, ?, ?, ?)
		RETURNING id, created_at`,
		token.Name, token.TokenPrefix, hashToken(plaintext), userID).
		Scan(&token.ID, db.ScanTime(&token.CreatedAt)); err != nil {
		return model.APIToken{}, "", fmt.Errorf("insert api token: %w", err)
	}
	return token, plaintext, nil
}

// ListTokens returns token metadata newest first, never hashes or plaintext.
// A positive userID limits the result to that user's tokens plus legacy
// tokens that predate the user_id migration.
func (s *TokenService) ListTokens(ctx context.Context, userID int64) ([]model.APIToken, error) {
	query := `
		SELECT id, name, token_prefix, created_at, last_used_at
		FROM api_tokens`
	args := []any{}
	if userID > 0 {
		query += ` WHERE user_id = ? OR user_id IS NULL`
		args = append(args, userID)
	}
	query += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	defer rows.Close()

	tokens := []model.APIToken{}
	for rows.Next() {
		var token model.APIToken
		if err := rows.Scan(&token.ID, &token.Name, &token.TokenPrefix,
			db.ScanTime(&token.CreatedAt), db.ScanNullTime(&token.LastUsedAt)); err != nil {
			return nil, fmt.Errorf("scan api token: %w", err)
		}
		tokens = append(tokens, token)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate api tokens: %w", err)
	}
	return tokens, nil
}

// DeleteToken revokes the token with the given id. A positive userID limits
// the deletion to that user's tokens plus legacy tokens with no owner.
func (s *TokenService) DeleteToken(ctx context.Context, id, userID int64) error {
	query := `DELETE FROM api_tokens WHERE id = ?`
	args := []any{id}
	if userID > 0 {
		query += ` AND (user_id = ? OR user_id IS NULL)`
		args = append(args, userID)
	}
	result, err := s.db.Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("delete api token: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete api token rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// VerifyToken reports whether plaintext matches a stored token. A successful
// verification records last_used_at at most once every five minutes.
func (s *TokenService) VerifyToken(ctx context.Context, plaintext string) (bool, error) {
	if plaintext == "" || !strings.HasPrefix(plaintext, apiTokenPrefix) {
		return false, nil
	}

	var id int64
	var lastUsed *time.Time
	err := s.db.QueryRow(ctx,
		`SELECT id, last_used_at FROM api_tokens WHERE token_hash = ?`, hashToken(plaintext)).
		Scan(&id, db.ScanNullTime(&lastUsed))
	if errors.Is(err, db.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up api token: %w", err)
	}

	if lastUsed == nil || time.Since(*lastUsed) > apiTokenUseThrottle {
		if _, err := s.db.Exec(ctx,
			`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, db.Now(), id); err != nil {
			return false, fmt.Errorf("update api token last used: %w", err)
		}
	}
	return true, nil
}

// hashToken returns the lowercase hex SHA-256 of plaintext.
func hashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}
