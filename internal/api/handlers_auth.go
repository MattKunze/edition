package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/obra/edition/internal/service"
)

// invalidSetupMessage is the single validation message for first-run setup.
const invalidSetupMessage = "username must be 1-40 chars [a-zA-Z0-9._-] and password must be between 8 and 72 bytes"

// RequestOrigin returns the browser origin of r for WebAuthn ceremonies and
// device verification links. A browser Origin header wins because browsers
// always send it on ceremony POSTs; otherwise the scheme and Host are used.
func RequestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if origin, ok := parseOriginHeader(r.Header.Get("Origin")); ok {
		return origin
	}
	return scheme + "://" + r.Host
}

// requestOrigin is the package-internal spelling of RequestOrigin.
func requestOrigin(r *http.Request) string { return RequestOrigin(r) }

// parseOriginHeader accepts only a bare http(s)://host[:port] origin and
// normalizes its scheme to lowercase.
func parseOriginHeader(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	return scheme + "://" + parsed.Host, true
}

// passkeysEnabled reports whether passkeys can run on the request's origin.
func (h *handlers) passkeysEnabled(r *http.Request) bool {
	return h.passkeys != nil && h.passkeys.PasskeysEnabledForOrigin(requestOrigin(r))
}

// setup creates the first owner account and signs the browser in.
func (h *handlers) setup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.authService == nil || !h.auth.Enabled() {
		WriteError(w, http.StatusConflict, "setup already completed")
		return
	}
	required, err := h.auth.SetupRequired(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if !required {
		WriteError(w, http.StatusConflict, "setup already completed")
		return
	}
	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &request) {
		return
	}
	user, err := h.authService.SetupOwner(r.Context(), request.Username, request.Password)
	switch {
	case errors.Is(err, service.ErrConflict):
		WriteError(w, http.StatusConflict, "setup already completed")
		return
	case errors.Is(err, service.ErrInvalidInput):
		WriteError(w, http.StatusBadRequest, invalidSetupMessage)
		return
	case err != nil:
		writeServiceError(w, err)
		return
	}
	h.auth.IssueSessionCookie(w, r, SessionClaims{
		UserID: user.ID, Username: user.Username, AuthMethod: "password", SessionVersion: user.SessionVersion,
	})
	WriteJSON(w, http.StatusCreated, AuthStatusResponse{
		AuthEnabled: true, SetupRequired: false, Authenticated: true, AuthMethod: "password",
		Username: user.Username, PasskeyCount: 0, PasskeysEnabled: h.passkeysEnabled(r),
	})
}

// changePassword verifies the current password and re-issues the session.
func (h *handlers) changePassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.auth.OIDCOnly() {
		WriteError(w, http.StatusForbidden, "password change is disabled")
		return
	}
	claims, ok := SessionFromContext(r.Context())
	if !ok || claims.UserID <= 0 || h.authService == nil {
		WriteError(w, http.StatusBadRequest, "password change requires a database account")
		return
	}
	var request struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSONBody(w, r, &request) {
		return
	}
	user, err := h.authService.ChangePassword(r.Context(), claims.UserID, request.CurrentPassword, request.NewPassword)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	method := claims.AuthMethod
	if method == "" {
		method = "password"
	}
	h.auth.IssueSessionCookie(w, r, SessionClaims{
		UserID: user.ID, Username: user.Username, AuthMethod: method, SessionVersion: user.SessionVersion,
	})
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// logoutAll invalidates every session of the current user.
func (h *handlers) logoutAll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if claims, ok := SessionFromContext(r.Context()); ok && claims.UserID > 0 && h.authService != nil {
		if err := h.authService.BumpSessionVersion(r.Context(), claims.UserID); err != nil {
			writeServiceError(w, err)
			return
		}
	}
	h.auth.ClearSessionCookie(w, r)
	status, err := h.auth.LoggedOutStatus(r)
	if err != nil {
		status = AuthStatusResponse{AuthEnabled: h.auth.Enabled(), Authenticated: false}
	}
	WriteJSON(w, http.StatusOK, status)
}
