package service_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

const (
	passkeyTestOrigin = "http://localhost:8080"
	passkeyTestRPID   = "localhost"
)

// softwareAuthenticator is a real software WebAuthn authenticator: it holds an
// ECDSA P-256 key, emits a none-format attestation with a COSE ES256 key, and
// signs assertions the way a hardware authenticator would.
type softwareAuthenticator struct {
	key          *ecdsa.PrivateKey
	credentialID []byte
	aaguid       []byte
}

func newSoftwareAuthenticator(t *testing.T) *softwareAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate authenticator key: %v", err)
	}
	credentialID := make([]byte, 32)
	if _, err := rand.Read(credentialID); err != nil {
		t.Fatalf("generate credential id: %v", err)
	}
	aaguid := make([]byte, 16)
	if _, err := rand.Read(aaguid); err != nil {
		t.Fatalf("generate aaguid: %v", err)
	}
	return &softwareAuthenticator{key: key, credentialID: credentialID, aaguid: aaguid}
}

const authenticatorFlags = protocol.FlagUserPresent | protocol.FlagUserVerified |
	protocol.FlagBackupEligible | protocol.FlagBackupState

func (a *softwareAuthenticator) coseKey(t *testing.T) []byte {
	t.Helper()
	raw, err := cbor.Marshal(map[int64]any{
		1:  int64(webauthncose.EllipticKey),
		3:  int64(webauthncose.AlgES256),
		-1: int64(webauthncose.P256),
		-2: a.key.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: a.key.PublicKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		t.Fatalf("marshal COSE key: %v", err)
	}
	return raw
}

func (a *softwareAuthenticator) registrationBody(t *testing.T, origin, rpID string, creation *protocol.CredentialCreation) []byte {
	t.Helper()
	clientData := marshalJSON(t, map[string]any{
		"type":        "webauthn.create",
		"challenge":   creation.Response.Challenge.String(),
		"origin":      origin,
		"crossOrigin": false,
	})
	rpIDHash := sha256.Sum256([]byte(rpID))
	coseKey := a.coseKey(t)
	authData := make([]byte, 0, 37+16+2+len(a.credentialID)+len(coseKey))
	authData = append(authData, rpIDHash[:]...)
	authData = append(authData, byte(authenticatorFlags|protocol.FlagAttestedCredentialData))
	authData = binary.BigEndian.AppendUint32(authData, 0)
	authData = append(authData, a.aaguid...)
	authData = binary.BigEndian.AppendUint16(authData, uint16(len(a.credentialID)))
	authData = append(authData, a.credentialID...)
	authData = append(authData, coseKey...)
	attestation := marshalCBOR(t, map[string]any{
		"fmt":      "none",
		"attStmt":  map[string]any{},
		"authData": authData,
	})
	return marshalJSON(t, map[string]any{
		"id":    b64(a.credentialID),
		"rawId": b64(a.credentialID),
		"type":  "public-key",
		"response": map[string]any{
			"attestationObject": b64(attestation),
			"clientDataJSON":    b64(clientData),
			"transports":        []string{"internal"},
		},
	})
}

func (a *softwareAuthenticator) assertionBody(t *testing.T, origin, rpID string, assertion *protocol.CredentialAssertion, userHandle []byte, signCount uint32) []byte {
	t.Helper()
	clientData := marshalJSON(t, map[string]any{
		"type":        "webauthn.get",
		"challenge":   assertion.Response.Challenge.String(),
		"origin":      origin,
		"crossOrigin": false,
	})
	rpIDHash := sha256.Sum256([]byte(rpID))
	authData := make([]byte, 0, 37)
	authData = append(authData, rpIDHash[:]...)
	authData = append(authData, byte(authenticatorFlags))
	authData = binary.BigEndian.AppendUint32(authData, signCount)
	clientHash := sha256.Sum256(clientData)
	signed := append(append([]byte{}, authData...), clientHash[:]...)
	digest := sha256.Sum256(signed)
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatalf("sign assertion: %v", err)
	}
	response := map[string]any{
		"authenticatorData": b64(authData),
		"clientDataJSON":    b64(clientData),
		"signature":         b64(signature),
	}
	if len(userHandle) > 0 {
		response["userHandle"] = b64(userHandle)
	}
	return marshalJSON(t, map[string]any{
		"id":       b64(a.credentialID),
		"rawId":    b64(a.credentialID),
		"type":     "public-key",
		"response": response,
	})
}

