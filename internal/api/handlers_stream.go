package api

import (
	"net/http"
	"strconv"

	"github.com/obra/edition/internal/model"
)

// sidebar returns unread triage counts, the saved count, and the ordered
// sidebar rows.
func (h *handlers) sidebar(w http.ResponseWriter, r *http.Request) {
	data, err := h.stream.GetSidebar(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, data)
}

// streamPage returns one cursor-paginated reading stream. Scope is required;
// the remaining query parameters keep the service's defaults when absent.
func (h *handlers) streamPage(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	scope := values.Get("scope")
	if scope == "" {
		WriteError(w, http.StatusBadRequest, "scope is required")
		return
	}

	query := model.StreamQuery{
		Scope:  scope,
		Sort:   values.Get("sort"),
		Filter: values.Get("filter"),
		Query:  values.Get("q"),
		Cursor: values.Get("cursor"),
	}
	if raw := values.Get("id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			WriteError(w, http.StatusBadRequest, "invalid id")
			return
		}
		query.ScopeID = id
	}
	if raw := values.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil {
			WriteError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		query.Limit = limit
	}

	page, err := h.stream.GetStream(r.Context(), query)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, page)
}

// article returns one article with its feed title, topics, and scoring state.
func (h *handlers) article(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	article, err := h.stream.GetArticle(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, article)
}
