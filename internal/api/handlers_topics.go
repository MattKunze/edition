package api

import (
	"net/http"

	"github.com/obra/edition/internal/service"
)

// listTopics returns all active topics (manual and auto-discovered).
func (h *handlers) listTopics(w http.ResponseWriter, r *http.Request) {
	if h.topics == nil {
		WriteError(w, http.StatusNotImplemented, "topics unavailable")
		return
	}
	topics, err := h.topics.ListTopics(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, topics)
}

// previewTopic evaluates a draft custom topic name and prompt against recent
// articles without persisting it.
func (h *handlers) previewTopic(w http.ResponseWriter, r *http.Request) {
	if h.topics == nil {
		WriteError(w, http.StatusNotImplemented, "topics unavailable")
		return
	}
	var body struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	preview, err := h.topics.PreviewTopic(r.Context(), body.Name, body.Prompt)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, preview)
}

// createTopic creates a user-defined prompt-driven topic and kicks off
// background classification of recent articles.
func (h *handlers) createTopic(w http.ResponseWriter, r *http.Request) {
	if h.topics == nil {
		WriteError(w, http.StatusNotImplemented, "topics unavailable")
		return
	}
	var body struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	topic, err := h.topics.CreateTopic(r.Context(), body.Name, body.Prompt)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, topic)
}

// updateTopic updates a user-defined topic's name and/or prompt.
func (h *handlers) updateTopic(w http.ResponseWriter, r *http.Request) {
	if h.topics == nil {
		WriteError(w, http.StatusNotImplemented, "topics unavailable")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Name   *string `json:"name"`
		Prompt *string `json:"prompt"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	topic, err := h.topics.UpdateTopic(r.Context(), id, service.TopicUpdate{
		Name:   body.Name,
		Prompt: body.Prompt,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, topic)
}

// deleteTopic deletes a user-defined topic and its assignments.
func (h *handlers) deleteTopic(w http.ResponseWriter, r *http.Request) {
	if h.topics == nil {
		WriteError(w, http.StatusNotImplemented, "topics unavailable")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.topics.DeleteTopic(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
