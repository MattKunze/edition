// Package api provides Edition's HTTP JSON API building blocks: route-scoped
// single-user authentication, JSON response helpers, and the embedded
// single-page app handler.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionCookieName is the cookie that carries a signed session token.
	SessionCookieName = "edition_session"

	// SessionMaxAge is how long a signed session remains valid.
	SessionMaxAge = 30 * 24 * time.Hour

	sessionSecretLength = 32
	maxLoginBodyBytes   = 1 << 20
)

// AuthManager enforces Edition's optional single-user authentication. When no
// password or password hash is configured, every request counts as
// authenticated.
type AuthManager struct {
	password      string
	passwordHash  string
	secret        []byte
	apiToken      string
	tokenVerifier TokenVerifier
}

// TokenVerifier checks a plaintext Bearer token against stored credentials.
type TokenVerifier interface {
	VerifyToken(ctx context.Context, plaintext string) (bool, error)
}

// NewAuthManager builds an AuthManager from the configured credentials.
//
// A non-empty passwordHash must be a valid bcrypt hash and takes precedence
// over the plaintext password when both are set. When sessionSecret is empty, a
// random 32-byte HMAC key is generated; otherwise the raw bytes of the supplied
// string are used.
func NewAuthManager(password, passwordHash, sessionSecret string) (*AuthManager, error) {
	if passwordHash != "" {
		if _, err := bcrypt.Cost([]byte(passwordHash)); err != nil {
			return nil, fmt.Errorf("invalid password hash: %w", err)
		}
	}

	secret := []byte(sessionSecret)
	if sessionSecret == "" {
		secret = make([]byte, sessionSecretLength)
		if _, err := rand.Read(secret); err != nil {
			return nil, fmt.Errorf("generate session secret: %w", err)
		}
	}

	return &AuthManager{
		password:     password,
		passwordHash: passwordHash,
		secret:       secret,
	}, nil
}

// Enabled reports whether a password or password hash is configured.
func (a *AuthManager) Enabled() bool {
	return a.password != "" || a.passwordHash != ""
}

// WithAPIToken configures a static Bearer token accepted on every request.
func (a *AuthManager) WithAPIToken(token string) *AuthManager {
	a.apiToken = token
	return a
}

// WithTokenVerifier configures a verifier for hashed Bearer tokens stored in
// the database.
func (a *AuthManager) WithTokenVerifier(verifier TokenVerifier) *AuthManager {
	a.tokenVerifier = verifier
	return a
}

// Authenticated reports whether the request carries a valid Bearer token or
// session cookie. It always returns true when authentication is disabled.
func (a *AuthManager) Authenticated(r *http.Request) bool {
	if !a.Enabled() {
		return true
	}

	if token, present := bearerToken(r.Header.Get("Authorization")); present {
		if a.apiToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(a.apiToken)) == 1 {
			return true
		}
		if a.tokenVerifier != nil {
			ok, err := a.tokenVerifier.VerifyToken(r.Context(), token)
			if err == nil && ok {
				return true
			}
		}
		// A Bearer header is an explicit credential; never fall back to the
		// session cookie when it fails.
		return false
	}

	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return false
	}
	return a.validSessionToken(cookie.Value, time.Now())
}

// bearerToken extracts the token from an Authorization header with a
// case-insensitive "Bearer " prefix. The second result reports whether the
// header used the Bearer scheme at all, even when the token is empty. A bare
// "Bearer" scheme with no trailing space is a malformed Bearer credential, not
// a reason to fall back to the session cookie.
func bearerToken(header string) (string, bool) {
	if strings.EqualFold(strings.TrimSpace(header), "Bearer") {
		return "", true
	}
	const prefix = "Bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(header[len(prefix):]), true
}

// RequireAuth wraps next, rejecting unauthenticated requests with a JSON 401.
// When authentication is disabled, every request passes through.
func (a *AuthManager) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.Authenticated(r) {
			next.ServeHTTP(w, r)
			return
		}
		WriteError(w, http.StatusUnauthorized, "unauthorized")
	})
}

// StatusHandler reports whether authentication is enabled and whether the
// request is authenticated.
func (a *AuthManager) StatusHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]bool{
			"auth_enabled":  a.Enabled(),
			"authenticated": a.Authenticated(r),
		})
	}
}

// LoginHandler checks the JSON password body and, on success, sets the session
// cookie. When authentication is disabled it succeeds without a cookie.
func (a *AuthManager) LoginHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !a.Enabled() {
			WriteJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		var request struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			WriteError(w, http.StatusBadRequest, "invalid request")
			return
		}

		if !a.checkPassword(request.Password) {
			WriteError(w, http.StatusUnauthorized, "invalid password")
			return
		}

		expiry := time.Now().Add(SessionMaxAge)
		http.SetCookie(w, &http.Cookie{
			Name:     SessionCookieName,
			Value:    a.sessionToken(expiry),
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(SessionMaxAge.Seconds()),
			Secure:   secureCookie(r),
		})
		WriteJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
	}
}

// LogoutHandler clears the session cookie.
func (a *AuthManager) LogoutHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.SetCookie(w, &http.Cookie{
			Name:     SessionCookieName,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secureCookie(r),
		})
		WriteJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
	}
}

// secureCookie reports whether the session cookie must carry the Secure flag.
// TLS requests are secure, and reverse proxies report HTTPS through
// X-Forwarded-Proto.
func secureCookie(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// checkPassword verifies candidate against the configured credentials. A
// bcrypt hash wins over a plaintext password when both are set.
func (a *AuthManager) checkPassword(candidate string) bool {
	if a.passwordHash != "" {
		return bcrypt.CompareHashAndPassword([]byte(a.passwordHash), []byte(candidate)) == nil
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(a.password)) == 1
}

// validSessionToken verifies the signature and expiry of token, which has the
// form "<unix expiry>.<hex HMAC-SHA256>".
func (a *AuthManager) validSessionToken(token string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}

	expiry, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}

	signature := a.sign(parts[0])
	if !hmac.Equal([]byte(signature), []byte(parts[1])) {
		return false
	}

	return expiry > now.Unix()
}

// sessionToken returns a signed token that expires at expiry.
func (a *AuthManager) sessionToken(expiry time.Time) string {
	expiryString := strconv.FormatInt(expiry.Unix(), 10)
	return expiryString + "." + a.sign(expiryString)
}

// sign returns the lowercase hex HMAC-SHA256 of message.
func (a *AuthManager) sign(message string) string {
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}
