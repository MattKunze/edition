package api_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"golang.org/x/crypto/bcrypt"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

const (
	authTestUsername = "jesse"
	authTestPassword = "initial password"
)

// authTestStore adapts service.AuthService to api.AuthStore for handler tests
// that bypass app.New.
type authTestStore struct{ auth *service.AuthService }

func (s authTestStore) UserCount(ctx context.Context) (int, error) {
	return s.auth.UserCount(ctx)
}

func (s authTestStore) PasskeyCount(ctx context.Context) (int, error) {
	return s.auth.PasskeyCount(ctx)
}

func (s authTestStore) GetUserByID(ctx context.Context, id int64) (*api.AuthUser, error) {
	user, err := s.auth.GetUserByID(ctx, id)
	if errors.Is(err, service.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return authTestAPIUser(user), nil
}

func (s authTestStore) AuthenticatePassword(ctx context.Context, username, password string) (*api.AuthUser, error) {
	user, err := s.auth.AuthenticatePassword(ctx, username, password)
	if err != nil {
		return nil, err
	}
	return authTestAPIUser(user), nil
}

func authTestAPIUser(user *model.User) *api.AuthUser {
	if user == nil {
		return nil
	}
	return &api.AuthUser{
		ID:             user.ID,
		Username:       user.Username,
		SessionVersion: user.SessionVersion,
		PasskeyCount:   user.PasskeyCount,
	}
}

// authTestServer wires real services, a real SQLite schema, and a real HTTP
// server behind the router under test.
type authTestServer struct {
	db                   *db.DB
	auth                 *api.AuthManager
	authService          *service.AuthService
	passkeys             *service.PasskeyService
	deviceAuth           *service.DeviceAuthService
	tokens               *service.TokenService
	server               *httptest.Server
	deviceStartLimiter   *api.RateLimiter
	deviceApproveLimiter *api.RateLimiter
}

func newAuthTestServer(t *testing.T, authDisabled bool) *authTestServer {
	t.Helper()

	d := db.NewTestDB(t)
	authService := service.NewAuthService(d)
	tokens := service.NewTokenService(d)
	passkeys := service.NewPasskeyService(d, authService, "", "", nil)
	deviceAuth := service.NewDeviceAuthService(d, tokens, "https://edition.example")
	loginLimiter := api.NewRateLimiter(10, 5*time.Minute)
	passkeyBeginLimiter := api.NewRateLimiter(20, 5*time.Minute)
	deviceStartLimiter := api.NewRateLimiter(10, 5*time.Minute)
	deviceTokenLimiter := api.NewRateLimiter(60, 5*time.Minute)
	deviceApproveLimiter := api.NewRateLimiter(15, 5*time.Minute)

	auth, err := api.NewAuthManager("", "", "api-handlers-auth-test-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(authTestStore{auth: authService}).
		WithTokenVerifier(tokens).
		WithAuthDisabled(authDisabled).
		WithLoginRateLimiter(loginLimiter).
		WithPasskeysEnabled(func(r *http.Request) bool {
			return passkeys.PasskeysEnabledForOrigin(api.RequestOrigin(r))
		})

	stream := service.NewStreamService(d)
	router := api.NewRouter(api.RouterDeps{
		Auth:                 auth,
		AuthService:          authService,
		Passkeys:             passkeys,
		DeviceAuth:           deviceAuth,
		LoginLimiter:         loginLimiter,
		PasskeyBeginLimiter:  passkeyBeginLimiter,
		DeviceStartLimiter:   deviceStartLimiter,
		DeviceTokenLimiter:   deviceTokenLimiter,
		DeviceApproveLimiter: deviceApproveLimiter,
		Stream:               stream,
		Mutations:            service.NewMutationService(d, nil),
		Saved:                service.NewSavedService(d, feeds.NewSafeHTTPClient(2*time.Second, false), nil, stream, false),
		Feeds:                service.NewFeedService(d, nil, nil, nil),
		Topics:               service.NewTopicService(d, nil),
		Tokens:               tokens,
		SPAFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)},
		},
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	return &authTestServer{
		db:                   d,
		auth:                 auth,
		authService:          authService,
		passkeys:             passkeys,
		deviceAuth:           deviceAuth,
		tokens:               tokens,
		server:               server,
		deviceStartLimiter:   deviceStartLimiter,
		deviceApproveLimiter: deviceApproveLimiter,
	}
}

func (s *authTestServer) url(path string) string { return s.server.URL + path }

func (s *authTestServer) client(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	return &http.Client{Jar: jar}
}

// authTestRequest sends one JSON request with an optional browser cookie or
// Bearer token and returns the response plus its body.
func authTestRequest(t *testing.T, client *http.Client, method, target string, body any, cookie *http.Cookie, bearer string) (*http.Response, []byte) {
	t.Helper()

	var reader io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(value)
	case json.RawMessage:
		reader = bytes.NewReader(value)
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s %s body: %v", method, target, err)
		}
		reader = bytes.NewReader(raw)
	}

	request, err := http.NewRequest(method, target, reader)
	if err != nil {
		t.Fatalf("build %s %s: %v", method, target, err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://localhost")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	if bearer != "" {
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	payload, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("%s %s: read body: %v", method, target, err)
	}
	return response, payload
}

