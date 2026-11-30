package api

import (
	"net/http"

	"github.com/obra/edition/internal/model"
)

// listTokens returns API token metadata, never hashes or plaintext.
func (h *handlers) listTokens(w http.ResponseWriter, r *http.Request) {
	if h.tokens == nil {
		WriteError(w, http.StatusServiceUnavailable, "tokens unavailable")
		return
	}
	tokens, err := h.tokens.ListTokens(r.Context())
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
	token, plaintext, err := h.tokens.CreateToken(r.Context(), body.Name)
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
	if err := h.tokens.DeleteToken(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
