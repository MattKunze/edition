package service_test

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestAuthServiceEnsureSessionSecret(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	secret, err := svc.EnsureSessionSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureSessionSecret: %v", err)
	}
	if len(secret) != 64 {
		t.Fatalf("session secret length = %d, want 64 hex chars", len(secret))
	}
	raw, err := hex.DecodeString(secret)
	if err != nil {
		t.Fatalf("session secret %q is not hex: %v", secret, err)
	}
	if len(raw) != 32 {
		t.Errorf("session secret decodes to %d bytes, want 32", len(raw))
	}

	again, err := svc.EnsureSessionSecret(ctx)
	if err != nil {
		t.Fatalf("second EnsureSessionSecret: %v", err)
	}
	if again != secret {
		t.Fatalf("second EnsureSessionSecret = %q, want the first secret %q", again, secret)
	}

	// A second process on the same database file must reuse the stored secret.
	other, err := db.Open(ctx, d.Path())
	if err != nil {
		t.Fatalf("open second database handle: %v", err)
	}
	defer other.Close()
	persisted, err := service.NewAuthService(other).EnsureSessionSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureSessionSecret via second handle: %v", err)
	}
	if persisted != secret {
		t.Errorf("secret via second handle = %q, want %q", persisted, secret)
	}
}

func TestAuthServiceEnsureSessionSecretConcurrent(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	const callers = 8
	results := make([]string, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = svc.EnsureSessionSecret(ctx)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent EnsureSessionSecret caller %d: %v", i, err)
		}
		if results[i] != results[0] {
			t.Fatalf("caller %d saw secret %q, caller 0 saw %q", i, results[i], results[0])
		}
	}
	var count int
	if err := d.QueryRow(ctx,
		`SELECT count(*) FROM app_settings WHERE key = 'session_secret'`).Scan(&count); err != nil {
		t.Fatalf("count session secret rows: %v", err)
	}
	if count != 1 {
		t.Errorf("session_secret rows = %d, want 1", count)
	}
}

func TestAuthServiceSetupOwnerValidation(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	for _, username := range []string{
		"", "   ", strings.Repeat("a", 41), "bad user", "bad@user", "café",
	} {
		if _, err := svc.SetupOwner(ctx, username, "correct-horse"); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("SetupOwner(%q) error = %v, want ErrInvalidInput", username, err)
		}
	}
	for _, password := range []string{"1234567", strings.Repeat("x", 73), strings.Repeat("é", 37)} {
		if _, err := svc.SetupOwner(ctx, "jesse", password); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("SetupOwner with a %d-byte password error = %v, want ErrInvalidInput", len(password), err)
		}
	}
	count, err := svc.UserCount(ctx)
	if err != nil {
		t.Fatalf("UserCount: %v", err)
	}
	if count != 0 {
		t.Fatalf("UserCount after rejected setups = %d, want 0", count)
	}

	user, err := svc.SetupOwner(ctx, "  Jesse ", "correct-horse")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}
	if user.Username != "jesse" {
		t.Errorf("Username = %q, want lowercased %q", user.Username, "jesse")
	}
	if user.Role != "owner" {
		t.Errorf("Role = %q, want %q", user.Role, "owner")
	}
	if user.SessionVersion != 1 {
		t.Errorf("SessionVersion = %d, want 1", user.SessionVersion)
	}
	if user.PasskeyCount != 0 {
		t.Errorf("PasskeyCount = %d, want 0", user.PasskeyCount)
	}
	if user.CreatedAt.IsZero() || user.UpdatedAt.IsZero() {
		t.Errorf("CreatedAt/UpdatedAt = %v/%v, want database timestamps", user.CreatedAt, user.UpdatedAt)
	}

	if _, err := svc.SetupOwner(ctx, "second", "correct-horse"); !errors.Is(err, service.ErrConflict) {
		t.Errorf("second SetupOwner error = %v, want ErrConflict", err)
	}
}