func b64(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

func marshalJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal JSON: %v", err)
	}
	return raw
}

func marshalCBOR(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := cbor.Marshal(value)
	if err != nil {
		t.Fatalf("marshal CBOR: %v", err)
	}
	return raw
}

func userIDBytes(id int64) []byte {
	raw := make([]byte, 8)
	binary.BigEndian.PutUint64(raw, uint64(id))
	return raw
}

func newPasskeyTest(t *testing.T) (*db.DB, *service.AuthService, *service.PasskeyService, int64) {
	t.Helper()
	ctx := context.Background()
	d := db.NewTestDB(t)
	auth := service.NewAuthService(d)
	user, err := auth.SetupOwner(ctx, "jesse", "correct horse battery")
	if err != nil {
		t.Fatalf("setup owner: %v", err)
	}
	return d, auth, service.NewPasskeyService(d, auth, "", "", nil), user.ID
}

func registerPasskey(t *testing.T, pks *service.PasskeyService, userID int64, authenticator *softwareAuthenticator) int64 {
	t.Helper()
	ctx := context.Background()
	challengeID, creation, err := pks.BeginRegistration(ctx, userID, passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	passkey, err := pks.FinishRegistration(ctx, userID, challengeID, "Test Passkey", passkeyTestOrigin,
		authenticator.registrationBody(t, passkeyTestOrigin, passkeyTestRPID, creation))
	if err != nil {
		t.Fatalf("FinishRegistration: %v", err)
	}
	return passkey.ID
}

func TestPasskeyRegistrationAndListing(t *testing.T) {
	ctx := context.Background()
	_, _, pks, userID := newPasskeyTest(t)
	if !pks.PasskeysEnabledForOrigin(passkeyTestOrigin) {
		t.Fatalf("PasskeysEnabledForOrigin(%q) = false, want true", passkeyTestOrigin)
	}

	authenticator := newSoftwareAuthenticator(t)
	challengeID, creation, err := pks.BeginRegistration(ctx, userID, passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	if challengeID == "" {
		t.Error("challenge id is empty")
	}
	if len(creation.Response.CredentialExcludeList) != 0 {
		t.Errorf("exclude list has %d entries, want 0", len(creation.Response.CredentialExcludeList))
	}
	if got := creation.Response.AuthenticatorSelection.ResidentKey; got != protocol.ResidentKeyRequirementPreferred {
		t.Errorf("resident key = %q, want %q", got, protocol.ResidentKeyRequirementPreferred)
	}
	if got := creation.Response.AuthenticatorSelection.UserVerification; got != protocol.VerificationPreferred {
		t.Errorf("user verification = %q, want %q", got, protocol.VerificationPreferred)
	}

	passkey, err := pks.FinishRegistration(ctx, userID, challengeID, "  My Laptop  ", passkeyTestOrigin,
		authenticator.registrationBody(t, passkeyTestOrigin, passkeyTestRPID, creation))
	if err != nil {
		t.Fatalf("FinishRegistration: %v", err)
	}
	if passkey.ID == 0 || passkey.UserID != userID {
		t.Errorf("passkey = %+v, want a stored passkey for user %d", passkey, userID)
	}
	if passkey.Name != "My Laptop" {
		t.Errorf("passkey name = %q, want trimmed %q", passkey.Name, "My Laptop")
	}
	if !passkey.BackupEligible || !passkey.BackupState {
		t.Errorf("backup flags = eligible %v state %v, want both true", passkey.BackupEligible, passkey.BackupState)
	}
	if passkey.CreatedAt.IsZero() {
		t.Error("passkey created_at is zero")
	}

	list, err := pks.ListPasskeys(ctx, userID)
	if err != nil {
		t.Fatalf("ListPasskeys: %v", err)
	}
	if len(list) != 1 || list[0].ID != passkey.ID {
		t.Fatalf("ListPasskeys = %+v, want one passkey with id %d", list, passkey.ID)
	}
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatalf("marshal passkeys: %v", err)
	}
	for _, forbidden := range []string{"public_key", "publicKey", "credential_id", "credentialID"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("passkey JSON %s contains %q", raw, forbidden)
		}
	}

	_, second, err := pks.BeginRegistration(ctx, userID, passkeyTestOrigin)
	if err != nil {
		t.Fatalf("second BeginRegistration: %v", err)
	}
	excluded := second.Response.CredentialExcludeList
	if len(excluded) != 1 || !bytes.Equal(excluded[0].CredentialID, authenticator.credentialID) {
		t.Errorf("exclude list = %+v, want the registered credential", excluded)
	}
}

