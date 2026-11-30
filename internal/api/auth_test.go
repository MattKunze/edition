package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

	dbToken, dbPlaintext, err := tokens.CreateToken(ctx, "iPhone Shortcut")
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
		listed, err := tokens.ListTokens(ctx)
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
		revoked, revokedPlaintext, err := tokens.CreateToken(ctx, "Revoked")
		if err != nil {
			t.Fatalf("CreateToken: %v", err)
		}
		if err := tokens.DeleteToken(ctx, revoked.ID); err != nil {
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