func TestAuthServiceSetupOwnerConcurrent(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	const callers = 8
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.SetupOwner(ctx, fmt.Sprintf("owner-%d", i), "correct-horse")
		}(i)
	}
	wg.Wait()

	successes, conflicts := 0, 0
	for i, err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, service.ErrConflict):
			conflicts++
		default:
			t.Errorf("concurrent SetupOwner caller %d error = %v, want nil or ErrConflict", i, err)
		}
	}
	if successes != 1 || conflicts != callers-1 {
		t.Fatalf("concurrent SetupOwner = %d successes, %d conflicts; want 1, %d",
			successes, conflicts, callers-1)
	}
	count, err := svc.UserCount(ctx)
	if err != nil {
		t.Fatalf("UserCount: %v", err)
	}
	if count != 1 {
		t.Errorf("UserCount = %d, want exactly 1", count)
	}
}

func TestAuthServiceAuthenticatePassword(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	owner, err := svc.SetupOwner(ctx, "jesse", "correct-horse")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}

	for _, username := range []string{"jesse", " Jesse ", "", "JESSE"} {
		user, err := svc.AuthenticatePassword(ctx, username, "correct-horse")
		if err != nil {
			t.Errorf("AuthenticatePassword(%q, valid) error = %v", username, err)
			continue
		}
		if user.ID != owner.ID {
			t.Errorf("AuthenticatePassword(%q) id = %d, want %d", username, user.ID, owner.ID)
		}
	}

	for _, tc := range []struct{ username, password string }{
		{"jesse", "wrong-password"},
		{"jesse", ""},
		{"missing", "correct-horse"},
		{"", "wrong-password"},
	} {
		if _, err := svc.AuthenticatePassword(ctx, tc.username, tc.password); !errors.Is(err, service.ErrUnauthorized) {
			t.Errorf("AuthenticatePassword(%q, %q) error = %v, want ErrUnauthorized", tc.username, tc.password, err)
		}
	}

	// With more than one user, an omitted username must not guess.
	if _, err := d.Exec(ctx,
		`INSERT INTO users (username, password_hash) VALUES ('other', 'x')`); err != nil {
		t.Fatalf("insert second user: %v", err)
	}
	if _, err := svc.AuthenticatePassword(ctx, "", "correct-horse"); !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("AuthenticatePassword without username and two users error = %v, want ErrUnauthorized", err)
	}
}

func TestAuthServiceChangePasswordAndBumpSessionVersion(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	user, err := svc.SetupOwner(ctx, "jesse", "correct-horse")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}

	for _, password := range []string{"1234567", strings.Repeat("x", 73)} {
		if _, err := svc.ChangePassword(ctx, user.ID, "correct-horse", password); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("ChangePassword to a %d-byte password error = %v, want ErrInvalidInput", len(password), err)
		}
	}
	if _, err := svc.ChangePassword(ctx, 999999, "correct-horse", "new-password"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ChangePassword for an unknown user error = %v, want ErrNotFound", err)
	}
	if _, err := svc.ChangePassword(ctx, user.ID, "wrong-password", "new-password"); !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("ChangePassword with a wrong current password error = %v, want ErrUnauthorized", err)
	}

	updated, err := svc.ChangePassword(ctx, user.ID, "correct-horse", "new-password")
	if err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if updated.SessionVersion != 2 {
		t.Errorf("SessionVersion after change = %d, want 2", updated.SessionVersion)
	}
	if _, err := svc.AuthenticatePassword(ctx, "jesse", "correct-horse"); !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("old password still authenticates: %v", err)
	}
	if _, err := svc.AuthenticatePassword(ctx, "jesse", "new-password"); err != nil {
		t.Errorf("new password does not authenticate: %v", err)
	}

	if err := svc.BumpSessionVersion(ctx, user.ID); err != nil {
		t.Fatalf("BumpSessionVersion: %v", err)
	}
	bumped, err := svc.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID after bump: %v", err)
	}
	if bumped.SessionVersion != 3 {
		t.Errorf("SessionVersion after bump = %d, want 3", bumped.SessionVersion)
	}
	if err := svc.BumpSessionVersion(ctx, 999999); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("BumpSessionVersion for an unknown user error = %v, want ErrNotFound", err)
	}
}