func TestPasskeyRegistrationReplay(t *testing.T) {
	ctx := context.Background()
	_, _, pks, userID := newPasskeyTest(t)
	authenticator := newSoftwareAuthenticator(t)
	challengeID, creation, err := pks.BeginRegistration(ctx, userID, passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	body := authenticator.registrationBody(t, passkeyTestOrigin, passkeyTestRPID, creation)
	if _, err := pks.FinishRegistration(ctx, userID, challengeID, "", passkeyTestOrigin, body); err != nil {
		t.Fatalf("first FinishRegistration: %v", err)
	}
	if _, err := pks.FinishRegistration(ctx, userID, challengeID, "", passkeyTestOrigin, body); !errors.Is(err, service.ErrUnauthorized) {
		t.Fatalf("replayed FinishRegistration error = %v, want ErrUnauthorized", err)
	}
}

func TestPasskeyRegistrationExpires(t *testing.T) {
	ctx := context.Background()
	_, _, pks, userID := newPasskeyTest(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	pks.WithClock(func() time.Time { return now })

	authenticator := newSoftwareAuthenticator(t)
	challengeID, creation, err := pks.BeginRegistration(ctx, userID, passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	body := authenticator.registrationBody(t, passkeyTestOrigin, passkeyTestRPID, creation)
	now = now.Add(6 * time.Minute)
	if _, err := pks.FinishRegistration(ctx, userID, challengeID, "", passkeyTestOrigin, body); !errors.Is(err, service.ErrUnauthorized) {
		t.Fatalf("expired FinishRegistration error = %v, want ErrUnauthorized", err)
	}
}

func TestPasskeyRegistrationNameLimit(t *testing.T) {
	ctx := context.Background()
	_, _, pks, userID := newPasskeyTest(t)

	authenticator := newSoftwareAuthenticator(t)
	challengeID, creation, err := pks.BeginRegistration(ctx, userID, passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	eighty := strings.Repeat("é", 80)
	passkey, err := pks.FinishRegistration(ctx, userID, challengeID, eighty, passkeyTestOrigin,
		authenticator.registrationBody(t, passkeyTestOrigin, passkeyTestRPID, creation))
	if err != nil {
		t.Fatalf("FinishRegistration with 80 runes: %v", err)
	}
	if passkey.Name != eighty {
		t.Errorf("passkey name rune count = %d, want 80", len([]rune(passkey.Name)))
	}

	tooLong := newSoftwareAuthenticator(t)
	challengeID, creation, err = pks.BeginRegistration(ctx, userID, passkeyTestOrigin)
	if err != nil {
		t.Fatalf("second BeginRegistration: %v", err)
	}
	if _, err := pks.FinishRegistration(ctx, userID, challengeID, strings.Repeat("é", 81), passkeyTestOrigin,
		tooLong.registrationBody(t, passkeyTestOrigin, passkeyTestRPID, creation)); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("81-rune name error = %v, want ErrInvalidInput", err)
	}
}

func TestPasskeyDiscoverableLoginAndReplay(t *testing.T) {
	ctx := context.Background()
	d, _, pks, userID := newPasskeyTest(t)
	authenticator := newSoftwareAuthenticator(t)
	registerPasskey(t, pks, userID, authenticator)

	challengeID, assertion, err := pks.BeginLogin(ctx, "", passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	if len(assertion.Response.AllowedCredentials) != 0 {
		t.Errorf("discoverable login has %d allowed credentials, want 0", len(assertion.Response.AllowedCredentials))
	}
	body := authenticator.assertionBody(t, passkeyTestOrigin, passkeyTestRPID, assertion, userIDBytes(userID), 7)
	user, err := pks.FinishLogin(ctx, challengeID, passkeyTestOrigin, body)
	if err != nil {
		t.Fatalf("FinishLogin: %v", err)
	}
	if user == nil || user.ID != userID || user.Username != "jesse" {
		t.Fatalf("FinishLogin user = %+v, want user %d", user, userID)
	}

	var signCount int64
	var lastUsed sql.NullString
	if err := d.QueryRow(ctx, `SELECT sign_count, last_used_at FROM passkeys WHERE credential_id = ?`, authenticator.credentialID).Scan(&signCount, &lastUsed); err != nil {
		t.Fatalf("read passkey counter: %v", err)
	}
	if signCount != 7 {
		t.Errorf("stored sign_count = %d, want 7", signCount)
	}
	if !lastUsed.Valid {
		t.Error("stored last_used_at is NULL, want a timestamp")
	}

	if _, err := pks.FinishLogin(ctx, challengeID, passkeyTestOrigin, body); !errors.Is(err, service.ErrUnauthorized) {
		t.Fatalf("replayed FinishLogin error = %v, want ErrUnauthorized", err)
	}
}

func TestPasskeyCloneRejected(t *testing.T) {
	ctx := context.Background()
	d, _, pks, userID := newPasskeyTest(t)
	authenticator := newSoftwareAuthenticator(t)
	registerPasskey(t, pks, userID, authenticator)

	challengeID, assertion, err := pks.BeginLogin(ctx, "", passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	body := authenticator.assertionBody(t, passkeyTestOrigin, passkeyTestRPID, assertion, userIDBytes(userID), 9)
	if _, err := pks.FinishLogin(ctx, challengeID, passkeyTestOrigin, body); err != nil {
		t.Fatalf("first FinishLogin: %v", err)
	}

	challengeID, assertion, err = pks.BeginLogin(ctx, "", passkeyTestOrigin)
	if err != nil {
		t.Fatalf("second BeginLogin: %v", err)
	}
	body = authenticator.assertionBody(t, passkeyTestOrigin, passkeyTestRPID, assertion, userIDBytes(userID), 9)
	if _, err := pks.FinishLogin(ctx, challengeID, passkeyTestOrigin, body); !errors.Is(err, service.ErrUnauthorized) {
		t.Fatalf("clone FinishLogin error = %v, want ErrUnauthorized", err)
	}

	var signCount int64
	if err := d.QueryRow(ctx, `SELECT sign_count FROM passkeys WHERE credential_id = ?`, authenticator.credentialID).Scan(&signCount); err != nil {
		t.Fatalf("read passkey counter: %v", err)
	}
	if signCount != 9 {
		t.Errorf("stored sign_count after clone = %d, want 9", signCount)
	}
}

func TestPasskeyFinishLoginRejectsMissingCredentialUpdate(t *testing.T) {
	ctx := context.Background()
	d, _, pks, userID := newPasskeyTest(t)
	authenticator := newSoftwareAuthenticator(t)
	registerPasskey(t, pks, userID, authenticator)

	challengeID, assertion, err := pks.BeginLogin(ctx, "", passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	// Simulate the credential disappearing between assertion validation and
	// the sign-count update: RAISE(IGNORE) skips the row write.
	if _, err := d.Exec(ctx, `
		CREATE TRIGGER ignore_passkey_update BEFORE UPDATE OF sign_count ON passkeys
		BEGIN
			SELECT RAISE(IGNORE);
		END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	body := authenticator.assertionBody(t, passkeyTestOrigin, passkeyTestRPID, assertion, userIDBytes(userID), 11)
	if _, err := pks.FinishLogin(ctx, challengeID, passkeyTestOrigin, body); !errors.Is(err, service.ErrUnauthorized) {
		t.Fatalf("FinishLogin without a sign-count update error = %v, want ErrUnauthorized", err)
	}
	if _, err := d.Exec(ctx, `DROP TRIGGER ignore_passkey_update`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	var signCount int64
	if err := d.QueryRow(ctx, `SELECT sign_count FROM passkeys WHERE credential_id = ?`, authenticator.credentialID).Scan(&signCount); err != nil {
		t.Fatalf("read passkey counter: %v", err)
	}
	if signCount != 0 {
		t.Errorf("stored sign_count = %d, want unchanged 0", signCount)
	}
}

func TestPasskeyUsernameLogin(t *testing.T) {
	ctx := context.Background()
	_, _, pks, userID := newPasskeyTest(t)
	authenticator := newSoftwareAuthenticator(t)
	registerPasskey(t, pks, userID, authenticator)

	challengeID, assertion, err := pks.BeginLogin(ctx, "JESSE", passkeyTestOrigin)
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	if len(assertion.Response.AllowedCredentials) != 1 {
		t.Errorf("username login has %d allowed credentials, want 1", len(assertion.Response.AllowedCredentials))
	}
	body := authenticator.assertionBody(t, passkeyTestOrigin, passkeyTestRPID, assertion, nil, 3)
	if _, err := pks.FinishLogin(ctx, challengeID, passkeyTestOrigin, body); err != nil {
		t.Fatalf("FinishLogin: %v", err)
	}
}

func TestPasskeyDeleteBlocksLogin(t *testing.T) {
	ctx := context.Background()
	_, _, pks, userID := newPasskeyTest(t)
	authenticator := newSoftwareAuthenticator(t)
	passkeyID := registerPasskey(t, pks, userID, authenticator)

	if err := pks.DeletePasskey(ctx, userID, passkeyID); err != nil {
		t.Fatalf("DeletePasskey: %v", err)
	}
	list, err := pks.ListPasskeys(ctx, userID)
	if err != nil {
		t.Fatalf("ListPasskeys: %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("ListPasskeys after delete = %+v, want empty non-nil slice", list)
	}
	if err := pks.DeletePasskey(ctx, userID, passkeyID); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("second DeletePasskey error = %v, want ErrNotFound", err)
	}
	if _, _, err := pks.BeginLogin(ctx, "jesse", passkeyTestOrigin); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("username BeginLogin after delete error = %v, want ErrNotFound", err)
	}

	challengeID, assertion, err := pks.BeginLogin(ctx, "", passkeyTestOrigin)
	if err != nil {
		t.Fatalf("discoverable BeginLogin: %v", err)
	}
	body := authenticator.assertionBody(t, passkeyTestOrigin, passkeyTestRPID, assertion, userIDBytes(userID), 2)
	if _, err := pks.FinishLogin(ctx, challengeID, passkeyTestOrigin, body); !errors.Is(err, service.ErrUnauthorized) {
		t.Fatalf("FinishLogin after delete error = %v, want ErrUnauthorized", err)
	}
}

func TestPasskeyOriginRules(t *testing.T) {
	ctx := context.Background()
	d, auth, pks, userID := newPasskeyTest(t)

	for origin, want := range map[string]bool{
		"http://localhost:8080":                    true,
		"https://magic-kingdom.trout-rigel.ts.net": true,
		"http://magic-kingdom:8080":                false,
		"ftp://localhost":                          false,
	} {
		if got := pks.PasskeysEnabledForOrigin(origin); got != want {
			t.Errorf("PasskeysEnabledForOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
	if _, _, err := pks.BeginRegistration(ctx, userID, "http://magic-kingdom:8080"); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("BeginRegistration on plain-HTTP remote origin error = %v, want ErrInvalidInput", err)
	}

	httpsOrigin := "https://magic-kingdom.trout-rigel.ts.net"
	authenticator := newSoftwareAuthenticator(t)
	challengeID, creation, err := pks.BeginRegistration(ctx, userID, httpsOrigin)
	if err != nil {
		t.Fatalf("BeginRegistration on HTTPS origin: %v", err)
	}
	if _, err := pks.FinishRegistration(ctx, userID, challengeID, "HTTPS", httpsOrigin,
		authenticator.registrationBody(t, httpsOrigin, "magic-kingdom.trout-rigel.ts.net", creation)); err != nil {
		t.Fatalf("FinishRegistration on HTTPS origin: %v", err)
	}

	configured := service.NewPasskeyService(d, auth, "https://magic-kingdom.trout-rigel.ts.net/", "", nil)
	if !configured.PasskeysEnabledForOrigin(httpsOrigin) {
		t.Errorf("configured service disabled for its own origin")
	}
	if configured.PasskeysEnabledForOrigin(passkeyTestOrigin) {
		t.Errorf("configured service enabled for an origin outside EDITION_PUBLIC_URL")
	}

	bad := service.NewPasskeyService(d, auth, "", "magic-kingdom.trout-rigel.ts.net", []string{"http://magic-kingdom:8080"})
	if bad.PasskeysEnabledForOrigin(httpsOrigin) {
		t.Errorf("service with a plain-HTTP non-localhost RP origin reports enabled")
	}
	if _, _, err := bad.BeginRegistration(ctx, userID, httpsOrigin); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("BeginRegistration with invalid configured origin error = %v, want ErrInvalidInput", err)
	}
}

func TestPasskeyRPOriginsOnlyConfiguration(t *testing.T) {
	ctx := context.Background()
	d, auth, _, userID := newPasskeyTest(t)

	const (
		configuredOrigin = "https://magic-kingdom.trout-rigel.ts.net"
		configuredRPID   = "magic-kingdom.trout-rigel.ts.net"
		evilOrigin       = "https://evil.example"
	)
	pks := service.NewPasskeyService(d, auth, "", "", []string{configuredOrigin})

	if !pks.PasskeysEnabledForOrigin(configuredOrigin) {
		t.Fatalf("PasskeysEnabledForOrigin(%q) = false, want true from EDITION_RP_ORIGINS", configuredOrigin)
	}
	if !pks.PasskeysEnabledForOrigin(configuredOrigin + ":443") {
		t.Fatalf("PasskeysEnabledForOrigin(%q) = false, want true with explicit default HTTPS port", configuredOrigin+":443")
	}
	if pks.PasskeysEnabledForOrigin(evilOrigin) {
		t.Fatalf("PasskeysEnabledForOrigin(%q) = true, want false for an origin outside EDITION_RP_ORIGINS", evilOrigin)
	}

	// A registration bound to the configured origin and the RPID derived from
	// it succeeds with no EDITION_RP_ID or EDITION_PUBLIC_URL configured.
	authenticator := newSoftwareAuthenticator(t)
	challengeID, creation, err := pks.BeginRegistration(ctx, userID, configuredOrigin)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	if _, err := pks.FinishRegistration(ctx, userID, challengeID, "Configured RP origin", configuredOrigin,
		authenticator.registrationBody(t, configuredOrigin, configuredRPID, creation)); err != nil {
		t.Fatalf("FinishRegistration with the derived RPID: %v", err)
	}

	// A browser-submitted untrusted origin is evaluated against the configured
	// origin list, never against the request's own origin.
	evil := newSoftwareAuthenticator(t)
	challengeID, creation, err = pks.BeginRegistration(ctx, userID, configuredOrigin)
	if err != nil {
		t.Fatalf("second BeginRegistration: %v", err)
	}
	if _, err := pks.FinishRegistration(ctx, userID, challengeID, "Evil", evilOrigin,
		evil.registrationBody(t, evilOrigin, "evil.example", creation)); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("FinishRegistration from an untrusted origin error = %v, want ErrInvalidInput", err)
	}
}
