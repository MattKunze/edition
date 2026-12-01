package service_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

const testUserCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

var testUserCodePattern = regexp.MustCompile(`^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{4}-[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{4}$`)

func deviceCodeHash(deviceCode string) string {
	sum := sha256.Sum256([]byte(deviceCode))
	return hex.EncodeToString(sum[:])
}

type deviceAuthRow struct {
	hash         string
	userCode     string
	clientName   string
	status       string
	approvedBy   sql.NullInt64
	intervalSec  int
	lastPolledAt sql.NullString
	expiresAt    time.Time
}

func readDeviceAuthRow(t *testing.T, ctx context.Context, d *db.DB, deviceCode string) deviceAuthRow {
	t.Helper()
	var row deviceAuthRow
	if err := d.QueryRow(ctx, `
		SELECT device_code_hash, user_code, client_name, status, approved_by_user_id,
		       poll_interval_sec, last_polled_at, expires_at
		FROM device_auth_codes WHERE device_code_hash = ?`, deviceCodeHash(deviceCode)).
		Scan(&row.hash, &row.userCode, &row.clientName, &row.status, &row.approvedBy,
			&row.intervalSec, &row.lastPolledAt, db.ScanTime(&row.expiresAt)); err != nil {
		t.Fatalf("read device auth row: %v", err)
	}
	return row
}

func countDeviceAuthRows(t *testing.T, ctx context.Context, d *db.DB, deviceCode string) int {
	t.Helper()
	var count int
	if err := d.QueryRow(ctx,
		`SELECT count(*) FROM device_auth_codes WHERE device_code_hash = ?`,
		deviceCodeHash(deviceCode)).Scan(&count); err != nil {
		t.Fatalf("count device auth rows: %v", err)
	}
	return count
}