func authTestWantStatus(t *testing.T, response *http.Response, payload []byte, want int) {
	t.Helper()
	if response.StatusCode != want {
		t.Fatalf("%s %s status = %d, want %d; body = %s",
			response.Request.Method, response.Request.URL, response.StatusCode, want, payload)
	}
}

func authTestDecode(t *testing.T, payload []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(payload, out); err != nil {
		t.Fatalf("decode response %q: %v", payload, err)
	}
}

func authTestError(t *testing.T, payload []byte) string {
	t.Helper()
	var body map[string]string
	authTestDecode(t, payload, &body)
	return body["error"]
}

func authTestResponseCookie(t *testing.T, response *http.Response, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("%s %s set no %s cookie", response.Request.Method, response.Request.URL, name)
	return nil
}

func authTestSessionCookie(t *testing.T, response *http.Response) *http.Cookie {
	t.Helper()
	return authTestResponseCookie(t, response, api.SessionCookieName)
}

// authTestSetupOwner creates the owner account over HTTP and returns the
// session cookie from the 201 response.
func authTestSetupOwner(t *testing.T, srv *authTestServer) *http.Cookie {
	t.Helper()
	response, payload := authTestRequest(t, srv.client(t), http.MethodPost, srv.url("/api/auth/setup"),
		map[string]string{"username": authTestUsername, "password": authTestPassword}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusCreated)
	return authTestSessionCookie(t, response)
}

type authTestSetupResult struct {
	status int
	cookie *http.Cookie
	body   []byte
}

