package api

import (
	"net/http"

	"github.com/obra/edition/internal/model"
)

// tokenScopeUserID returns the local account behind the browser session, or
// zero when authentication is disabled or the session has no database user.
func (h *handlers) tokenScopeUserID(r *http.Request) int64 {
	if claims, ok := SessionFromContext(r.Context()); ok && claims.UserID > 0 {
		return claims.UserID
	}
	return 0
}

// listTokens returns API token metadata, never hashes or plaintext.
func (h *handlers) listTokens(w http.ResponseWriter, r *http.Request) {
	if h.tokens == nil {
		WriteError(w, http.StatusServiceUnavailable, "tokens unavailable")
		return
	}
	tokens, err := h.tokens.ListTokens(r.Context(), h.tokenScopeUserID(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, struct {
		Tokens []model.APIToken `json:"tokens"`
	}{Tokens: tokens})
}

// createToken mints an API token and returns its one-time plaintext value.
func (h *handlers) createToken(w http.ResponseWriter, r *http.Request) {
	if h.tokens == nil {
		WriteError(w, http.StatusServiceUnavailable, "tokens unavailable")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	var userID *int64
	if id := h.tokenScopeUserID(r); id > 0 {
		userID = &id
	}
	token, plaintext, err := h.tokens.CreateToken(r.Context(), body.Name, userID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusCreated, struct {
		Token     model.APIToken `json:"token"`
		Plaintext string         `json:"plaintext"`
	}{Token: token, Plaintext: plaintext})
}

// deleteToken revokes an API token.
func (h *handlers) deleteToken(w http.ResponseWriter, r *http.Request) {
	if h.tokens == nil {
		WriteError(w, http.StatusServiceUnavailable, "tokens unavailable")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.tokens.DeleteToken(r.Context(), id, h.tokenScopeUserID(r)); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