func TestAuthServiceResetPassword(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	if _, err := svc.ResetPassword(ctx, "", "new-password"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ResetPassword with no users error = %v, want ErrNotFound", err)
	}

	user, err := svc.SetupOwner(ctx, "jesse", "correct-horse")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}
	if _, err := svc.ResetPassword(ctx, "jesse", "short"); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("ResetPassword with a short password error = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.ResetPassword(ctx, "missing", "new-password"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ResetPassword for an unknown user error = %v, want ErrNotFound", err)
	}

	reset, err := svc.ResetPassword(ctx, " Jesse ", "reset-password")
	if err != nil {
		t.Fatalf("ResetPassword by username: %v", err)
	}
	if reset.SessionVersion != 2 {
		t.Errorf("SessionVersion after reset = %d, want 2", reset.SessionVersion)
	}
	if _, err := svc.AuthenticatePassword(ctx, "jesse", "reset-password"); err != nil {
		t.Errorf("reset password does not authenticate: %v", err)
	}

	// With exactly one user, an omitted username selects that user.
	reset, err = svc.ResetPassword(ctx, "", "single-user-password")
	if err != nil {
		t.Fatalf("ResetPassword with a single user and no username: %v", err)
	}
	if reset.ID != user.ID {
		t.Errorf("ResetPassword selected user %d, want %d", reset.ID, user.ID)
	}
	if reset.SessionVersion != 3 {
		t.Errorf("SessionVersion after second reset = %d, want 3", reset.SessionVersion)
	}

	if _, err := d.Exec(ctx,
		`INSERT INTO users (username, password_hash) VALUES ('other', 'x')`); err != nil {
		t.Fatalf("insert second user: %v", err)
	}
	if _, err := svc.ResetPassword(ctx, "", "another-password"); !errors.Is(err, service.ErrAmbiguousUser) {
		t.Errorf("ResetPassword without username and two users error = %v, want ErrAmbiguousUser", err)
	}
	if got := service.ErrAmbiguousUser.Error(); got != "multiple users exist; specify --username" {
		t.Errorf("ErrAmbiguousUser message = %q, want %q", got, "multiple users exist; specify --username")
	}
}

func TestAuthServiceGetUserAndPasskeyCount(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	owner, err := svc.SetupOwner(ctx, "jesse", "correct-horse")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}
	if _, err := d.Exec(ctx, `
		INSERT INTO passkeys (user_id, name, credential_id, public_key)
		VALUES (?, 'MacBook', ?, ?)`,
		owner.ID, []byte("credential-1"), []byte("public-key-1")); err != nil {
		t.Fatalf("insert passkey: %v", err)
	}

	byID, err := svc.GetUserByID(ctx, owner.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if byID.PasskeyCount != 1 {
		t.Errorf("PasskeyCount by id = %d, want 1", byID.PasskeyCount)
	}
	byName, err := svc.GetUserByUsername(ctx, " JESSE ")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if byName.ID != owner.ID || byName.PasskeyCount != 1 {
		t.Errorf("GetUserByUsername = id %d passkeys %d, want id %d passkeys 1",
			byName.ID, byName.PasskeyCount, owner.ID)
	}

	if _, err := svc.GetUserByID(ctx, 999999); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("GetUserByID(unknown) error = %v, want ErrNotFound", err)
	}
	if _, err := svc.GetUserByUsername(ctx, "missing"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("GetUserByUsername(unknown) error = %v, want ErrNotFound", err)
	}
}

func TestAuthServicePasskeyCount(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewAuthService(d)

	count, err := svc.PasskeyCount(ctx)
	if err != nil {
		t.Fatalf("PasskeyCount with no passkeys: %v", err)
	}
	if count != 0 {
		t.Fatalf("PasskeyCount with no passkeys = %d, want 0", count)
	}

	owner, err := svc.SetupOwner(ctx, "jesse", "correct-horse")
	if err != nil {
		t.Fatalf("SetupOwner: %v", err)
	}
	for i := 1; i <= 2; i++ {
		if _, err := d.Exec(ctx, `
			INSERT INTO passkeys (user_id, name, credential_id, public_key)
			VALUES (?, ?, ?, ?)`,
			owner.ID, fmt.Sprintf("key-%d", i),
			[]byte(fmt.Sprintf("credential-%d", i)),
			[]byte(fmt.Sprintf("public-key-%d", i))); err != nil {
			t.Fatalf("insert passkey %d: %v", i, err)
		}
	}

	count, err = svc.PasskeyCount(ctx)
	if err != nil {
		t.Fatalf("PasskeyCount: %v", err)
	}
	if count != 2 {
		t.Fatalf("PasskeyCount with two enrolled passkeys = %d, want 2", count)
	}
}
