package service_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func tokenRow(t *testing.T, ctx context.Context, d *db.DB, id int64) (prefix, hash string, lastUsed sql.NullString) {
	t.Helper()
	if err := d.QueryRow(ctx,
		`SELECT token_prefix, token_hash, last_used_at FROM api_tokens WHERE id = ?`, id).
		Scan(&prefix, &hash, &lastUsed); err != nil {
		t.Fatalf("read token row %d: %v", id, err)
	}
	return prefix, hash, lastUsed
}

func TestTokenServiceCreateTokenFormatAndStorage(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewTokenService(d)

	token, plaintext, err := svc.CreateToken(ctx, "  iPhone Shortcut  ", nil)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	if token.ID == 0 {
		t.Error("CreateToken returned ID 0")
	}
	if token.Name != "iPhone Shortcut" {
		t.Errorf("Name = %q, want trimmed %q", token.Name, "iPhone Shortcut")
	}
	if token.CreatedAt.IsZero() {
		t.Error("CreatedAt is zero, want the database default timestamp")
	}
	if token.LastUsedAt != nil {
		t.Errorf("LastUsedAt = %v, want nil for a fresh token", token.LastUsedAt)
	}
	if len(plaintext) != 46 {
		t.Fatalf("plaintext length = %d, want 46 (%q)", len(plaintext), plaintext)
	}
	if !strings.HasPrefix(plaintext, "ed_") {
		t.Fatalf("plaintext = %q, want an ed_ prefix", plaintext)
	}
	if token.TokenPrefix != plaintext[:10] {
		t.Errorf("TokenPrefix = %q, want first 10 chars %q", token.TokenPrefix, plaintext[:10])
	}
	for _, forbidden := range []string{"=", "+", "/"} {
		if strings.Contains(plaintext, forbidden) {
			t.Errorf("plaintext %q contains %q, want raw unpadded base64url", plaintext, forbidden)
		}
	}
	raw, err := base64.RawURLEncoding.DecodeString(plaintext[3:])
	if err != nil {
		t.Fatalf("plaintext payload is not raw base64url: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded token bytes = %d, want 32", len(raw))
	}

	sum := sha256.Sum256([]byte(plaintext))
	wantHash := hex.EncodeToString(sum[:])
	if len(wantHash) != 64 || strings.ToLower(wantHash) != wantHash {
		t.Fatalf("test hash %q is not 64-char lowercase hex", wantHash)
	}
	prefix, storedHash, lastUsed := tokenRow(t, ctx, d, token.ID)
	if prefix != plaintext[:10] {
		t.Errorf("stored token_prefix = %q, want %q", prefix, plaintext[:10])
	}
	if storedHash != wantHash {
		t.Errorf("stored token_hash = %q, want SHA-256 hex %q", storedHash, wantHash)
	}
	if storedHash == plaintext || strings.Contains(storedHash, plaintext[3:]) {
		t.Error("stored token_hash contains plaintext material")
	}
	if lastUsed.Valid {
		t.Errorf("stored last_used_at = %q, want NULL", lastUsed.String)
	}

	for _, bad := range []string{"", "   ", strings.Repeat("x", 81), strings.Repeat("é", 81)} {
		if _, _, err := svc.CreateToken(ctx, bad, nil); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("CreateToken(%q) error = %v, want ErrInvalidInput", bad, err)
		}
	}
	if _, _, err := svc.CreateToken(ctx, strings.Repeat("é", 80), nil); err != nil {
		t.Errorf("CreateToken with an 80-rune name: %v, want nil", err)
	}
}