// authTestPostSetup runs one setup request without touching *testing.T so it
// can run in a goroutine.
func authTestPostSetup(baseURL string) authTestSetupResult {
	response, err := http.Post(baseURL+"/api/auth/setup", "application/json",
		strings.NewReader(`{"username":"jesse","password":"initial password"}`))
	if err != nil {
		return authTestSetupResult{status: -1}
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	result := authTestSetupResult{status: response.StatusCode, body: payload}
	for _, cookie := range response.Cookies() {
		if cookie.Name == api.SessionCookieName {
			result.cookie = cookie
		}
	}
	return result
}

func TestRequestOrigin(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		proto   string
		origin  string
		withTLS bool
		want    string
	}{
		{name: "plain http", host: "edition.local:8080", want: "http://edition.local:8080"},
		{name: "tls", host: "edition.local", withTLS: true, want: "https://edition.local"},
		{name: "forwarded https", host: "edition.local", proto: "HTTPS", want: "https://edition.local"},
		{name: "https origin wins", host: "127.0.0.1:8080", origin: "https://magic-kingdom.trout-rigel.ts.net", want: "https://magic-kingdom.trout-rigel.ts.net"},
		{name: "localhost origin wins", host: "127.0.0.1:8080", origin: "http://localhost:8080", want: "http://localhost:8080"},
		{name: "invalid origin falls back", host: "edition.local", origin: "not an origin", want: "http://edition.local"},
		{name: "origin with path falls back", host: "edition.local", origin: "https://edition.example/device?code=K7PM-4W9X", want: "http://edition.local"},
		{name: "non-http origin falls back", host: "edition.local", origin: "ftp://edition.example", want: "http://edition.local"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/api/auth/setup", nil)
			if tc.withTLS {
				request.TLS = &tls.ConnectionState{}
			}
			if tc.proto != "" {
				request.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if tc.origin != "" {
				request.Header.Set("Origin", tc.origin)
			}
			if got := api.RequestOrigin(request); got != tc.want {
				t.Fatalf("RequestOrigin = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAuthSetupHandlerValidation(t *testing.T) {
	srv := newAuthTestServer(t, false)
	client := srv.client(t)

	const invalidMessage = "username must be 1-40 chars [a-zA-Z0-9._-] and password must be between 8 and 72 bytes"

	response, payload := authTestRequest(t, client, http.MethodPost, srv.url("/api/auth/setup"),
		map[string]string{"username": "bad name", "password": "long enough password"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != invalidMessage {
		t.Fatalf("invalid username error = %q, want %q", got, invalidMessage)
	}

	response, payload = authTestRequest(t, client, http.MethodPost, srv.url("/api/auth/setup"),
		map[string]string{"username": "jesse", "password": "short"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != invalidMessage {
		t.Fatalf("short password error = %q, want %q", got, invalidMessage)
	}

	response, payload = authTestRequest(t, client, http.MethodPost, srv.url("/api/auth/setup"),
		map[string]string{"username": authTestUsername, "password": authTestPassword}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusCreated)

	var status api.AuthStatusResponse
	authTestDecode(t, payload, &status)
	if !status.AuthEnabled || status.SetupRequired || !status.Authenticated ||
		status.AuthMethod != "password" || status.Username != authTestUsername ||
		status.PasskeyCount != 0 || !status.PasskeysEnabled {
		t.Fatalf("setup status = %+v, want enabled/not-setup/authenticated/password/jesse/0/true", status)
	}

	response, payload = authTestRequest(t, client, http.MethodPost, srv.url("/api/auth/setup"),
		map[string]string{"username": "second", "password": "another long password"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusConflict)
	if got := authTestError(t, payload); got != "setup already completed" {
		t.Fatalf("second setup error = %q, want %q", got, "setup already completed")
	}
}

// authTestSoftwareAuthenticator is a real software WebAuthn authenticator. It
// holds an ECDSA P-256 key and signs registrations and assertions the way a
// hardware authenticator would.
type authTestSoftwareAuthenticator struct {
	key          *ecdsa.PrivateKey
	credentialID []byte
	aaguid       []byte
}

func newAuthTestAuthenticator(t *testing.T) *authTestSoftwareAuthenticator {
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
	return &authTestSoftwareAuthenticator{key: key, credentialID: credentialID, aaguid: aaguid}
}

const authTestAuthenticatorFlags = protocol.FlagUserPresent | protocol.FlagUserVerified |
	protocol.FlagBackupEligible | protocol.FlagBackupState

func (a *authTestSoftwareAuthenticator) coseKey(t *testing.T) []byte {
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

func (a *authTestSoftwareAuthenticator) registrationBody(t *testing.T, origin, rpID string, creation *protocol.CredentialCreation) []byte {
	t.Helper()
	clientData := authTestMarshalJSON(t, map[string]any{
		"type":        "webauthn.create",
		"challenge":   creation.Response.Challenge.String(),
		"origin":      origin,
		"crossOrigin": false,
	})
	rpIDHash := sha256.Sum256([]byte(rpID))
	coseKey := a.coseKey(t)
	authData := make([]byte, 0, 37+16+2+len(a.credentialID)+len(coseKey))
	authData = append(authData, rpIDHash[:]...)
	authData = append(authData, byte(authTestAuthenticatorFlags|protocol.FlagAttestedCredentialData))
	authData = binary.BigEndian.AppendUint32(authData, 0)
	authData = append(authData, a.aaguid...)
	authData = binary.BigEndian.AppendUint16(authData, uint16(len(a.credentialID)))
	authData = append(authData, a.credentialID...)
	authData = append(authData, coseKey...)
	attestation := authTestMarshalCBOR(t, map[string]any{
		"fmt":      "none",
		"attStmt":  map[string]any{},
		"authData": authData,
	})
	return authTestMarshalJSON(t, map[string]any{
		"id":    authTestB64(a.credentialID),
		"rawId": authTestB64(a.credentialID),
		"type":  "public-key",
		"response": map[string]any{
			"attestationObject": authTestB64(attestation),
			"clientDataJSON":    authTestB64(clientData),
			"transports":        []string{"internal"},
		},
	})
}

func (a *authTestSoftwareAuthenticator) assertionBody(t *testing.T, origin, rpID string, assertion *protocol.CredentialAssertion, userHandle []byte, signCount uint32) []byte {
	t.Helper()
	clientData := authTestMarshalJSON(t, map[string]any{
		"type":        "webauthn.get",
		"challenge":   assertion.Response.Challenge.String(),
		"origin":      origin,
		"crossOrigin": false,
	})
	rpIDHash := sha256.Sum256([]byte(rpID))
	authData := make([]byte, 0, 37)
	authData = append(authData, rpIDHash[:]...)
	authData = append(authData, byte(authTestAuthenticatorFlags))
	authData = binary.BigEndian.AppendUint32(authData, signCount)
	clientHash := sha256.Sum256(clientData)
	signed := append(append([]byte{}, authData...), clientHash[:]...)
	digest := sha256.Sum256(signed)
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatalf("sign assertion: %v", err)
	}
	response := map[string]any{
		"authenticatorData": authTestB64(authData),
		"clientDataJSON":    authTestB64(clientData),
		"signature":         authTestB64(signature),
	}
	if len(userHandle) > 0 {
		response["userHandle"] = authTestB64(userHandle)
	}
	return authTestMarshalJSON(t, map[string]any{
		"id":       authTestB64(a.credentialID),
		"rawId":    authTestB64(a.credentialID),
		"type":     "public-key",
		"response": response,
	})
}

func authTestB64(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

func authTestMarshalJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal JSON: %v", err)
	}
	return raw
}

func authTestMarshalCBOR(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := cbor.Marshal(value)
	if err != nil {
		t.Fatalf("marshal CBOR: %v", err)
	}
	return raw
}

func authTestUserIDBytes(id int64) []byte {
	raw := make([]byte, 8)
	binary.BigEndian.PutUint64(raw, uint64(id))
	return raw
}

func TestPasskeyHTTPFlow(t *testing.T) {
	ctx := context.Background()
	srv := newAuthTestServer(t, false)
	setupCookie := authTestSetupOwner(t, srv)

	user, err := srv.authService.GetUserByUsername(ctx, authTestUsername)
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	origin, rpID := "http://localhost", "localhost"
	authenticator := newAuthTestAuthenticator(t)

	// Begin registration with the browser session.
	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/register/begin"),
		map[string]any{}, setupCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var beginRegistration struct {
		ChallengeID string                      `json:"challenge_id"`
		Options     protocol.CredentialCreation `json:"options"`
	}
	authTestDecode(t, payload, &beginRegistration)
	if beginRegistration.ChallengeID == "" || len(beginRegistration.Options.Response.Challenge) == 0 {
		t.Fatalf("begin registration = %+v, want challenge id and options", beginRegistration)
	}

	// Finish registration with a real attestation.
	registrationBody := authenticator.registrationBody(t, origin, rpID, &beginRegistration.Options)
	finishRequest := map[string]any{
		"challenge_id": beginRegistration.ChallengeID,
		"name":         "  My Laptop  ",
		"credential":   json.RawMessage(registrationBody),
	}
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/register/finish"),
		finishRequest, setupCookie, "")
	authTestWantStatus(t, response, payload, http.StatusCreated)
	var finished struct {
		Passkey model.Passkey          `json:"passkey"`
		Auth    api.AuthStatusResponse `json:"auth"`
	}
	authTestDecode(t, payload, &finished)
	if finished.Passkey.ID == 0 || finished.Passkey.Name != "My Laptop" || finished.Passkey.UserID != user.ID {
		t.Fatalf("registered passkey = %+v, want stored My Laptop for user %d", finished.Passkey, user.ID)
	}
	if !finished.Auth.Authenticated || finished.Auth.AuthMethod != "passkey" ||
		finished.Auth.PasskeyCount != 1 || finished.Auth.Username != authTestUsername {
		t.Fatalf("registration auth = %+v, want authenticated passkey with 1 passkey", finished.Auth)
	}
	upgradedCookie := authTestSessionCookie(t, response)
	claimsRequest := httptest.NewRequest(http.MethodGet, "/api/sidebar", nil)
	claimsRequest.AddCookie(upgradedCookie)
	if claims, ok := srv.auth.SessionFromRequest(claimsRequest); !ok || claims.AuthMethod != "passkey" || claims.UserID != user.ID {
		t.Fatalf("upgraded session claims = %+v (ok=%v), want passkey user %d", claims, ok, user.ID)
	}

	// Signed out, status still advertises the enrolled passkey so the login
	// screen can offer passkey sign-in.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/auth/status"), nil, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var signedOut api.AuthStatusResponse
	authTestDecode(t, payload, &signedOut)
	if signedOut.Authenticated || !signedOut.PasskeysEnabled || signedOut.PasskeyCount != 1 {
		t.Fatalf("unauthenticated status = %+v, want authenticated false, passkeys_enabled true, passkey_count 1", signedOut)
	}

	// Signing out everywhere reports the same availability.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/logout-all"), nil, upgradedCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var loggedOut api.AuthStatusResponse
	authTestDecode(t, payload, &loggedOut)
	if loggedOut.Authenticated || !loggedOut.PasskeysEnabled || loggedOut.PasskeyCount != 1 {
		t.Fatalf("logout-all status = %+v, want authenticated false, passkeys_enabled true, passkey_count 1", loggedOut)
	}

	// logout-all invalidated every session, so sign back in to continue.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/login"),
		map[string]string{"password": authTestPassword}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	sessionCookie := authTestSessionCookie(t, response)

	// Listing never leaks key material.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/settings/passkeys"),
		nil, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var listed struct {
		Passkeys []model.Passkey `json:"passkeys"`
	}
	authTestDecode(t, payload, &listed)
	if len(listed.Passkeys) != 1 || listed.Passkeys[0].ID != finished.Passkey.ID || listed.Passkeys[0].Name != "My Laptop" {
		t.Fatalf("listed passkeys = %+v, want the registered passkey", listed.Passkeys)
	}
	for _, forbidden := range []string{"public_key", "publicKey", "credential_id", "credentialID"} {
		if strings.Contains(string(payload), forbidden) {
			t.Fatalf("passkey listing contains %q: %s", forbidden, payload)
		}
	}

	// A challenge is single use.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/register/finish"),
		finishRequest, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusUnauthorized)

	// Discoverable login with a real assertion.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/login/begin"),
		nil, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var beginLogin struct {
		ChallengeID string                       `json:"challenge_id"`
		Options     protocol.CredentialAssertion `json:"options"`
	}
	authTestDecode(t, payload, &beginLogin)
	if len(beginLogin.Options.Response.AllowedCredentials) != 0 {
		t.Fatalf("discoverable login has %d allowed credentials, want 0", len(beginLogin.Options.Response.AllowedCredentials))
	}
	assertionBody := authenticator.assertionBody(t, origin, rpID, &beginLogin.Options,
		authTestUserIDBytes(user.ID), 7)
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/login/finish"),
		map[string]any{
			"challenge_id": beginLogin.ChallengeID,
			"credential":   json.RawMessage(assertionBody),
		}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var loginStatus api.AuthStatusResponse
	authTestDecode(t, payload, &loginStatus)
	if !loginStatus.Authenticated || loginStatus.AuthMethod != "passkey" ||
		loginStatus.Username != authTestUsername || loginStatus.PasskeyCount != 1 {
		t.Fatalf("passkey login status = %+v, want authenticated passkey jesse with 1 passkey", loginStatus)
	}
	loginCookie := authTestSessionCookie(t, response)

	var signCount int64
	var lastUsed sql.NullString
	if err := srv.db.QueryRow(ctx,
		`SELECT sign_count, last_used_at FROM passkeys WHERE credential_id = ?`,
		authenticator.credentialID).Scan(&signCount, &lastUsed); err != nil {
		t.Fatalf("read passkey counter: %v", err)
	}
	if signCount != 7 || !lastUsed.Valid {
		t.Fatalf("stored sign_count/last_used_at = %d/%v, want 7 and a timestamp", signCount, lastUsed)
	}

	// Deleting the passkey blocks further logins.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodDelete,
		srv.url(fmt.Sprintf("/api/settings/passkeys/%d", finished.Passkey.ID)), nil, loginCookie, "")
	authTestWantStatus(t, response, payload, http.StatusNoContent)
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/auth/status"), nil, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var afterDelete api.AuthStatusResponse
	authTestDecode(t, payload, &afterDelete)
	if afterDelete.PasskeyCount != 0 {
		t.Fatalf("unauthenticated status passkey_count after delete = %d, want 0", afterDelete.PasskeyCount)
	}
	response, payload = authTestRequest(t, &http.Client{}, http.MethodDelete,
		srv.url(fmt.Sprintf("/api/settings/passkeys/%d", finished.Passkey.ID)), nil, loginCookie, "")
	authTestWantStatus(t, response, payload, http.StatusNotFound)

	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/login/begin"),
		nil, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	authTestDecode(t, payload, &beginLogin)
	assertionBody = authenticator.assertionBody(t, origin, rpID, &beginLogin.Options,
		authTestUserIDBytes(user.ID), 8)
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/login/finish"),
		map[string]any{
			"challenge_id": beginLogin.ChallengeID,
			"credential":   json.RawMessage(assertionBody),
		}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusUnauthorized)
}

func TestPasskeyLoginRejectsBearer(t *testing.T) {
	srv := newAuthTestServer(t, false)
	authTestSetupOwner(t, srv)
	token, plaintext, err := srv.tokens.CreateToken(context.Background(), "cli", nil)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}

	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/register/begin"),
		map[string]any{}, nil, plaintext)
	authTestWantStatus(t, response, payload, http.StatusForbidden)

	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/settings/passkeys"),
		nil, nil, plaintext)
	authTestWantStatus(t, response, payload, http.StatusForbidden)

	response, payload = authTestRequest(t, &http.Client{}, http.MethodDelete,
		srv.url(fmt.Sprintf("/api/settings/passkeys/%d", token.ID)), nil, nil, plaintext)
	authTestWantStatus(t, response, payload, http.StatusForbidden)
}

func TestAuthPasswordChangeRequiresDatabaseUser(t *testing.T) {
	auth, err := api.NewAuthManager("env password", "", "env-only-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	router := api.NewRouter(api.RouterDeps{
		Auth:  auth,
		SPAFS: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)}},
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	loginRequest, err := http.NewRequest(http.MethodPost, server.URL+"/api/auth/login",
		strings.NewReader(`{"password":"env password"}`))
	if err != nil {
		t.Fatalf("build login request: %v", err)
	}
	loginRequest.Header.Set("Content-Type", "application/json")
	loginResponse, err := http.DefaultClient.Do(loginRequest)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer loginResponse.Body.Close()
	if loginResponse.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, want 200", loginResponse.StatusCode)
	}
	var cookie *http.Cookie
	for _, candidate := range loginResponse.Cookies() {
		if candidate.Name == api.SessionCookieName {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("login set no session cookie")
	}

	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, server.URL+"/api/auth/password",
		map[string]string{"current_password": "env password", "new_password": "another password"}, cookie, "")
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "password change requires a database account" {
		t.Fatalf("password change error = %q, want database account message", got)
	}
}

