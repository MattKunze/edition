package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// Device authorization errors are the RFC 8628 token endpoint error codes.
var (
	ErrDeviceAuthPending  = errors.New("authorization_pending")
	ErrDeviceSlowDown     = errors.New("slow_down")
	ErrDeviceAccessDenied = errors.New("access_denied")
	ErrDeviceExpired      = errors.New("expired_token")
	ErrDeviceInvalidGrant = errors.New("invalid_grant")
)

const (
	deviceCodeTTL          = 10 * time.Minute
	defaultPollIntervalSec = 5
	slowDownStepSec        = 5
	maxPollIntervalSec     = 30
	deviceUserCodeLen      = 8
	deviceClientNameMaxLen = 80
	userCodeAlphabet       = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

// DeviceAuthService implements the RFC 8628 device authorization grant.
type DeviceAuthService struct {
	db        *db.DB
	tokens    *TokenService
	publicURL string
	now       func() time.Time
}

func NewDeviceAuthService(d *db.DB, tokens *TokenService, publicURL string) *DeviceAuthService {
	return &DeviceAuthService{db: d, tokens: tokens, publicURL: publicURL, now: time.Now}
}

func (s *DeviceAuthService) WithClock(now func() time.Time) *DeviceAuthService {
	s.now = now
	return s
}

// Start creates a device authorization request. Only the SHA-256 hash of the
// device code is stored; the plaintext is returned to the caller once.
func (s *DeviceAuthService) Start(ctx context.Context, clientName, fallbackBaseURL string) (model.DeviceAuthStart, error) {
	clientName = strings.TrimSpace(clientName)
	if clientName == "" || utf8.RuneCountInString(clientName) > deviceClientNameMaxLen {
		return model.DeviceAuthStart{}, ErrInvalidInput
	}
	now := s.now().UTC()
	if _, err := s.db.Exec(ctx, `DELETE FROM device_auth_codes WHERE expires_at <= ?`, db.FormatTime(now)); err != nil {
		return model.DeviceAuthStart{}, fmt.Errorf("prune device auth codes: %w", err)
	}
	rawCode := make([]byte, 32)
	if _, err := rand.Read(rawCode); err != nil {
		return model.DeviceAuthStart{}, fmt.Errorf("generate device code: %w", err)
	}
	deviceCode := base64.RawURLEncoding.EncodeToString(rawCode)
	userCode, err := s.insertDeviceCode(ctx, hashToken(deviceCode), clientName, now)
	if err != nil {
		return model.DeviceAuthStart{}, err
	}
	baseURL := strings.TrimSpace(s.publicURL)
	if baseURL != "" {
		baseURL = strings.TrimRight(baseURL, "/")
	} else {
		baseURL = strings.TrimRight(strings.TrimSpace(fallbackBaseURL), "/")
	}
	formatted := formatUserCode(userCode)
	return model.DeviceAuthStart{DeviceCode: deviceCode, UserCode: formatted,
		VerificationURI:         baseURL + "/device",
		VerificationURIComplete: baseURL + "/device?code=" + formatted,
		ExpiresIn:               int(deviceCodeTTL / time.Second), Interval: defaultPollIntervalSec}, nil
}

// insertDeviceCode stores one pending row, retrying if the generated user code
// collides with an existing row.
func (s *DeviceAuthService) insertDeviceCode(ctx context.Context, codeHash, clientName string, now time.Time) (string, error) {
	expires, nowText := db.FormatTime(now.Add(deviceCodeTTL)), db.FormatTime(now)
	for range 5 {
		userCode, err := randomUserCode()
		if err != nil {
			return "", err
		}
		result, err := s.db.Exec(ctx, `INSERT OR IGNORE INTO device_auth_codes (device_code_hash, user_code, client_name, poll_interval_sec, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			codeHash, userCode, clientName, defaultPollIntervalSec, expires, nowText, nowText)
		if err != nil {
			return "", fmt.Errorf("insert device auth code: %w", err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return "", fmt.Errorf("insert device auth code rows affected: %w", err)
		} else if affected == 1 {
			return userCode, nil
		}
	}
	return "", errors.New("insert device auth code: user code collision after 5 attempts")
}

// Lookup returns the pending authorization request for rawUserCode.
func (s *DeviceAuthService) Lookup(ctx context.Context, rawUserCode string) (model.DeviceAuthLookup, error) {
	userCode := normalizeUserCode(rawUserCode)
	if len(userCode) != deviceUserCodeLen {
		return model.DeviceAuthLookup{}, ErrNotFound
	}
	var lookup model.DeviceAuthLookup
	var storedCode string
	err := s.db.QueryRow(ctx, `SELECT user_code, client_name, status, expires_at FROM device_auth_codes WHERE user_code = ? AND expires_at > ? AND status != 'consumed'`, userCode, db.FormatTime(s.now().UTC())).
		Scan(&storedCode, &lookup.ClientName, &lookup.Status, db.ScanTime(&lookup.ExpiresAt))
	if errors.Is(err, db.ErrNoRows) {
		return model.DeviceAuthLookup{}, ErrNotFound
	}
	if err != nil {
		return model.DeviceAuthLookup{}, fmt.Errorf("look up device auth code: %w", err)
	}
	lookup.UserCode = formatUserCode(storedCode)
	return lookup, nil
}

// Approve records the browser owner's decision for rawUserCode.
func (s *DeviceAuthService) Approve(ctx context.Context, rawUserCode string, userID *int64, approve bool) (string, string, error) {
	userCode := normalizeUserCode(rawUserCode)
	if len(userCode) != deviceUserCodeLen {
		return "", "", ErrNotFound
	}
	status := "denied"
	var approvedBy any
	if approve {
		status = "approved"
		approvedBy = userID
	}
	var clientName string
	nowText := db.FormatTime(s.now().UTC())
	err := s.db.WriteQueryRow(ctx, `UPDATE device_auth_codes SET status = ?, approved_by_user_id = ?, updated_at = ? WHERE user_code = ? AND status = 'pending' AND expires_at > ? RETURNING client_name`, status, approvedBy, nowText, userCode, nowText).
		Scan(&clientName)
	if errors.Is(err, db.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("approve device auth code: %w", err)
	}
	return status, clientName, nil
}

// PollToken advances the device authorization grant for rawDeviceCode. It
// returns ErrDeviceAuthPending or ErrDeviceSlowDown until the code is approved,
// then atomically consumes the code and mints an API token bound to the
// approving user.
func (s *DeviceAuthService) PollToken(ctx context.Context, rawDeviceCode string) (model.DeviceAuthToken, error) {
	rawDeviceCode = strings.TrimSpace(rawDeviceCode)
	if rawDeviceCode == "" {
		return model.DeviceAuthToken{}, ErrDeviceInvalidGrant
	}
	codeHash := hashToken(rawDeviceCode)
	// Fast-path check on the read pool so unknown or already-consumed device
	// codes never acquire SQLite's single write connection.
	var quickStatus string
	err := s.db.QueryRow(ctx, `SELECT status FROM device_auth_codes WHERE device_code_hash = ?`, codeHash).Scan(&quickStatus)
	if errors.Is(err, db.ErrNoRows) || (err == nil && quickStatus == "consumed") {
		return model.DeviceAuthToken{}, ErrDeviceInvalidGrant
	}
	if err != nil {
		return model.DeviceAuthToken{}, fmt.Errorf("precheck device auth code: %w", err)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return model.DeviceAuthToken{}, fmt.Errorf("begin device token transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	var clientName, status string
	var approvedBy sql.NullInt64
	var intervalSec int
	var lastPolledAt *time.Time
	var expiresAt time.Time
	err = tx.QueryRow(ctx, `SELECT id, client_name, status, approved_by_user_id, poll_interval_sec, last_polled_at, expires_at FROM device_auth_codes WHERE device_code_hash = ?`, codeHash).
		Scan(&id, &clientName, &status, &approvedBy, &intervalSec, db.ScanNullTime(&lastPolledAt), db.ScanTime(&expiresAt))
	if errors.Is(err, db.ErrNoRows) {
		return model.DeviceAuthToken{}, ErrDeviceInvalidGrant
	}
	if err != nil {
		return model.DeviceAuthToken{}, fmt.Errorf("look up device auth code: %w", err)
	}
	now := s.now().UTC()
	nowText := db.FormatTime(now)
	finish := func(outErr error) (model.DeviceAuthToken, error) {
		if err := tx.Commit(); err != nil {
			return model.DeviceAuthToken{}, fmt.Errorf("commit device token transaction: %w", err)
		}
		return model.DeviceAuthToken{}, outErr
	}
	switch {
	case status == "consumed":
		return model.DeviceAuthToken{}, ErrDeviceInvalidGrant
	case !now.Before(expiresAt):
		if _, err := tx.Exec(ctx, `DELETE FROM device_auth_codes WHERE id = ?`, id); err != nil {
			return model.DeviceAuthToken{}, fmt.Errorf("delete expired device auth code: %w", err)
		}
		return finish(ErrDeviceExpired)
	case status == "denied":
		if _, err := tx.Exec(ctx, `UPDATE device_auth_codes SET status = 'consumed', updated_at = ? WHERE id = ?`, nowText, id); err != nil {
			return model.DeviceAuthToken{}, fmt.Errorf("consume denied device auth code: %w", err)
		}
		return finish(ErrDeviceAccessDenied)
	case status == "pending":
		if lastPolledAt != nil && now.Sub(*lastPolledAt) < time.Duration(intervalSec-1)*time.Second {
			if _, err := tx.Exec(ctx, `UPDATE device_auth_codes SET poll_interval_sec = ?, last_polled_at = ?, updated_at = ? WHERE id = ?`,
				min(intervalSec+slowDownStepSec, maxPollIntervalSec), nowText, nowText, id); err != nil {
				return model.DeviceAuthToken{}, fmt.Errorf("slow down device auth poll: %w", err)
			}
			return finish(ErrDeviceSlowDown)
		}
		if _, err := tx.Exec(ctx, `UPDATE device_auth_codes SET last_polled_at = ?, updated_at = ? WHERE id = ?`, nowText, nowText, id); err != nil {
			return model.DeviceAuthToken{}, fmt.Errorf("record device auth poll: %w", err)
		}
		return finish(ErrDeviceAuthPending)
	case status == "approved":
		result, err := tx.Exec(ctx, `UPDATE device_auth_codes SET status = 'consumed', updated_at = ? WHERE id = ? AND status = 'approved'`, nowText, id)
		if err != nil {
			return model.DeviceAuthToken{}, fmt.Errorf("consume approved device auth code: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return model.DeviceAuthToken{}, fmt.Errorf("consume approved device auth code rows affected: %w", err)
		}
		if affected == 0 {
			return model.DeviceAuthToken{}, ErrDeviceInvalidGrant
		}
		var userID *int64
		if approvedBy.Valid {
			userID = &approvedBy.Int64
		}
		apiToken, plaintext, err := s.tokens.CreateTokenTx(ctx, tx, clientName, userID)
		if err != nil {
			return model.DeviceAuthToken{}, err
		}
		if err := tx.Commit(); err != nil {
			return model.DeviceAuthToken{}, fmt.Errorf("commit device token transaction: %w", err)
		}
		return model.DeviceAuthToken{AccessToken: plaintext, TokenType: "Bearer", TokenID: apiToken.ID, Name: apiToken.Name}, nil
	}
	return model.DeviceAuthToken{}, ErrDeviceInvalidGrant
}

// randomUserCode returns eight random characters from the unambiguous alphabet.
func randomUserCode() (string, error) {
	raw := make([]byte, deviceUserCodeLen)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate device user code: %w", err)
	}
	for i, b := range raw {
		raw[i] = userCodeAlphabet[int(b)%len(userCodeAlphabet)]
	}
	return string(raw), nil
}

// normalizeUserCode uppercases a user code and strips hyphens and whitespace.
func normalizeUserCode(raw string) string {
	code := strings.ToUpper(strings.ReplaceAll(raw, "-", ""))
	return strings.Join(strings.Fields(code), "")
}

// formatUserCode renders an eight-character code as XXXX-XXXX for humans.
func formatUserCode(code string) string {
	if len(code) != deviceUserCodeLen {
		return code
	}
	return code[:4] + "-" + code[4:]
}