func TestTokenServiceListTokensOrderAndNoSecrets(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewTokenService(d)

	tokens, err := svc.ListTokens(ctx, 0)
	if err != nil {
		t.Fatalf("ListTokens on empty database: %v", err)
	}
	if tokens == nil || len(tokens) != 0 {
		t.Fatalf("ListTokens on empty database = %#v, want a non-nil empty slice", tokens)
	}

	first, firstPlaintext, err := svc.CreateToken(ctx, "First", nil)
	if err != nil {
		t.Fatalf("CreateToken(First): %v", err)
	}
	second, secondPlaintext, err := svc.CreateToken(ctx, "Second", nil)
	if err != nil {
		t.Fatalf("CreateToken(Second): %v", err)
	}

	tokens, err = svc.ListTokens(ctx, 0)
	if err != nil {
		t.Fatalf("ListTokens: %v", err)
	}
	if len(tokens) != 2 {
		t.Fatalf("ListTokens returned %d tokens, want 2", len(tokens))
	}
	if tokens[0].ID != second.ID || tokens[1].ID != first.ID {
		t.Fatalf("ListTokens order = ids %d,%d, want %d,%d (created_at DESC, id DESC)",
			tokens[0].ID, tokens[1].ID, second.ID, first.ID)
	}
	if tokens[0].Name != "Second" || tokens[1].Name != "First" {
		t.Errorf("ListTokens names = %q,%q, want Second,First", tokens[0].Name, tokens[1].Name)
	}
	if tokens[1].TokenPrefix != firstPlaintext[:10] {
		t.Errorf("first token prefix = %q, want %q", tokens[1].TokenPrefix, firstPlaintext[:10])
	}
	if tokens[1].CreatedAt.IsZero() {
		t.Error("first token CreatedAt is zero")
	}
	if tokens[1].LastUsedAt != nil {
		t.Errorf("first token LastUsedAt = %v, want nil", tokens[1].LastUsedAt)
	}

	payload, err := json.Marshal(tokens)
	if err != nil {
		t.Fatalf("marshal token list: %v", err)
	}
	for _, secret := range []string{firstPlaintext, secondPlaintext} {
		if strings.Contains(string(payload), secret) {
			t.Errorf("ListTokens JSON contains plaintext token %q", secret)
		}
	}
	for _, plaintext := range []string{firstPlaintext, secondPlaintext} {
		sum := sha256.Sum256([]byte(plaintext))
		if strings.Contains(string(payload), hex.EncodeToString(sum[:])) {
			t.Errorf("ListTokens JSON contains token hash for %q", plaintext)
		}
	}
}

func TestTokenServiceDeleteToken(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewTokenService(d)

	token, _, err := svc.CreateToken(ctx, "Revocable", nil)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	if err := svc.DeleteToken(ctx, token.ID, 0); err != nil {
		t.Fatalf("DeleteToken(%d): %v", token.ID, err)
	}
	tokens, err := svc.ListTokens(ctx, 0)
	if err != nil {
		t.Fatalf("ListTokens: %v", err)
	}
	if len(tokens) != 0 {
		t.Fatalf("ListTokens after delete = %d tokens, want 0", len(tokens))
	}
	if err := svc.DeleteToken(ctx, token.ID, 0); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("second DeleteToken(%d) error = %v, want ErrNotFound", token.ID, err)
	}
	if err := svc.DeleteToken(ctx, 999999, 0); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("DeleteToken(unknown) error = %v, want ErrNotFound", err)
	}
}

func TestTokenServiceVerifyToken(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewTokenService(d)

	token, plaintext, err := svc.CreateToken(ctx, "Verify me", nil)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}

	ok, err := svc.VerifyToken(ctx, plaintext)
	if err != nil || !ok {
		t.Fatalf("VerifyToken(valid) = %v, %v, want true, nil", ok, err)
	}
	_, _, lastUsed := tokenRow(t, ctx, d, token.ID)
	if !lastUsed.Valid {
		t.Fatal("last_used_at is NULL after a successful verify")
	}
	firstUsed := lastUsed.String
	if _, err := db.ParseTime(firstUsed); err != nil {
		t.Fatalf("last_used_at %q is not a parseable timestamp: %v", firstUsed, err)
	}

	// An immediate re-verify must not rewrite last_used_at.
	ok, err = svc.VerifyToken(ctx, plaintext)
	if err != nil || !ok {
		t.Fatalf("second VerifyToken(valid) = %v, %v, want true, nil", ok, err)
	}
	_, _, lastUsed = tokenRow(t, ctx, d, token.ID)
	if lastUsed.String != firstUsed {
		t.Errorf("last_used_at after immediate re-verify = %q, want unchanged %q", lastUsed.String, firstUsed)
	}

	// A stale last_used_at is refreshed.
	stale := db.FormatTime(time.Now().UTC().Add(-10 * time.Minute))
	if _, err := d.Exec(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, stale, token.ID); err != nil {
		t.Fatalf("age last_used_at: %v", err)
	}
	ok, err = svc.VerifyToken(ctx, plaintext)
	if err != nil || !ok {
		t.Fatalf("VerifyToken after staleness = %v, %v, want true, nil", ok, err)
	}
	_, _, lastUsed = tokenRow(t, ctx, d, token.ID)
	if lastUsed.String == stale {
		t.Fatalf("last_used_at still %q after verifying a token older than 5 minutes", stale)
	}
	usedAt, err := db.ParseTime(lastUsed.String)
	if err != nil {
		t.Fatalf("refreshed last_used_at %q is not parseable: %v", lastUsed.String, err)
	}
	if since := time.Since(usedAt); since < 0 || since > time.Minute {
		t.Errorf("refreshed last_used_at = %v, want approximately now", usedAt)
	}

	unknown := "ed_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for _, candidate := range []string{
		"",
		"ed_",
		"not-a-token",
		"ED_" + strings.TrimPrefix(plaintext, "ed_"),
		plaintext + "x",
		unknown,
	} {
		ok, err := svc.VerifyToken(ctx, candidate)
		if err != nil {
			t.Errorf("VerifyToken(%q) error = %v, want nil", candidate, err)
			continue
		}
		if ok {
			t.Errorf("VerifyToken(%q) = true, want false", candidate)
		}
	}

	if err := svc.DeleteToken(ctx, token.ID, 0); err != nil {
		t.Fatalf("DeleteToken: %v", err)
	}
	ok, err = svc.VerifyToken(ctx, plaintext)
	if err != nil {
		t.Fatalf("VerifyToken(revoked) error = %v, want nil", err)
	}
	if ok {
		t.Error("VerifyToken(revoked) = true, want false")
	}
}