func TestDeviceCodeHTTPFlow(t *testing.T) {
	ctx := context.Background()
	srv := newAuthTestServer(t, false)
	sessionCookie := authTestSetupOwner(t, srv)

	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/start"),
		map[string]string{"client_name": "edition-cli (macbook)"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var start model.DeviceAuthStart
	authTestDecode(t, payload, &start)
	if start.DeviceCode == "" {
		t.Fatal("device_code is empty")
	}
	if !regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(start.UserCode) {
		t.Fatalf("user_code = %q, want XXXX-XXXX from the unambiguous alphabet", start.UserCode)
	}
	if start.VerificationURI != "https://edition.example/device" {
		t.Fatalf("verification_uri = %q, want https://edition.example/device", start.VerificationURI)
	}
	if !strings.HasSuffix(start.VerificationURIComplete, "/device?code="+start.UserCode) {
		t.Fatalf("verification_uri_complete = %q, want the formatted user code", start.VerificationURIComplete)
	}
	if start.ExpiresIn != 600 || start.Interval != 5 {
		t.Fatalf("expires_in/interval = %d/%d, want 600/5", start.ExpiresIn, start.Interval)
	}

	// Only the hash is stored.
	var plaintextRows, hashRows int
	if err := srv.db.QueryRow(ctx,
		`SELECT count(*) FROM device_auth_codes WHERE device_code_hash = ?`, start.DeviceCode).Scan(&plaintextRows); err != nil {
		t.Fatalf("count plaintext device codes: %v", err)
	}
	sum := sha256.Sum256([]byte(start.DeviceCode))
	if err := srv.db.QueryRow(ctx,
		`SELECT count(*) FROM device_auth_codes WHERE device_code_hash = ?`, hex.EncodeToString(sum[:])).Scan(&hashRows); err != nil {
		t.Fatalf("count hashed device codes: %v", err)
	}
	if plaintextRows != 0 || hashRows != 1 {
		t.Fatalf("stored plaintext/hashed device codes = %d/%d, want 0/1", plaintextRows, hashRows)
	}

	poll := func(deviceCode string) (*http.Response, []byte) {
		return authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/token"),
			map[string]string{"device_code": deviceCode}, nil, "")
	}

	response, payload = poll(start.DeviceCode)
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "authorization_pending" {
		t.Fatalf("first poll error = %q, want authorization_pending", got)
	}
	response, payload = poll(start.DeviceCode)
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "slow_down" {
		t.Fatalf("fast poll error = %q, want slow_down", got)
	}

	// Lookup normalizes case and dashes.
	normalized := strings.ToLower(strings.ReplaceAll(start.UserCode, "-", ""))
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet,
		srv.url("/api/auth/device/lookup?code="+normalized), nil, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var lookup model.DeviceAuthLookup
	authTestDecode(t, payload, &lookup)
	if lookup.UserCode != start.UserCode || lookup.ClientName != "edition-cli (macbook)" || lookup.Status != "pending" {
		t.Fatalf("lookup = %+v, want pending edition-cli with formatted code", lookup)
	}
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet,
		srv.url("/api/auth/device/lookup?code=ZZZZ-ZZZZ"), nil, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusNotFound)

	// Approve and redeem exactly once.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/approve"),
		map[string]any{"user_code": normalized, "approve": true}, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var approval struct {
		Status     string `json:"status"`
		ClientName string `json:"client_name"`
	}
	authTestDecode(t, payload, &approval)
	if approval.Status != "approved" || approval.ClientName != "edition-cli (macbook)" {
		t.Fatalf("approval = %+v, want approved edition-cli", approval)
	}

	response, payload = poll(start.DeviceCode)
	authTestWantStatus(t, response, payload, http.StatusOK)
	var token model.DeviceAuthToken
	authTestDecode(t, payload, &token)
	if !strings.HasPrefix(token.AccessToken, "ed_") || token.TokenType != "Bearer" ||
		token.TokenID == 0 || token.Name != "edition-cli (macbook)" {
		t.Fatalf("device token = %+v, want an ed_ Bearer token", token)
	}
	response, payload = poll(start.DeviceCode)
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "invalid_grant" {
		t.Fatalf("replayed poll error = %q, want invalid_grant", got)
	}

	// The issued token works and is immediately revocable.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/sidebar"),
		nil, nil, token.AccessToken)
	authTestWantStatus(t, response, payload, http.StatusOK)
	response, payload = authTestRequest(t, &http.Client{}, http.MethodDelete,
		srv.url(fmt.Sprintf("/api/settings/tokens/%d", token.TokenID)), nil, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusNoContent)
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/sidebar"),
		nil, nil, token.AccessToken)
	authTestWantStatus(t, response, payload, http.StatusUnauthorized)

	// Denial is reported as access_denied exactly once.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/start"),
		map[string]string{"client_name": "denied client"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var deniedStart model.DeviceAuthStart
	authTestDecode(t, payload, &deniedStart)
	response, payload = poll(deniedStart.DeviceCode)
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/approve"),
		map[string]any{"user_code": deniedStart.UserCode, "approve": false}, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	authTestDecode(t, payload, &approval)
	if approval.Status != "denied" {
		t.Fatalf("denial status = %q, want denied", approval.Status)
	}
	response, payload = poll(deniedStart.DeviceCode)
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "access_denied" {
		t.Fatalf("denied poll error = %q, want access_denied", got)
	}

	// Two concurrent polls deliver a token to at most one caller.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/start"),
		map[string]string{"client_name": "race client"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var raceStart model.DeviceAuthStart
	authTestDecode(t, payload, &raceStart)
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/approve"),
		map[string]any{"user_code": raceStart.UserCode, "approve": true}, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)

	statuses := make(chan int, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- authTestPollStatus(srv.server.URL, raceStart.DeviceCode)
		}()
	}
	wg.Wait()
	close(statuses)
	successes := 0
	for status := range statuses {
		switch status {
		case http.StatusOK:
			successes++
		case http.StatusBadRequest:
		default:
			t.Errorf("concurrent poll status = %d, want 200 or 400", status)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent token deliveries = %d, want exactly 1", successes)
	}

	// Expired codes report expired_token.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/start"),
		map[string]string{"client_name": "expired client"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var expiredStart model.DeviceAuthStart
	authTestDecode(t, payload, &expiredStart)
	srv.deviceAuth.WithClock(func() time.Time { return time.Now().Add(11 * time.Minute) })
	response, payload = poll(expiredStart.DeviceCode)
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "expired_token" {
		t.Fatalf("expired poll error = %q, want expired_token", got)
	}
}

// authTestPollStatus posts one device token request without touching testing.T.
func authTestPollStatus(baseURL, deviceCode string) int {
	body, _ := json.Marshal(map[string]string{"device_code": deviceCode})
	response, err := http.Post(baseURL+"/api/auth/device/token", "application/json", bytes.NewReader(body))
	if err != nil {
		return -1
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode
}

func TestDeviceCodeHandlerValidation(t *testing.T) {
	srv := newAuthTestServer(t, false)
	sessionCookie := authTestSetupOwner(t, srv)

	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/start"),
		map[string]string{"client_name": "   "}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusBadRequest)

	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/token"),
		map[string]string{"device_code": "not-a-device-code"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "invalid_grant" {
		t.Fatalf("unknown device code error = %q, want invalid_grant", got)
	}

	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/approve"),
		map[string]any{"user_code": "ABCD-EFGH"}, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
	if got := authTestError(t, payload); got != "approve is required" {
		t.Fatalf("missing approve error = %q, want approve is required", got)
	}
}

func TestDeviceStartRateLimit(t *testing.T) {
	srv := newAuthTestServer(t, false)
	for i := 0; i < 10; i++ {
		response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/start"),
			map[string]string{"client_name": fmt.Sprintf("client %d", i)}, nil, "")
		authTestWantStatus(t, response, payload, http.StatusOK)
	}
	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/start"),
		map[string]string{"client_name": "one too many"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusTooManyRequests)
	if response.Header.Get("Retry-After") == "" {
		t.Fatal("429 response has no Retry-After header")
	}
}

func TestPasskeyLoginBeginRateLimit(t *testing.T) {
	srv := newAuthTestServer(t, false)

	for i := 0; i < 20; i++ {
		response, payload := authTestRequest(t, &http.Client{}, http.MethodPost,
			srv.url("/api/auth/passkey/login/begin"), nil, nil, "")
		authTestWantStatus(t, response, payload, http.StatusOK)
	}
	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost,
		srv.url("/api/auth/passkey/login/begin"), nil, nil, "")
	authTestWantStatus(t, response, payload, http.StatusTooManyRequests)
	if got := response.Header.Get("Retry-After"); got == "" {
		t.Fatal("429 response has no Retry-After header")
	}
	if got := authTestError(t, payload); got != "too many requests" {
		t.Fatalf("rate limit error = %q, want too many requests", got)
	}
}

