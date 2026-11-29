package api

import (
	"net/http"

	"github.com/obra/edition/internal/model"
)

// listPrompts returns every editable LLM prompt with its effective text.
func (h *handlers) listPrompts(w http.ResponseWriter, r *http.Request) {
	if h.prompts == nil {
		WriteError(w, http.StatusServiceUnavailable, "prompts unavailable")
		return
	}
	prompts, err := h.prompts.ListPrompts(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, struct {
		Prompts []model.PromptSetting `json:"prompts"`
	}{Prompts: prompts})
}

// updatePrompt stores a user override for one LLM prompt.
func (h *handlers) updatePrompt(w http.ResponseWriter, r *http.Request) {
	if h.prompts == nil {
		WriteError(w, http.StatusServiceUnavailable, "prompts unavailable")
		return
	}
	var body struct {
		Prompt string `json:"prompt"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	setting, err := h.prompts.UpdatePrompt(r.Context(), r.PathValue("key"), body.Prompt)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, setting)
}

// resetPrompt deletes a stored override and returns the built-in default.
func (h *handlers) resetPrompt(w http.ResponseWriter, r *http.Request) {
	if h.prompts == nil {
		WriteError(w, http.StatusServiceUnavailable, "prompts unavailable")
		return
	}
	setting, err := h.prompts.ResetPrompt(r.Context(), r.PathValue("key"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, setting)
}
