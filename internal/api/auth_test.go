package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
	"golang.org/x/crypto/bcrypt"
)

const testPassword = "correct horse battery staple"

func TestAuthOptionalModeAllowsUnauthenticated(t *testing.T) {
	auth, err := api.NewAuthManager("", "", "")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	if auth.Enabled() {
		t.Fatal("Enabled() = true, want false when password and hash are empty")
	}

	t.Run("status reports auth disabled and authenticated", func(t *testing.T) {
		rr := httptest.NewRecorder()
		auth.StatusHandler()(rr, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
		assertStatus(t, rr, http.StatusOK)

		var body map[string]any
		decodeJSON(t, rr, &body)
		if enabled, ok := body["auth_enabled"].(bool); !ok || enabled {
			t.Fatalf("auth_enabled = %v, want false", body["auth_enabled"])
		}
		if authenticated, ok := body["authenticated"].(bool); !ok || !authenticated {
			t.Fatalf("authenticated = %v, want true", body["authenticated"])
		}
	})

	t.Run("RequireAuth passes through", func(t *testing.T) {
		called := false
		protected := auth.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusNoContent)
		}))

		rr := httptest.NewRecorder()
		protected.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/feeds", nil))

		if !called {
			t.Fatal("wrapped handler was not called")
		}
		assertStatus(t, rr, http.StatusNoContent)
	})

	t.Run("login succeeds without a cookie", func(t *testing.T) {
		rr := httptest.NewRecorder()
		auth.LoginHandler()(rr, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"anything"}`)))
		assertStatus(t, rr, http.StatusOK)

		var body map[string]any
		decodeJSON(t, rr, &body)
		if authenticated, ok := body["authenticated"].(bool); !ok || !authenticated {
			t.Fatalf("authenticated = %v, want true", body["authenticated"])
		}
		if cookies := rr.Result().Cookies(); len(cookies) != 0 {
			t.Fatalf("Set-Cookie = %v, want no cookie when auth is disabled", cookies)
		}
	})
}

func TestAuthPasswordModeEnforcesCookieAndBcrypt(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}

	cases := []struct {
		name         string
		password     string
		passwordHash string
	}{
		{name: "plaintext", password: testPassword},
		{name: "bcrypt", passwordHash: string(hash)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auth, err := api.NewAuthManager(tc.password, tc.passwordHash, "")
			if err != nil {
				t.Fatalf("NewAuthManager: %v", err)
			}
			if !auth.Enabled() {
				t.Fatal("Enabled() = false, want true")
			}

			status := func(t *testing.T, req *http.Request) map[string]any {
				t.Helper()
				rr := httptest.NewRecorder()
				auth.StatusHandler()(rr, req)
				assertStatus(t, rr, http.StatusOK)
				var body map[string]any
				decodeJSON(t, rr, &body)
				return body
			}

			body := status(t, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
			if enabled, ok := body["auth_enabled"].(bool); !ok || !enabled {
				t.Fatalf("auth_enabled = %v, want true", body["auth_enabled"])
			}
			if authenticated, ok := body["authenticated"].(bool); !ok || authenticated {
				t.Fatalf("authenticated = %v, want false before login", body["authenticated"])
			}

			t.Run("wrong password", func(t *testing.T) {
				rr := postLogin(t, auth, passwordBody(t, "not the password"))
				assertStatus(t, rr, http.StatusUnauthorized)
				var errBody map[string]string
				decodeJSON(t, rr, &errBody)
				if errBody["error"] != "invalid password" {
					t.Fatalf("error = %q, want %q", errBody["error"], "invalid password")
				}
			})

			t.Run("malformed JSON", func(t *testing.T) {
				rr := postLogin(t, auth, `{"password":`)
				assertStatus(t, rr, http.StatusBadRequest)
				var errBody map[string]string
				decodeJSON(t, rr, &errBody)
				if errBody["error"] != "invalid request" {
					t.Fatalf("error = %q, want %q", errBody["error"], "invalid request")
				}
			})

			var cookie *http.Cookie
			t.Run("correct password sets session cookie", func(t *testing.T) {
				rr := postLogin(t, auth, passwordBody(t, testPassword))
				assertStatus(t, rr, http.StatusOK)

				var okBody map[string]any
				decodeJSON(t, rr, &okBody)
				if authenticated, ok := okBody["authenticated"].(bool); !ok || !authenticated {
					t.Fatalf("authenticated = %v, want true", okBody["authenticated"])
				}

				cookie = sessionCookie(t, rr)
				if cookie.Value == "" {
					t.Fatal("session cookie value is empty")
				}
				if cookie.Path != "/" {
					t.Fatalf("cookie Path = %q, want %q", cookie.Path, "/")
				}
				if !cookie.HttpOnly {
					t.Fatal("cookie HttpOnly = false, want true")
				}
				if cookie.SameSite != http.SameSiteLaxMode {
					t.Fatalf("cookie SameSite = %v, want Lax", cookie.SameSite)
				}
				if cookie.MaxAge != int(api.SessionMaxAge.Seconds()) {
					t.Fatalf("cookie MaxAge = %d, want %d", cookie.MaxAge, int(api.SessionMaxAge.Seconds()))
				}

				raw := strings.Join(rr.Result().Header.Values("Set-Cookie"), "\n")
				for _, want := range []string{"HttpOnly", "SameSite=Lax", "Path=/"} {
					if !strings.Contains(raw, want) {
						t.Fatalf("Set-Cookie %q does not contain %q", raw, want)
					}
				}
			})

			t.Run("replayed cookie passes RequireAuth", func(t *testing.T) {
				if cookie == nil {
					t.Fatal("no session cookie from login subtest")
				}
				called := false
				protected := auth.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					called = true
					w.WriteHeader(http.StatusNoContent)
				}))

				req := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
				req.AddCookie(cookie)
				rr := httptest.NewRecorder()
				protected.ServeHTTP(rr, req)

				if !called {
					t.Fatal("wrapped handler was not called with a valid session cookie")
				}
				assertStatus(t, rr, http.StatusNoContent)
			})

			t.Run("status reflects authenticated session", func(t *testing.T) {
				if cookie == nil {
					t.Fatal("no session cookie from login subtest")
				}
				req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
				req.AddCookie(cookie)
				body := status(t, req)
				if authenticated, ok := body["authenticated"].(bool); !ok || !authenticated {
					t.Fatalf("authenticated = %v, want true with a valid session cookie", body["authenticated"])
				}
			})

			t.Run("tampered cookie is rejected", func(t *testing.T) {
				if cookie == nil {
					t.Fatal("no session cookie from login subtest")
				}
				tampered := *cookie
				last := tampered.Value[len(tampered.Value)-1]
				replacement := byte('0')
				if last == '0' {
					replacement = '1'
				}
				tampered.Value = tampered.Value[:len(tampered.Value)-1] + string(replacement)

				called := false
				protected := auth.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					called = true
					w.WriteHeader(http.StatusNoContent)
				}))

				req := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
				req.AddCookie(&tampered)
				rr := httptest.NewRecorder()
				protected.ServeHTTP(rr, req)

				if called {
					t.Fatal("wrapped handler was called with a tampered cookie")
				}
				assertStatus(t, rr, http.StatusUnauthorized)
				if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
					t.Fatalf("Content-Type = %q, want application/json", ct)
				}
				var errBody map[string]string
				decodeJSON(t, rr, &errBody)
				if errBody["error"] != "unauthorized" {
					t.Fatalf("error = %q, want %q", errBody["error"], "unauthorized")
				}
			})

			t.Run("logout clears the cookie", func(t *testing.T) {
				rr := httptest.NewRecorder()
				auth.LogoutHandler()(rr, httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil))
				assertStatus(t, rr, http.StatusOK)

				var body map[string]any
				decodeJSON(t, rr, &body)
				if authenticated, ok := body["authenticated"].(bool); !ok || authenticated {
					t.Fatalf("authenticated = %v, want false", body["authenticated"])
				}

				cleared := sessionCookie(t, rr)
				if cleared.MaxAge >= 0 {
					t.Fatalf("cleared cookie MaxAge = %d, want < 0", cleared.MaxAge)
				}
				if cleared.Path != "/" {
					t.Fatalf("cleared cookie Path = %q, want %q", cleared.Path, "/")
				}
				if !cleared.HttpOnly {
					t.Fatal("cleared cookie HttpOnly = false, want true")
				}
				if cleared.SameSite != http.SameSiteLaxMode {
					t.Fatalf("cleared cookie SameSite = %v, want Lax", cleared.SameSite)
				}
				if !cleared.Expires.Equal(time.Unix(0, 0)) {
					t.Fatalf("cleared cookie Expires = %v, want %v", cleared.Expires, time.Unix(0, 0))
				}
			})
		})
	}

	t.Run("hash takes precedence over plaintext password", func(t *testing.T) {
		otherHash, err := bcrypt.GenerateFromPassword([]byte("a different password"), bcrypt.MinCost)
		if err != nil {
			t.Fatalf("GenerateFromPassword: %v", err)
		}
		auth, err := api.NewAuthManager("plaintext value", string(otherHash), "")
		if err != nil {
			t.Fatalf("NewAuthManager: %v", err)
		}

		rr := postLogin(t, auth, passwordBody(t, "plaintext value"))
		assertStatus(t, rr, http.StatusUnauthorized)

		rr = postLogin(t, auth, passwordBody(t, "a different password"))
		assertStatus(t, rr, http.StatusOK)
	})

	t.Run("invalid bcrypt hash is rejected", func(t *testing.T) {
		for _, bad := range []string{"not-a-bcrypt-hash", "$2a$10$too-short"} {
			if _, err := api.NewAuthManager("", bad, ""); err == nil {
				t.Fatalf("NewAuthManager with hash %q: error = nil, want error", bad)
			}
		}
	})
}

func TestAuthBearerTokens(t *testing.T) {
	ctx := t.Context()
	d := db.NewTestDB(t)
	tokens := service.NewTokenService(d)

	dbToken, dbPlaintext, err := tokens.CreateToken(ctx, "iPhone Shortcut", nil)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}

	auth, err := api.NewAuthManager(testPassword, "", "")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithTokenVerifier(tokens)

	cookie := loginCookie(t, auth)

	t.Run("valid database token passes RequireAuth", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.Header.Set("Authorization", "Bearer "+dbPlaintext)
		called, status := requireAuthStatus(t, auth, req)
		if !called {
			t.Fatal("wrapped handler was not called with a valid database Bearer token")
		}
		if status != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", status, http.StatusNoContent)
		}
		listed, err := tokens.ListTokens(ctx, 0)
		if err != nil {
			t.Fatalf("ListTokens: %v", err)
		}
		found := false
		for _, token := range listed {
			if token.ID == dbToken.ID {
				found = true
				if token.LastUsedAt == nil {
					t.Error("last_used_at was not recorded after Bearer authentication")
				}
			}
		}
		if !found {
			t.Fatalf("token %d missing from ListTokens", dbToken.ID)
		}
	})

	t.Run("bearer scheme is case-insensitive", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.Header.Set("Authorization", "bearer "+dbPlaintext)
		called, status := requireAuthStatus(t, auth, req)
		if !called || status != http.StatusNoContent {
			t.Fatalf("called/status = %v/%d, want true/%d", called, status, http.StatusNoContent)
		}
	})

	t.Run("revoked database token is rejected", func(t *testing.T) {
		revoked, revokedPlaintext, err := tokens.CreateToken(ctx, "Revoked", nil)
		if err != nil {
			t.Fatalf("CreateToken: %v", err)
		}
		if err := tokens.DeleteToken(ctx, revoked.ID, 0); err != nil {
			t.Fatalf("DeleteToken: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.Header.Set("Authorization", "Bearer "+revokedPlaintext)
		called, status := requireAuthStatus(t, auth, req)
		if called {
			t.Error("wrapped handler was called with a revoked token")
		}
		if status != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", status, http.StatusUnauthorized)
		}
	})

	t.Run("invalid bearer token with a valid session cookie is rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.AddCookie(cookie)
		req.Header.Set("Authorization", "Bearer ed_not_a_real_token")
		called, status := requireAuthStatus(t, auth, req)
		if called {
			t.Error("wrapped handler was called with an invalid Bearer token and a valid cookie")
		}
		if status != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", status, http.StatusUnauthorized)
		}
	})

	t.Run("empty bearer token does not fall through to the cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.AddCookie(cookie)
		req.Header.Set("Authorization", "Bearer ")
		called, status := requireAuthStatus(t, auth, req)
		if called || status != http.StatusUnauthorized {
			t.Fatalf("called/status = %v/%d, want false/%d", called, status, http.StatusUnauthorized)
		}
	})

	t.Run("bare bearer scheme does not fall through to the cookie", func(t *testing.T) {
		for _, header := range []string{"Bearer", "bearer"} {
			req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
			req.AddCookie(cookie)
			req.Header.Set("Authorization", header)
			called, status := requireAuthStatus(t, auth, req)
			if called || status != http.StatusUnauthorized {
				t.Fatalf("%q called/status = %v/%d, want false/%d", header, called, status, http.StatusUnauthorized)
			}
		}
	})

	t.Run("session cookie alone still passes", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.AddCookie(cookie)
		called, status := requireAuthStatus(t, auth, req)
		if !called || status != http.StatusNoContent {
			t.Fatalf("called/status = %v/%d, want true/%d", called, status, http.StatusNoContent)
		}
	})

	t.Run("non-bearer authorization falls through to the cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.AddCookie(cookie)
		req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
		called, status := requireAuthStatus(t, auth, req)
		if !called || status != http.StatusNoContent {
			t.Fatalf("called/status = %v/%d, want true/%d", called, status, http.StatusNoContent)
		}
	})

	t.Run("non-bearer authorization without a cookie is rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
		called, status := requireAuthStatus(t, auth, req)
		if called || status != http.StatusUnauthorized {
			t.Fatalf("called/status = %v/%d, want false/%d", called, status, http.StatusUnauthorized)
		}
	})

	t.Run("static EDITION_API_TOKEN authenticates", func(t *testing.T) {
		staticAuth, err := api.NewAuthManager(testPassword, "", "")
		if err != nil {
			t.Fatalf("NewAuthManager: %v", err)
		}
		staticAuth = staticAuth.WithAPIToken("static-configured-token")

		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.Header.Set("Authorization", "Bearer static-configured-token")
		called, status := requireAuthStatus(t, staticAuth, req)
		if !called || status != http.StatusNoContent {
			t.Fatalf("called/status = %v/%d, want true/%d", called, status, http.StatusNoContent)
		}

		req = httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.AddCookie(loginCookie(t, staticAuth))
		req.Header.Set("Authorization", "Bearer wrong-static-token")
		called, status = requireAuthStatus(t, staticAuth, req)
		if called || status != http.StatusUnauthorized {
			t.Fatalf("wrong static token with cookie: called/status = %v/%d, want false/%d",
				called, status, http.StatusUnauthorized)
		}
	})

	t.Run("auth disabled allows any request", func(t *testing.T) {
		disabled, err := api.NewAuthManager("", "", "")
		if err != nil {
			t.Fatalf("NewAuthManager: %v", err)
		}
		disabled = disabled.WithTokenVerifier(tokens)
		req := httptest.NewRequest(http.MethodGet, "/api/saved", nil)
		req.Header.Set("Authorization", "Bearer ed_invalid")
		called, status := requireAuthStatus(t, disabled, req)
		if !called || status != http.StatusNoContent {
			t.Fatalf("called/status = %v/%d, want true/%d", called, status, http.StatusNoContent)
		}
	})
}

func TestSPAHandlerFallbackAndAPIPaths(t *testing.T) {
	const indexMarker = "edition-index"
	spaFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte(`<!doctype html><html><body><div id="root">` + indexMarker + `</div></body></html>`)},
		"assets/app.js": &fstest.MapFile{Data: []byte(`console.log("edition-app")`)},
	}
	handler := api.SPAHandler(spaFS)

	tests := []struct {
		name        string
		path        string
		wantStatus  int
		wantBody    []string
		absentBody  []string
		wantContent string
	}{
		{
			name:        "root serves index",
			path:        "/",
			wantStatus:  http.StatusOK,
			wantBody:    []string{indexMarker},
			wantContent: "text/html",
		},
		{
			name:        "client route falls back to index",
			path:        "/reader/topic/3",
			wantStatus:  http.StatusOK,
			wantBody:    []string{indexMarker},
			wantContent: "text/html",
		},
		{
			name:        "static asset is served",
			path:        "/assets/app.js",
			wantStatus:  http.StatusOK,
			wantBody:    []string{"edition-app"},
			absentBody:  []string{indexMarker},
			wantContent: "javascript",
		},
		{
			name:       "missing asset is not replaced by index",
			path:       "/assets/missing.js",
			wantStatus: http.StatusNotFound,
			absentBody: []string{indexMarker},
		},
		{
			name:        "api path is a JSON 404",
			path:        "/api/unknown",
			wantStatus:  http.StatusNotFound,
			wantContent: "application/json",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))

			assertStatus(t, rr, tc.wantStatus)
			body := rr.Body.String()
			for _, want := range tc.wantBody {
				if !strings.Contains(body, want) {
					t.Fatalf("body %q does not contain %q", body, want)
				}
			}
			for _, absent := range tc.absentBody {
				if strings.Contains(body, absent) {
					t.Fatalf("body %q contains %q, want it absent", body, absent)
				}
			}
			if tc.wantContent != "" {
				ct := strings.ToLower(rr.Header().Get("Content-Type"))
				if !strings.Contains(ct, tc.wantContent) {
					t.Fatalf("Content-Type = %q, want it to contain %q", ct, tc.wantContent)
				}
			}
			if tc.path == "/api/unknown" {
				var payload map[string]string
				decodeJSON(t, rr, &payload)
				if payload["error"] != "not found" {
					t.Fatalf("error = %q, want %q", payload["error"], "not found")
				}
			}
		})
	}
}

func postLogin(t *testing.T, auth *api.AuthManager, body string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	auth.LoginHandler()(rr, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body)))
	return rr
}

func passwordBody(t *testing.T, password string) string {
	t.Helper()
	payload, err := json.Marshal(map[string]string{"password": password})
	if err != nil {
		t.Fatalf("marshal password payload: %v", err)
	}
	return string(payload)
}

func sessionCookie(t *testing.T, rr *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range rr.Result().Cookies() {
		if cookie.Name == api.SessionCookieName {
			return cookie
		}
	}
	t.Fatalf("no %q cookie in Set-Cookie %v", api.SessionCookieName, rr.Header().Values("Set-Cookie"))
	return nil
}

func loginCookie(t *testing.T, auth *api.AuthManager) *http.Cookie {
	t.Helper()
	rr := postLogin(t, auth, passwordBody(t, testPassword))
	assertStatus(t, rr, http.StatusOK)
	return sessionCookie(t, rr)
}

func requireAuthStatus(t *testing.T, auth *api.AuthManager, req *http.Request) (bool, int) {
	t.Helper()
	called := false
	protected := auth.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	rr := httptest.NewRecorder()
	protected.ServeHTTP(rr, req)
	return called, rr.Code
}

func assertStatus(t *testing.T, rr *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rr.Code != want {
		t.Fatalf("status = %d, want %d; body = %q", rr.Code, want, rr.Body.String())
	}
}

func decodeJSON(t *testing.T, rr *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rr.Body.Bytes(), v); err != nil {
		t.Fatalf("decode JSON response %q: %v", rr.Body.String(), err)
	}
}

type fakeAuthStore struct {
	mu              sync.Mutex
	users           map[int64]*api.AuthUser
	byName          map[string]int64
	passwords       map[int64]string
	lastUsername    string
	countErr        error
	lookupErr       error
	authErr         error
	passkeyCountErr error
}

func newFakeAuthStore() *fakeAuthStore {
	return &fakeAuthStore{
		users:     make(map[int64]*api.AuthUser),
		byName:    make(map[string]int64),
		passwords: make(map[int64]string),
	}
}

func (s *fakeAuthStore) addUser(user api.AuthUser, password string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := user
	s.users[user.ID] = &copied
	s.byName[strings.ToLower(user.Username)] = user.ID
	s.passwords[user.ID] = password
}

func (s *fakeAuthStore) setSessionVersion(id int64, version int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if user, ok := s.users[id]; ok {
		user.SessionVersion = version
	}
}

func (s *fakeAuthStore) removeUser(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if user, ok := s.users[id]; ok {
		delete(s.byName, strings.ToLower(user.Username))
	}
	delete(s.users, id)
	delete(s.passwords, id)
}

func (s *fakeAuthStore) UserCount(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.countErr != nil {
		return 0, s.countErr
	}
	return len(s.users), nil
}

func (s *fakeAuthStore) PasskeyCount(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.passkeyCountErr != nil {
		return 0, s.passkeyCountErr
	}
	total := 0
	for _, user := range s.users {
		total += user.PasskeyCount
	}
	return total, nil
}

func (s *fakeAuthStore) GetUserByID(ctx context.Context, id int64) (*api.AuthUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lookupErr != nil {
		return nil, s.lookupErr
	}
	user, ok := s.users[id]
	if !ok {
		return nil, nil
	}
	copied := *user
	return &copied, nil
}

func (s *fakeAuthStore) AuthenticatePassword(ctx context.Context, username, password string) (*api.AuthUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastUsername = username
	if s.authErr != nil {
		return nil, s.authErr
	}
	id, ok := s.byName[strings.ToLower(username)]
	if !ok || s.passwords[id] != password {
		return nil, nil
	}
	copied := *s.users[id]
	return &copied, nil
}

func getAuthStatus(t *testing.T, auth *api.AuthManager, req *http.Request) api.AuthStatusResponse {
	t.Helper()
	rr := httptest.NewRecorder()
	auth.StatusHandler()(rr, req)
	assertStatus(t, rr, http.StatusOK)
	var status api.AuthStatusResponse
	decodeJSON(t, rr, &status)
	return status
}

func TestAuthFirstRunSetupRequired(t *testing.T) {
	store := newFakeAuthStore()
	auth, err := api.NewAuthManager("", "", "first-run-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(store)

	if !auth.Enabled() {
		t.Fatal("Enabled() = false, want true when an auth store is wired")
	}
	required, err := auth.SetupRequired(t.Context())
	if err != nil {
		t.Fatalf("SetupRequired: %v", err)
	}
	if !required {
		t.Fatal("SetupRequired = false, want true with no users and no env password")
	}

	status := getAuthStatus(t, auth, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if !status.AuthEnabled || !status.SetupRequired || status.Authenticated {
		t.Fatalf("status = %+v, want auth_enabled/setup_required/authenticated = true/true/false", status)
	}

	called, code := requireAuthStatus(t, auth, httptest.NewRequest(http.MethodGet, "/api/feeds", nil))
	if called || code != http.StatusUnauthorized {
		t.Fatalf("protected route called/status = %v/%d, want false/%d", called, code, http.StatusUnauthorized)
	}

	rr := postLogin(t, auth, passwordBody(t, "anything"))
	assertStatus(t, rr, http.StatusConflict)
	var errBody map[string]string
	decodeJSON(t, rr, &errBody)
	if errBody["error"] != "setup required" {
		t.Fatalf("login error = %q, want %q", errBody["error"], "setup required")
	}

	// Once the first user exists, onboarding is done and auth is DB-backed.
	store.addUser(api.AuthUser{ID: 1, Username: "jesse", SessionVersion: 1}, "hunter2")
	required, err = auth.SetupRequired(t.Context())
	if err != nil {
		t.Fatalf("SetupRequired after setup: %v", err)
	}
	if required {
		t.Fatal("SetupRequired = true after a user exists")
	}
}

func TestAuthDisabledMode(t *testing.T) {
	store := newFakeAuthStore()
	store.addUser(api.AuthUser{ID: 1, Username: "jesse", SessionVersion: 1}, "hunter2")

	auth, err := api.NewAuthManager("env-password", "", "secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(store).WithAuthDisabled(true)

	if auth.Enabled() {
		t.Fatal("Enabled() = true, want false when explicitly disabled")
	}
	required, err := auth.SetupRequired(t.Context())
	if err != nil {
		t.Fatalf("SetupRequired: %v", err)
	}
	if required {
		t.Fatal("SetupRequired = true, want false when explicitly disabled")
	}

	status := getAuthStatus(t, auth, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if status.AuthEnabled || status.SetupRequired || !status.Authenticated {
		t.Fatalf("status = %+v, want auth_enabled/setup_required/authenticated = false/false/true", status)
	}

	called, code := requireAuthStatus(t, auth, httptest.NewRequest(http.MethodGet, "/api/feeds", nil))
	if !called || code != http.StatusNoContent {
		t.Fatalf("RequireAuth called/status = %v/%d, want true/%d", called, code, http.StatusNoContent)
	}

	sessionCalled := false
	session := auth.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessionCalled = true
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/settings/tokens", nil)
	req.Header.Set("Authorization", "Bearer anything")
	rr := httptest.NewRecorder()
	session.ServeHTTP(rr, req)
	if !sessionCalled || rr.Code != http.StatusNoContent {
		t.Fatalf("RequireSession called/status = %v/%d, want true/%d", sessionCalled, rr.Code, http.StatusNoContent)
	}

	rr = postLogin(t, auth, passwordBody(t, "anything"))
	assertStatus(t, rr, http.StatusOK)
	var body api.AuthStatusResponse
	decodeJSON(t, rr, &body)
	if body.AuthEnabled || !body.Authenticated {
		t.Fatalf("login body = %+v, want auth_enabled/authenticated = false/true", body)
	}
	if cookies := rr.Result().Cookies(); len(cookies) != 0 {
		t.Fatalf("Set-Cookie = %v, want no cookie when auth is disabled", cookies)
	}
}

func TestAuthDBUserPasswordLoginAndSession(t *testing.T) {
	store := newFakeAuthStore()
	store.addUser(api.AuthUser{ID: 7, Username: "jesse", SessionVersion: 3, PasskeyCount: 2}, "hunter2")

	auth, err := api.NewAuthManager("", "", "db-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(store).WithPasskeysEnabled(func(r *http.Request) bool { return true })

	required, err := auth.SetupRequired(t.Context())
	if err != nil {
		t.Fatalf("SetupRequired: %v", err)
	}
	if required {
		t.Fatal("SetupRequired = true with a DB user present")
	}
	status := getAuthStatus(t, auth, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if !status.AuthEnabled || status.SetupRequired || status.Authenticated {
		t.Fatalf("status before login = %+v, want true/false/false", status)
	}
	if !status.PasskeysEnabled {
		t.Fatal("passkeys_enabled = false, want true for DB-user auth")
	}
	if status.PasskeyCount != 2 {
		t.Fatalf("status before login passkey_count = %d, want 2", status.PasskeyCount)
	}

	rr := postLogin(t, auth, `{"username":"Jesse","password":"hunter2"}`)
	assertStatus(t, rr, http.StatusOK)
	var body api.AuthStatusResponse
	decodeJSON(t, rr, &body)
	if !body.AuthEnabled || body.SetupRequired || !body.Authenticated || body.AuthMethod != "password" {
		t.Fatalf("login body = %+v, want enabled/not-setup/authenticated/password", body)
	}
	if body.Username != "jesse" || body.PasskeyCount != 2 || !body.PasskeysEnabled {
		t.Fatalf("login body username/passkeys = %q/%d/%v, want jesse/2/true", body.Username, body.PasskeyCount, body.PasskeysEnabled)
	}
	if store.lastUsername != "Jesse" {
		t.Fatalf("AuthenticatePassword username = %q, want %q", store.lastUsername, "Jesse")
	}

	cookie := sessionCookie(t, rr)
	req := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	req.AddCookie(cookie)
	claims, ok := auth.SessionFromRequest(req)
	if !ok {
		t.Fatal("SessionFromRequest rejected a fresh login cookie")
	}
	if claims.UserID != 7 || claims.Username != "jesse" || claims.AuthMethod != "password" || claims.SessionVersion != 3 {
		t.Fatalf("claims = %+v, want uid 7, jesse, password, version 3", claims)
	}

	var contextClaims *api.SessionClaims
	protected := auth.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contextClaims, _ = api.SessionFromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	req = httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	protected.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("RequireAuth status = %d, want %d", rr.Code, http.StatusNoContent)
	}
	if contextClaims == nil || contextClaims.UserID != 7 {
		t.Fatalf("RequireAuth did not attach session claims to the context: %+v", contextClaims)
	}

	status = getAuthStatus(t, auth, req)
	if !status.Authenticated || status.AuthMethod != "password" || status.Username != "jesse" || status.PasskeyCount != 2 {
		t.Fatalf("status with session = %+v, want authenticated password jesse with 2 passkeys", status)
	}

	t.Run("logout reports passkey availability", func(t *testing.T) {
		rr := httptest.NewRecorder()
		auth.LogoutHandler()(rr, httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil))
		assertStatus(t, rr, http.StatusOK)

		var body api.AuthStatusResponse
		decodeJSON(t, rr, &body)
		if body.Authenticated || !body.PasskeysEnabled || body.PasskeyCount != 2 {
			t.Fatalf("logout body = %+v, want logged out with passkeys_enabled true and passkey_count 2", body)
		}
	})

	t.Run("passkey count error degrades gracefully on status", func(t *testing.T) {
		store.mu.Lock()
		store.passkeyCountErr = errors.New("count passkeys failed")
		store.mu.Unlock()
		t.Cleanup(func() {
			store.mu.Lock()
			store.passkeyCountErr = nil
			store.mu.Unlock()
		})

		status := getAuthStatus(t, auth, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
		if !status.AuthEnabled || status.SetupRequired || status.Authenticated || !status.PasskeysEnabled || status.PasskeyCount != 0 {
			t.Fatalf("degraded status = %+v, want enabled/not-setup/unauth/passkeys_enabled=true/passkey_count=0", status)
		}
	})

	t.Run("logout still succeeds and preserves passkeys_enabled when passkey count fails", func(t *testing.T) {
		store.mu.Lock()
		store.passkeyCountErr = errors.New("count passkeys failed")
		store.mu.Unlock()
		t.Cleanup(func() {
			store.mu.Lock()
			store.passkeyCountErr = nil
			store.mu.Unlock()
		})

		rr := httptest.NewRecorder()
		auth.LogoutHandler()(rr, httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil))
		assertStatus(t, rr, http.StatusOK)

		var body api.AuthStatusResponse
		decodeJSON(t, rr, &body)
		if !body.AuthEnabled || body.Authenticated || !body.PasskeysEnabled || body.PasskeyCount != 0 {
			t.Fatalf("logout body = %+v, want auth_enabled true, authenticated false, passkeys_enabled true, passkey_count 0", body)
		}
		if cleared := sessionCookie(t, rr); cleared.MaxAge >= 0 {
			t.Fatalf("cleared cookie MaxAge = %d, want < 0", cleared.MaxAge)
		}
	})

	t.Run("invalid database credentials", func(t *testing.T) {
		rr := postLogin(t, auth, `{"username":"Jesse","password":"wrong"}`)
		assertStatus(t, rr, http.StatusUnauthorized)
		var errBody map[string]string
		decodeJSON(t, rr, &errBody)
		if errBody["error"] != "invalid credentials" {
			t.Fatalf("error = %q, want %q", errBody["error"], "invalid credentials")
		}
	})

	t.Run("session version bump invalidates old cookie", func(t *testing.T) {
		store.setSessionVersion(7, 4)
		if _, ok := auth.SessionFromRequest(req); ok {
			t.Fatal("SessionFromRequest accepted a cookie with a stale session version")
		}
		called, code := requireAuthStatus(t, auth, req)
		if called || code != http.StatusUnauthorized {
			t.Fatalf("RequireAuth called/status = %v/%d, want false/%d", called, code, http.StatusUnauthorized)
		}
	})

	t.Run("deleted user invalidates cookie", func(t *testing.T) {
		rr := postLogin(t, auth, `{"username":"jesse","password":"hunter2"}`)
		assertStatus(t, rr, http.StatusOK)
		fresh := sessionCookie(t, rr)
		store.removeUser(7)

		deletedReq := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
		deletedReq.AddCookie(fresh)
		if _, ok := auth.SessionFromRequest(deletedReq); ok {
			t.Fatal("SessionFromRequest accepted a cookie for a deleted user")
		}
	})
}

func TestAuthEnvOnlyMode(t *testing.T) {
	store := newFakeAuthStore()
	auth, err := api.NewAuthManager(testPassword, "", "env-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(store).WithPasskeysEnabled(func(r *http.Request) bool { return true })

	required, err := auth.SetupRequired(t.Context())
	if err != nil {
		t.Fatalf("SetupRequired: %v", err)
	}
	if required {
		t.Fatal("SetupRequired = true, want false with an env password")
	}
	status := getAuthStatus(t, auth, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if !status.AuthEnabled || status.SetupRequired || status.Authenticated {
		t.Fatalf("status before login = %+v, want true/false/false", status)
	}
	if status.PasskeysEnabled {
		t.Fatal("passkeys_enabled = true, want false in env-only mode")
	}

	rr := postLogin(t, auth, passwordBody(t, testPassword))
	assertStatus(t, rr, http.StatusOK)
	var body api.AuthStatusResponse
	decodeJSON(t, rr, &body)
	if !body.Authenticated || body.AuthMethod != "password" || body.Username != "" {
		t.Fatalf("login body = %+v, want authenticated password with empty username", body)
	}
	if body.PasskeysEnabled {
		t.Fatal("login passkeys_enabled = true, want false in env-only mode")
	}

	cookie := sessionCookie(t, rr)
	req := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	req.AddCookie(cookie)
	claims, ok := auth.SessionFromRequest(req)
	if !ok || claims.UserID != 0 || claims.AuthMethod != "password" {
		t.Fatalf("env-only claims = %+v (ok=%v), want uid 0 and password", claims, ok)
	}
	called, code := requireAuthStatus(t, auth, req)
	if !called || code != http.StatusNoContent {
		t.Fatalf("RequireAuth called/status = %v/%d, want true/%d", called, code, http.StatusNoContent)
	}

	rr = postLogin(t, auth, passwordBody(t, "wrong"))
	assertStatus(t, rr, http.StatusUnauthorized)
	var errBody map[string]string
	decodeJSON(t, rr, &errBody)
	if errBody["error"] != "invalid password" {
		t.Fatalf("error = %q, want %q", errBody["error"], "invalid password")
	}
}

func TestAuthSessionCookieClaims(t *testing.T) {
	auth, err := api.NewAuthManager("", "", "cookie-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rr := httptest.NewRecorder()
	auth.IssueSessionCookie(rr, req, api.SessionClaims{Username: "legacy", AuthMethod: "passkey"})
	cookie := sessionCookie(t, rr)

	if !cookie.Secure {
		t.Fatal("cookie Secure = false, want true behind X-Forwarded-Proto: https")
	}
	if cookie.MaxAge != int(api.SessionMaxAge.Seconds()) {
		t.Fatalf("cookie MaxAge = %d, want %d", cookie.MaxAge, int(api.SessionMaxAge.Seconds()))
	}

	encoded, signature, ok := strings.Cut(cookie.Value, ".")
	if !ok || encoded == "" || signature == "" {
		t.Fatalf("cookie value %q is not payload.signature", cookie.Value)
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode base64 payload: %v", err)
	}
	var decoded api.SessionClaims
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("decode claims JSON: %v", err)
	}
	if decoded.AuthMethod != "passkey" || decoded.Username != "legacy" {
		t.Fatalf("decoded claims = %+v, want passkey/legacy", decoded)
	}
	if decoded.ExpiresAt < time.Now().Add(api.SessionMaxAge-time.Minute).Unix() {
		t.Fatalf("ExpiresAt = %d, want roughly now+%v", decoded.ExpiresAt, api.SessionMaxAge)
	}

	replay := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	replay.AddCookie(cookie)
	claims, ok := auth.SessionFromRequest(replay)
	if !ok || claims.AuthMethod != "passkey" || claims.Username != "legacy" {
		t.Fatalf("SessionFromRequest = %+v (ok=%v), want passkey/legacy", claims, ok)
	}

	tamperedSignature := *cookie
	last := tamperedSignature.Value[len(tamperedSignature.Value)-1]
	replacement := byte('0')
	if last == '0' {
		replacement = '1'
	}
	tamperedSignature.Value = tamperedSignature.Value[:len(tamperedSignature.Value)-1] + string(replacement)
	tamperedReq := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	tamperedReq.AddCookie(&tamperedSignature)
	if _, ok := auth.SessionFromRequest(tamperedReq); ok {
		t.Fatal("SessionFromRequest accepted a tampered signature")
	}

	tamperedPayload := *cookie
	payloadLast := tamperedPayload.Value[len(encoded)-1]
	payloadReplacement := byte('A')
	if payloadLast == 'A' {
		payloadReplacement = 'B'
	}
	tamperedPayload.Value = tamperedPayload.Value[:len(encoded)-1] + string(payloadReplacement) + tamperedPayload.Value[len(encoded):]
	tamperedReq = httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	tamperedReq.AddCookie(&tamperedPayload)
	if _, ok := auth.SessionFromRequest(tamperedReq); ok {
		t.Fatal("SessionFromRequest accepted a tampered payload")
	}

	expiredRR := httptest.NewRecorder()
	auth.IssueSessionCookie(expiredRR, httptest.NewRequest(http.MethodGet, "/", nil),
		api.SessionClaims{AuthMethod: "password", ExpiresAt: time.Now().Add(-time.Second).Unix()})
	expiredReq := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	expiredReq.AddCookie(sessionCookie(t, expiredRR))
	if _, ok := auth.SessionFromRequest(expiredReq); ok {
		t.Fatal("SessionFromRequest accepted an expired cookie")
	}

	other, err := api.NewAuthManager("", "", "different-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	if _, ok := other.SessionFromRequest(replay); ok {
		t.Fatal("SessionFromRequest accepted a cookie signed with a different secret")
	}

	malformed := httptest.NewRequest(http.MethodGet, "/api/feeds", nil)
	malformed.AddCookie(&http.Cookie{Name: api.SessionCookieName, Value: "no-dot"})
	if _, ok := auth.SessionFromRequest(malformed); ok {
		t.Fatal("SessionFromRequest accepted a malformed cookie")
	}
}

func TestAuthSecureCookiePolicy(t *testing.T) {
	auth, err := api.NewAuthManager(testPassword, "", "secure-policy-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}

	// Plain HTTP keeps the cookie insecure by default.
	plain := postLogin(t, auth, passwordBody(t, testPassword))
	assertStatus(t, plain, http.StatusOK)
	if cookie := sessionCookie(t, plain); cookie.Secure {
		t.Fatal("cookie Secure = true on plain HTTP without a configured public URL")
	}

	// A configured HTTPS public URL forces Secure even when the request
	// itself arrived over plain HTTP (for example behind a TLS terminator).
	forced := auth.WithSecureCookies(true)
	secure := postLogin(t, forced, passwordBody(t, testPassword))
	assertStatus(t, secure, http.StatusOK)
	if cookie := sessionCookie(t, secure); !cookie.Secure {
		t.Fatal("cookie Secure = false, want true when secure cookies are forced")
	}
}

func TestAuthRequireSession(t *testing.T) {
	auth, err := api.NewAuthManager(testPassword, "", "session-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAPIToken("static-api-token")
	cookie := loginCookie(t, auth)

	t.Run("session cookie passes and populates context", func(t *testing.T) {
		var claims *api.SessionClaims
		protected := auth.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, _ = api.SessionFromContext(r.Context())
			w.WriteHeader(http.StatusNoContent)
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/settings/tokens", nil)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		protected.ServeHTTP(rr, req)
		if rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusNoContent)
		}
		if claims == nil || claims.AuthMethod != "password" {
			t.Fatalf("context claims = %+v, want password session", claims)
		}
	})

	for _, tc := range []struct {
		name   string
		header string
	}{
		{name: "valid bearer token", header: "Bearer static-api-token"},
		{name: "invalid bearer token", header: "Bearer nope"},
		{name: "bare bearer scheme", header: "Bearer"},
	} {
		t.Run(tc.name+" is forbidden", func(t *testing.T) {
			called := false
			protected := auth.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
			}))
			req := httptest.NewRequest(http.MethodPost, "/api/settings/tokens", nil)
			req.AddCookie(cookie)
			req.Header.Set("Authorization", tc.header)
			rr := httptest.NewRecorder()
			protected.ServeHTTP(rr, req)
			if called {
				t.Fatal("wrapped handler called for a Bearer request")
			}
			assertStatus(t, rr, http.StatusForbidden)
			var body map[string]string
			decodeJSON(t, rr, &body)
			if body["error"] != "browser session required" {
				t.Fatalf("error = %q, want %q", body["error"], "browser session required")
			}
		})
	}

	t.Run("unauthenticated is rejected", func(t *testing.T) {
		called := false
		protected := auth.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		}))
		rr := httptest.NewRecorder()
		protected.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/settings/tokens", nil))
		if called {
			t.Fatal("wrapped handler called without credentials")
		}
		assertStatus(t, rr, http.StatusUnauthorized)
	})

	t.Run("disabled auth passes through", func(t *testing.T) {
		disabled, err := api.NewAuthManager("", "", "")
		if err != nil {
			t.Fatalf("NewAuthManager: %v", err)
		}
		called := false
		protected := disabled.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusNoContent)
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/settings/tokens", nil)
		req.Header.Set("Authorization", "Bearer ed_not_real")
		rr := httptest.NewRecorder()
		protected.ServeHTTP(rr, req)
		if !called || rr.Code != http.StatusNoContent {
			t.Fatalf("called/status = %v/%d, want true/%d", called, rr.Code, http.StatusNoContent)
		}
	})
}

func TestAuthLoginRateLimiting(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limiter := api.NewRateLimiter(2, 5*time.Minute, api.WithClock(func() time.Time { return now }))

	auth, err := api.NewAuthManager(testPassword, "", "rate-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithLoginRateLimiter(limiter)

	loginFrom := func(remoteAddr, xff, password string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(passwordBody(t, password)))
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rr := httptest.NewRecorder()
		auth.LoginHandler()(rr, req)
		return rr
	}

	for i := 0; i < 2; i++ {
		assertStatus(t, loginFrom("203.0.113.5:1111", "", "wrong"), http.StatusUnauthorized)
	}
	// A spoofed X-Forwarded-For from a public peer must not escape the bucket.
	rr := loginFrom("203.0.113.5:1111", "198.51.100.7", testPassword)
	assertStatus(t, rr, http.StatusTooManyRequests)
	if got := rr.Header().Get("Retry-After"); got != "300" {
		t.Fatalf("Retry-After = %q, want %q", got, "300")
	}
	var errBody map[string]string
	decodeJSON(t, rr, &errBody)
	if errBody["error"] != "too many requests" {
		t.Fatalf("error = %q, want %q", errBody["error"], "too many requests")
	}

	// Other clients keep their own buckets.
	assertStatus(t, loginFrom("203.0.113.6:2222", "", "wrong"), http.StatusUnauthorized)

	now = now.Add(5*time.Minute + time.Second)
	assertStatus(t, loginFrom("203.0.113.5:1111", "", testPassword), http.StatusOK)

	t.Run("derives client IP through private proxy peers", func(t *testing.T) {
		now = now.Add(10 * time.Minute)
		other, err := api.NewAuthManager(testPassword, "", "rate-secret-2")
		if err != nil {
			t.Fatalf("NewAuthManager: %v", err)
		}
		proxied := api.NewRateLimiter(1, 5*time.Minute, api.WithClock(func() time.Time { return now }))
		other = other.WithLoginRateLimiter(proxied)
		post := func(remoteAddr, xff string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(passwordBody(t, "wrong")))
			req.RemoteAddr = remoteAddr
			req.Header.Set("X-Forwarded-For", xff)
			rr := httptest.NewRecorder()
			other.LoginHandler()(rr, req)
			return rr
		}
		assertStatus(t, post("172.17.0.1:3333", "203.0.113.20"), http.StatusUnauthorized)
		assertStatus(t, post("172.17.0.1:3333", "203.0.113.20"), http.StatusTooManyRequests)
		assertStatus(t, post("172.17.0.1:3333", "203.0.113.21"), http.StatusUnauthorized)
	})
}

func TestAuthStatusStoreError(t *testing.T) {
	store := newFakeAuthStore()
	store.countErr = errors.New("database unavailable")
	auth, err := api.NewAuthManager("", "", "error-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(store)

	if _, err := auth.SetupRequired(t.Context()); err == nil {
		t.Fatal("SetupRequired error = nil, want store error")
	}

	rr := httptest.NewRecorder()
	auth.StatusHandler()(rr, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	assertStatus(t, rr, http.StatusInternalServerError)

	assertStatus(t, postLogin(t, auth, passwordBody(t, "anything")), http.StatusInternalServerError)
}