// deviceAuthStoredText renders every column of every device_auth_codes row so
// tests can prove no plaintext device code or token was persisted.
func deviceAuthStoredText(t *testing.T, ctx context.Context, d *db.DB) string {
	t.Helper()
	rows, err := d.Query(ctx, `
		SELECT device_code_hash, user_code, client_name, status, COALESCE(approved_by_user_id, -1),
		       poll_interval_sec, COALESCE(last_polled_at, ''), expires_at, created_at, updated_at
		FROM device_auth_codes`)
	if err != nil {
		t.Fatalf("dump device auth codes: %v", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var hash, code, client, status, lastPolled, expires, created, updated string
		var approvedBy int64
		var interval int
		if err := rows.Scan(&hash, &code, &client, &status, &approvedBy, &interval,
			&lastPolled, &expires, &created, &updated); err != nil {
			t.Fatalf("scan device auth dump: %v", err)
		}
		fmt.Fprintf(&b, "%s|%s|%s|%s|%d|%d|%s|%s|%s|%s\n",
			hash, code, client, status, approvedBy, interval, lastPolled, expires, created, updated)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate device auth dump: %v", err)
	}
	return b.String()
}

// apiTokenStoredText renders every column of every api_tokens row so tests can
// prove a plaintext token was never persisted.
func apiTokenStoredText(t *testing.T, ctx context.Context, d *db.DB) string {
	t.Helper()
	rows, err := d.Query(ctx, `
		SELECT name, token_prefix, token_hash, COALESCE(user_id, -1), COALESCE(last_used_at, '')
		FROM api_tokens`)
	if err != nil {
		t.Fatalf("dump api tokens: %v", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var name, prefix, hash, lastUsed string
		var userID int64
		if err := rows.Scan(&name, &prefix, &hash, &userID, &lastUsed); err != nil {
			t.Fatalf("scan api token dump: %v", err)
		}
		fmt.Fprintf(&b, "%s|%s|%s|%d|%s\n", name, prefix, hash, userID, lastUsed)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate api token dump: %v", err)
	}
	return b.String()
}

func insertDeviceUser(t *testing.T, ctx context.Context, d *db.DB, username string) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO users (username, password_hash) VALUES (?, 'x') RETURNING id`,
		username).Scan(&id); err != nil {
		t.Fatalf("insert user %q: %v", username, err)
	}
	return id
}

func TestDeviceAuthStartFormatsCodesAndStoresOnlyHash(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewDeviceAuthService(d, service.NewTokenService(d), "https://edition.example/")

	start, err := svc.Start(ctx, "  edition-cli (macbook)  ", "http://fallback.example")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(start.DeviceCode) != 43 {
		t.Fatalf("device_code length = %d (%q), want 43", len(start.DeviceCode), start.DeviceCode)
	}
	raw, err := base64.RawURLEncoding.DecodeString(start.DeviceCode)
	if err != nil {
		t.Fatalf("device_code %q is not raw base64url: %v", start.DeviceCode, err)
	}
	if len(raw) != 32 {
		t.Errorf("device_code decodes to %d bytes, want 32", len(raw))
	}
	if !testUserCodePattern.MatchString(start.UserCode) {
		t.Fatalf("user_code = %q, want formatted XXXX-XXXX", start.UserCode)
	}
	for _, r := range strings.ReplaceAll(start.UserCode, "-", "") {
		if !strings.ContainsRune(testUserCodeAlphabet, r) {
			t.Errorf("user_code contains ambiguous rune %q", r)
		}
		if strings.ContainsRune("01OI", r) {
			t.Errorf("user_code contains forbidden rune %q", r)
		}
	}
	if start.VerificationURI != "https://edition.example/device" {
		t.Errorf("verification_uri = %q, want https://edition.example/device", start.VerificationURI)
	}
	if want := "https://edition.example/device?code=" + start.UserCode; start.VerificationURIComplete != want {
		t.Errorf("verification_uri_complete = %q, want %q", start.VerificationURIComplete, want)
	}
	if start.ExpiresIn != 600 {
		t.Errorf("expires_in = %d, want 600", start.ExpiresIn)
	}
	if start.Interval != 5 {
		t.Errorf("interval = %d, want 5", start.Interval)
	}

	row := readDeviceAuthRow(t, ctx, d, start.DeviceCode)
	if want := deviceCodeHash(start.DeviceCode); row.hash != want {
		t.Errorf("stored device_code_hash = %q, want SHA-256 hex %q", row.hash, want)
	}
	if row.hash != strings.ToLower(row.hash) {
		t.Errorf("stored device_code_hash = %q, want lowercase hex", row.hash)
	}
	if want := strings.ReplaceAll(start.UserCode, "-", ""); row.userCode != want {
		t.Errorf("stored user_code = %q, want normalized %q", row.userCode, want)
	}
	if row.clientName != "edition-cli (macbook)" {
		t.Errorf("stored client_name = %q, want trimmed name", row.clientName)
	}
	if row.status != "pending" {
		t.Errorf("stored status = %q, want pending", row.status)
	}
	if row.intervalSec != 5 {
		t.Errorf("stored poll_interval_sec = %d, want 5", row.intervalSec)
	}
	if row.lastPolledAt.Valid {
		t.Errorf("stored last_polled_at = %q, want NULL", row.lastPolledAt.String)
	}

	stored := deviceAuthStoredText(t, ctx, d)
	if strings.Contains(stored, start.DeviceCode) {
		t.Fatalf("plaintext device_code %q is stored in device_auth_codes:\n%s", start.DeviceCode, stored)
	}
}

func TestDeviceAuthStartBaseURLFallback(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	tokens := service.NewTokenService(d)

	svc := service.NewDeviceAuthService(d, tokens, "")
	start, err := svc.Start(ctx, "cli", " http://localhost:8080/// ")
	if err != nil {
		t.Fatalf("Start with fallback URL: %v", err)
	}
	if start.VerificationURI != "http://localhost:8080/device" {
		t.Errorf("fallback verification_uri = %q, want http://localhost:8080/device", start.VerificationURI)
	}
	if want := "http://localhost:8080/device?code=" + start.UserCode; start.VerificationURIComplete != want {
		t.Errorf("fallback verification_uri_complete = %q, want %q", start.VerificationURIComplete, want)
	}

	publicOnly := service.NewDeviceAuthService(d, tokens, "https://public.example/")
	start, err = publicOnly.Start(ctx, "cli", "http://ignored.example")
	if err != nil {
		t.Fatalf("Start with public URL: %v", err)
	}
	if start.VerificationURI != "https://public.example/device" {
		t.Errorf("public verification_uri = %q, want https://public.example/device", start.VerificationURI)
	}
}

func TestDeviceAuthStartValidatesClientName(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewDeviceAuthService(d, service.NewTokenService(d), "")

	for _, name := range []string{"", "   ", strings.Repeat("x", 81), strings.Repeat("é", 81)} {
		if _, err := svc.Start(ctx, name, ""); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("Start(clientName=%q) error = %v, want ErrInvalidInput", name, err)
		}
	}
	if _, err := svc.Start(ctx, strings.Repeat("é", 80), ""); err != nil {
		t.Errorf("Start with an 80-rune client name: %v, want nil", err)
	}
}

func TestDeviceAuthStartPrunesExpiredRows(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	svc := service.NewDeviceAuthService(d, service.NewTokenService(d), "").
		WithClock(func() time.Time { return now })

	first, err := svc.Start(ctx, "old-client", "")
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	now = now.Add(10 * time.Minute)
	second, err := svc.Start(ctx, "new-client", "")
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}

	if got := countDeviceAuthRows(t, ctx, d, first.DeviceCode); got != 0 {
		t.Errorf("expired rows after Start = %d, want 0 (row pruned)", got)
	}
	if got := countDeviceAuthRows(t, ctx, d, second.DeviceCode); got != 1 {
		t.Errorf("current rows after Start = %d, want 1", got)
	}
}

func TestDeviceAuthPollTokenPendingAndSlowDown(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	svc := service.NewDeviceAuthService(d, service.NewTokenService(d), "").
		WithClock(func() time.Time { return now })

	start, err := svc.Start(ctx, "polling-cli", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	poll := func(want error, wantInterval int) {
		t.Helper()
		if _, err := svc.PollToken(ctx, start.DeviceCode); !errors.Is(err, want) {
			t.Fatalf("PollToken at %v error = %v, want %v", now, err, want)
		}
		row := readDeviceAuthRow(t, ctx, d, start.DeviceCode)
		if row.status != "pending" {
			t.Fatalf("polled row status = %q, want pending", row.status)
		}
		if row.intervalSec != wantInterval {
			t.Fatalf("polled row interval = %d, want %d", row.intervalSec, wantInterval)
		}
		if !row.lastPolledAt.Valid {
			t.Fatal("last_polled_at is NULL after a poll")
		}
	}

	poll(service.ErrDeviceAuthPending, 5) // first poll has no previous poll time
	poll(service.ErrDeviceSlowDown, 10)   // immediate re-poll

	now = now.Add(10 * time.Second)
	poll(service.ErrDeviceAuthPending, 10)
	poll(service.ErrDeviceSlowDown, 15)

	now = now.Add(15 * time.Second)
	poll(service.ErrDeviceAuthPending, 15)
	poll(service.ErrDeviceSlowDown, 20)

	now = now.Add(20 * time.Second)
	poll(service.ErrDeviceAuthPending, 20)
	poll(service.ErrDeviceSlowDown, 25)

	now = now.Add(25 * time.Second)
	poll(service.ErrDeviceAuthPending, 25)
	poll(service.ErrDeviceSlowDown, 30)

	poll(service.ErrDeviceSlowDown, 30) // capped at maxPollIntervalSec

	now = now.Add(30 * time.Second)
	poll(service.ErrDeviceAuthPending, 30)
	poll(service.ErrDeviceSlowDown, 30)
}

func TestDeviceAuthLookupNormalizesAndFilters(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	svc := service.NewDeviceAuthService(d, service.NewTokenService(d), "").
		WithClock(func() time.Time { return now })

	start, err := svc.Start(ctx, "lookup-cli", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	wantExpiry := now.Add(10 * time.Minute)

	dashless := strings.ToLower(strings.ReplaceAll(start.UserCode, "-", ""))
	spaced := " " + strings.ToLower(strings.ReplaceAll(start.UserCode, "-", " ")) + " "
	for _, raw := range []string{start.UserCode, dashless, spaced} {
		lookup, err := svc.Lookup(ctx, raw)
		if err != nil {
			t.Fatalf("Lookup(%q): %v", raw, err)
		}
		if lookup.UserCode != start.UserCode {
			t.Errorf("Lookup(%q) user_code = %q, want %q", raw, lookup.UserCode, start.UserCode)
		}
		if lookup.ClientName != "lookup-cli" {
			t.Errorf("Lookup(%q) client_name = %q, want lookup-cli", raw, lookup.ClientName)
		}
		if lookup.Status != "pending" {
			t.Errorf("Lookup(%q) status = %q, want pending", raw, lookup.Status)
		}
		if !lookup.ExpiresAt.Equal(wantExpiry) {
			t.Errorf("Lookup(%q) expires_at = %v, want %v", raw, lookup.ExpiresAt, wantExpiry)
		}
	}

	for _, raw := range []string{"", "ABC", "K7PM-4W9X-EXTRA", "ZZZZ-ZZZZ"} {
		if _, err := svc.Lookup(ctx, raw); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("Lookup(%q) error = %v, want ErrNotFound", raw, err)
		}
	}

	consumed, err := svc.Start(ctx, "consumed-cli", "")
	if err != nil {
		t.Fatalf("Start consumed: %v", err)
	}
	if _, err := d.Exec(ctx, `UPDATE device_auth_codes SET status = 'consumed' WHERE user_code = ?`,
		strings.ReplaceAll(consumed.UserCode, "-", "")); err != nil {
		t.Fatalf("mark consumed: %v", err)
	}
	if _, err := svc.Lookup(ctx, consumed.UserCode); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Lookup(consumed) error = %v, want ErrNotFound", err)
	}

	now = now.Add(11 * time.Minute)
	if _, err := svc.Lookup(ctx, start.UserCode); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Lookup(expired) error = %v, want ErrNotFound", err)
	}
}

func TestDeviceAuthApproveDeny(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	userID := insertDeviceUser(t, ctx, d, "deny-owner")
	svc := service.NewDeviceAuthService(d, service.NewTokenService(d), "")

	start, err := svc.Start(ctx, "denied-cli", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	status, clientName, err := svc.Approve(ctx,
		" "+strings.ToLower(strings.ReplaceAll(start.UserCode, "-", " "))+" ", &userID, false)
	if err != nil {
		t.Fatalf("Approve(deny): %v", err)
	}
	if status != "denied" || clientName != "denied-cli" {
		t.Errorf("Approve(deny) = %q, %q, want denied, denied-cli", status, clientName)
	}
	row := readDeviceAuthRow(t, ctx, d, start.DeviceCode)
	if row.status != "denied" {
		t.Errorf("stored status = %q, want denied", row.status)
	}
	if row.approvedBy.Valid {
		t.Errorf("stored approved_by_user_id = %d, want NULL for a denial", row.approvedBy.Int64)
	}

	if _, err := svc.PollToken(ctx, start.DeviceCode); !errors.Is(err, service.ErrDeviceAccessDenied) {
		t.Errorf("first PollToken(denied) error = %v, want ErrDeviceAccessDenied", err)
	}
	if _, err := svc.PollToken(ctx, start.DeviceCode); !errors.Is(err, service.ErrDeviceInvalidGrant) {
		t.Errorf("second PollToken(denied) error = %v, want ErrDeviceInvalidGrant", err)
	}
	if _, _, err := svc.Approve(ctx, start.UserCode, &userID, true); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Approve(after denial) error = %v, want ErrNotFound", err)
	}
	for _, raw := range []string{"", "ABC", "ZZZZ-ZZZZ"} {
		if _, _, err := svc.Approve(ctx, raw, &userID, true); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("Approve(%q) error = %v, want ErrNotFound", raw, err)
		}
	}

	expired, err := svc.Start(ctx, "expired-approve", "")
	if err != nil {
		t.Fatalf("Start expired: %v", err)
	}
	if _, err := d.Exec(ctx, `UPDATE device_auth_codes SET expires_at = ? WHERE user_code = ?`,
		db.FormatTime(time.Now().UTC().Add(-time.Minute)),
		strings.ReplaceAll(expired.UserCode, "-", "")); err != nil {
		t.Fatalf("expire device code: %v", err)
	}
	if _, _, err := svc.Approve(ctx, expired.UserCode, &userID, true); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Approve(expired) error = %v, want ErrNotFound", err)
	}
}

func TestDeviceAuthApproveConcurrentPollIssuesOneToken(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	tokens := service.NewTokenService(d)
	userID := insertDeviceUser(t, ctx, d, "device-owner")
	svc := service.NewDeviceAuthService(d, tokens, "https://edition.example")

	start, err := svc.Start(ctx, "edition-cli (macbook)", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	status, clientName, err := svc.Approve(ctx, strings.ToLower(start.UserCode), &userID, true)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if status != "approved" || clientName != "edition-cli (macbook)" {
		t.Fatalf("Approve = %q, %q, want approved, edition-cli (macbook)", status, clientName)
	}

	const pollers = 8
	type pollResult struct {
		token model.DeviceAuthToken
		err   error
	}
	results := make([]pollResult, pollers)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < pollers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate
			token, err := svc.PollToken(ctx, start.DeviceCode)
			results[i] = pollResult{token: token, err: err}
		}(i)
	}
	close(gate)
	wg.Wait()

	var winner *model.DeviceAuthToken
	invalidGrants := 0
	for i, result := range results {
		switch {
		case result.err == nil:
			if winner != nil {
				t.Fatalf("pollers %d and a previous one both received tokens: %#v", i, result.token)
			}
			token := result.token
			winner = &token
		case errors.Is(result.err, service.ErrDeviceInvalidGrant):
			invalidGrants++
		default:
			t.Fatalf("poller %d error = %v, want nil or ErrDeviceInvalidGrant", i, result.err)
		}
	}
	if winner == nil {
		t.Fatal("no poller received a token")
	}
	if invalidGrants != pollers-1 {
		t.Errorf("invalid_grant pollers = %d, want %d", invalidGrants, pollers-1)
	}

	token := *winner
	if !strings.HasPrefix(token.AccessToken, "ed_") {
		t.Errorf("access_token = %q, want an ed_ prefix", token.AccessToken)
	}
	if token.TokenType != "Bearer" {
		t.Errorf("token_type = %q, want Bearer", token.TokenType)
	}
	if token.TokenID == 0 {
		t.Error("token_id = 0, want the stored api token id")
	}
	if token.Name != "edition-cli (macbook)" {
		t.Errorf("token name = %q, want edition-cli (macbook)", token.Name)
	}
	ok, err := tokens.VerifyToken(ctx, token.AccessToken)
	if err != nil || !ok {
		t.Errorf("VerifyToken(issued token) = %v, %v, want true, nil", ok, err)
	}

	var linkedUser sql.NullInt64
	if err := d.QueryRow(ctx, `SELECT user_id FROM api_tokens WHERE id = ?`, token.TokenID).
		Scan(&linkedUser); err != nil {
		t.Fatalf("read issued token user_id: %v", err)
	}
	if !linkedUser.Valid || linkedUser.Int64 != userID {
		t.Errorf("issued token user_id = %+v, want %d", linkedUser, userID)
	}
	var tokenCount int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM api_tokens`).Scan(&tokenCount); err != nil {
		t.Fatalf("count api tokens: %v", err)
	}
	if tokenCount != 1 {
		t.Errorf("api_tokens rows = %d, want exactly 1", tokenCount)
	}
	row := readDeviceAuthRow(t, ctx, d, start.DeviceCode)
	if row.status != "consumed" {
		t.Errorf("device code status = %q, want consumed", row.status)
	}

	stored := deviceAuthStoredText(t, ctx, d) + apiTokenStoredText(t, ctx, d)
	if strings.Contains(stored, token.AccessToken) {
		t.Fatalf("plaintext token %q was persisted:\n%s", token.AccessToken, stored)
	}
}

func TestDeviceAuthPollTokenExpiredDeletesRow(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	svc := service.NewDeviceAuthService(d, service.NewTokenService(d), "").
		WithClock(func() time.Time { return now })

	start, err := svc.Start(ctx, "expired-cli", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	now = now.Add(10 * time.Minute)

	if _, err := svc.PollToken(ctx, start.DeviceCode); !errors.Is(err, service.ErrDeviceExpired) {
		t.Errorf("PollToken(expired) error = %v, want ErrDeviceExpired", err)
	}
	if got := countDeviceAuthRows(t, ctx, d, start.DeviceCode); got != 0 {
		t.Errorf("rows after expired poll = %d, want 0 (row deleted)", got)
	}
	if _, err := svc.PollToken(ctx, start.DeviceCode); !errors.Is(err, service.ErrDeviceInvalidGrant) {
		t.Errorf("second PollToken(expired) error = %v, want ErrDeviceInvalidGrant", err)
	}
	for _, raw := range []string{"", "   ", "unknown-device-code"} {
		if _, err := svc.PollToken(ctx, raw); !errors.Is(err, service.ErrDeviceInvalidGrant) {
			t.Errorf("PollToken(%q) error = %v, want ErrDeviceInvalidGrant", raw, err)
		}
	}
}