func TestTokenSettingsScopedToSessionUser(t *testing.T) {
	ctx := context.Background()
	srv := newAuthTestServer(t, false)
	ownerCookie := authTestSetupOwner(t, srv)

	var legacyID int64
	if err := srv.db.WriteQueryRow(ctx, `
		INSERT INTO api_tokens (name, token_prefix, token_hash, user_id)
		VALUES ('legacy null user', 'ed_legacy0', 'legacy-null-hash', NULL)
		RETURNING id`).Scan(&legacyID); err != nil {
		t.Fatalf("insert legacy token: %v", err)
	}

	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/settings/tokens"),
		map[string]string{"name": "owner token"}, ownerCookie, "")
	authTestWantStatus(t, response, payload, http.StatusCreated)
	var ownerCreated struct {
		Token model.APIToken `json:"token"`
	}
	authTestDecode(t, payload, &ownerCreated)

	hash, err := bcrypt.GenerateFromPassword([]byte("second user password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash second user password: %v", err)
	}
	if _, err := srv.db.Exec(ctx, `
		INSERT INTO users (username, password_hash, role, session_version)
		VALUES ('other', ?, 'owner', 1)`, string(hash)); err != nil {
		t.Fatalf("insert second user: %v", err)
	}
	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/login"),
		map[string]string{"username": "other", "password": "second user password"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	otherCookie := authTestSessionCookie(t, response)

	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/settings/tokens"),
		map[string]string{"name": "other token"}, otherCookie, "")
	authTestWantStatus(t, response, payload, http.StatusCreated)
	var otherCreated struct {
		Token model.APIToken `json:"token"`
	}
	authTestDecode(t, payload, &otherCreated)

	tokenIDs := func(payload []byte) map[int64]bool {
		var listed struct {
			Tokens []model.APIToken `json:"tokens"`
		}
		authTestDecode(t, payload, &listed)
		ids := make(map[int64]bool, len(listed.Tokens))
		for _, token := range listed.Tokens {
			ids[token.ID] = true
		}
		return ids
	}

	// The second user sees only its own token plus unmigrated NULL tokens.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/settings/tokens"), nil, otherCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	otherIDs := tokenIDs(payload)
	if !otherIDs[legacyID] || !otherIDs[otherCreated.Token.ID] {
		t.Fatalf("second user's token list = %v, want legacy %d and own %d", otherIDs, legacyID, otherCreated.Token.ID)
	}
	if otherIDs[ownerCreated.Token.ID] {
		t.Fatalf("second user's token list = %v, want owner token %d hidden", otherIDs, ownerCreated.Token.ID)
	}

	// The second user cannot revoke the owner's token.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodDelete,
		srv.url(fmt.Sprintf("/api/settings/tokens/%d", ownerCreated.Token.ID)), nil, otherCookie, "")
	authTestWantStatus(t, response, payload, http.StatusNotFound)

	// The owner still sees the legacy NULL token and its own token, never the
	// second user's token.
	response, payload = authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/settings/tokens"), nil, ownerCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	ownerIDs := tokenIDs(payload)
	if !ownerIDs[legacyID] || !ownerIDs[ownerCreated.Token.ID] {
		t.Fatalf("owner token list = %v, want legacy %d and owner %d", ownerIDs, legacyID, ownerCreated.Token.ID)
	}
	if ownerIDs[otherCreated.Token.ID] {
		t.Fatalf("owner token list = %v, want other user's token %d hidden", ownerIDs, otherCreated.Token.ID)
	}
}