func countTokensForUser(t *testing.T, ctx context.Context, d *db.DB, userID int64) int64 {
	t.Helper()
	var count int64
	if err := d.QueryRow(ctx, `SELECT count(*) FROM api_tokens WHERE user_id = ?`, userID).Scan(&count); err != nil {
		t.Fatalf("count tokens for user %d: %v", userID, err)
	}
	return count
}

func TestTokenServiceCreateTokenTx(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewTokenService(d)

	var userID int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO users (username, password_hash) VALUES ('token-owner', 'x') RETURNING id`).
		Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	tx, err := d.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	token, plaintext, err := svc.CreateTokenTx(ctx, tx, "  Device CLI  ", &userID)
	if err != nil {
		t.Fatalf("CreateTokenTx: %v", err)
	}
	if token.ID == 0 {
		t.Error("CreateTokenTx returned ID 0")
	}
	if token.Name != "Device CLI" {
		t.Errorf("Name = %q, want trimmed %q", token.Name, "Device CLI")
	}
	if !strings.HasPrefix(plaintext, "ed_") {
		t.Errorf("plaintext = %q, want an ed_ prefix", plaintext)
	}
	// The read pool must not see the token until the transaction commits.
	if got := countTokensForUser(t, ctx, d, userID); got != 0 {
		t.Errorf("tokens visible before commit = %d, want 0", got)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	var storedUserID sql.NullInt64
	if err := d.QueryRow(ctx,
		`SELECT user_id FROM api_tokens WHERE id = ?`, token.ID).Scan(&storedUserID); err != nil {
		t.Fatalf("read token user_id: %v", err)
	}
	if !storedUserID.Valid || storedUserID.Int64 != userID {
		t.Errorf("stored user_id = %+v, want %d", storedUserID, userID)
	}
	if ok, err := svc.VerifyToken(ctx, plaintext); err != nil || !ok {
		t.Errorf("VerifyToken after commit = %v, %v, want true, nil", ok, err)
	}

	// CreateToken keeps the existing signature and stores no user.
	if _, _, err := svc.CreateTokenTx(ctx, d, "", nil); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("CreateTokenTx with an empty name error = %v, want ErrInvalidInput", err)
	}
	if _, _, err := svc.CreateToken(ctx, "  Shortcut  ", nil); err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	var nullUser sql.NullInt64
	if err := d.QueryRow(ctx,
		`SELECT user_id FROM api_tokens WHERE name = 'Shortcut'`).Scan(&nullUser); err != nil {
		t.Fatalf("read shortcut token user_id: %v", err)
	}
	if nullUser.Valid {
		t.Errorf("CreateToken stored user_id = %d, want NULL", nullUser.Int64)
	}

	// Deleting the user cascades to that user's tokens only.
	if _, err := d.Exec(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	if got := countTokensForUser(t, ctx, d, userID); got != 0 {
		t.Errorf("tokens for the deleted user = %d, want 0", got)
	}
	var remaining int64
	if err := d.QueryRow(ctx, `SELECT count(*) FROM api_tokens`).Scan(&remaining); err != nil {
		t.Fatalf("count remaining tokens: %v", err)
	}
	if remaining != 1 {
		t.Errorf("remaining tokens = %d, want the 1 userless token", remaining)
	}
}