func TestPasskeySettingsWithoutAuth(t *testing.T) {
	srv := newAuthTestServer(t, true)

	response, payload := authTestRequest(t, &http.Client{}, http.MethodGet, srv.url("/api/settings/passkeys"),
		nil, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var listed struct {
		Passkeys []model.Passkey `json:"passkeys"`
	}
	authTestDecode(t, payload, &listed)
	if listed.Passkeys == nil || len(listed.Passkeys) != 0 {
		t.Fatalf("passkeys = %+v, want an empty list", listed.Passkeys)
	}

	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/passkey/register/begin"),
		map[string]any{}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusBadRequest)
}

func TestLogoutAllFallsBackWhenPasskeyCountFails(t *testing.T) {
	store := newFakeAuthStore()
	store.addUser(api.AuthUser{ID: 1, Username: "jesse", SessionVersion: 1, PasskeyCount: 1}, "hunter2")
	store.mu.Lock()
	store.passkeyCountErr = errors.New("count passkeys failed")
	store.mu.Unlock()

	auth, err := api.NewAuthManager("", "", "logout-all-fallback-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(store).WithPasskeysEnabled(func(r *http.Request) bool { return true })

	router := api.NewRouter(api.RouterDeps{
		Auth:  auth,
		SPAFS: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)}},
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, server.URL+"/api/auth/login",
		map[string]string{"username": "jesse", "password": "hunter2"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	sessionCookie := authTestSessionCookie(t, response)

	response, payload = authTestRequest(t, &http.Client{}, http.MethodPost, server.URL+"/api/auth/logout-all",
		nil, sessionCookie, "")
	authTestWantStatus(t, response, payload, http.StatusOK)
	var body api.AuthStatusResponse
	authTestDecode(t, payload, &body)
	if !body.AuthEnabled || body.Authenticated {
		t.Fatalf("logout-all body = %+v, want auth_enabled true and authenticated false", body)
	}
	if cleared := authTestSessionCookie(t, response); cleared.MaxAge >= 0 {
		t.Fatalf("logout-all cookie MaxAge = %d, want < 0", cleared.MaxAge)
	}
}

func TestDeviceTokenRateLimit(t *testing.T) {
	srv := newAuthTestServer(t, false)
	for i := 0; i < 60; i++ {
		response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/token"),
			map[string]string{"device_code": "nonexistent"}, nil, "")
		authTestWantStatus(t, response, payload, http.StatusBadRequest)
	}
	response, payload := authTestRequest(t, &http.Client{}, http.MethodPost, srv.url("/api/auth/device/token"),
		map[string]string{"device_code": "nonexistent"}, nil, "")
	authTestWantStatus(t, response, payload, http.StatusTooManyRequests)
	if response.Header.Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}
}
