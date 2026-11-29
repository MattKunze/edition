package api

import (
	"net/http"
	"time"
)

// articleRead marks one article read or unread.
func (h *handlers) articleRead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		IsRead *bool `json:"is_read"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.IsRead == nil {
		WriteError(w, http.StatusBadRequest, "is_read is required")
		return
	}
	if err := h.mutations.SetArticleRead(r.Context(), id, *body.IsRead); err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		ArticleID int64 `json:"article_id"`
		IsRead    bool  `json:"is_read"`
	}{ArticleID: id, IsRead: *body.IsRead})
}

// clusterRead marks every member of a story cluster read or unread.
func (h *handlers) clusterRead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		IsRead *bool `json:"is_read"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.IsRead == nil {
		WriteError(w, http.StatusBadRequest, "is_read is required")
		return
	}
	affected, err := h.mutations.SetClusterRead(r.Context(), id, *body.IsRead)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		ClusterID          int64   `json:"cluster_id"`
		IsRead             bool    `json:"is_read"`
		AffectedArticleIDs []int64 `json:"affected_article_ids"`
	}{ClusterID: id, IsRead: *body.IsRead, AffectedArticleIDs: affected})
}

// markAllRead marks a whole stream read and returns the article ids the UI can
// pass back to read-bulk to undo the action. all=true ignores before_timestamp
// and includes future-dated articles; otherwise the timestamp cutoff applies.
func (h *handlers) markAllRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Scope           string `json:"scope"`
		ID              int64  `json:"id"`
		All             bool   `json:"all"`
		BeforeTimestamp string `json:"before_timestamp"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	var (
		affected []int64
		err      error
	)
	if body.All {
		affected, err = h.mutations.MarkStreamReadAll(r.Context(), body.Scope, body.ID)
	} else {
		var before time.Time
		if body.BeforeTimestamp != "" {
			parsed, parseErr := time.Parse(time.RFC3339, body.BeforeTimestamp)
			if parseErr != nil {
				WriteError(w, http.StatusBadRequest, "invalid before_timestamp")
				return
			}
			before = parsed
		}
		affected, err = h.mutations.MarkStreamRead(r.Context(), body.Scope, body.ID, before)
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		AffectedArticleIDs []int64 `json:"affected_article_ids"`
	}{AffectedArticleIDs: affected})
}

// articlesReadBulk marks an explicit list of articles read or unread.
func (h *handlers) articlesReadBulk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ArticleIDs []int64 `json:"article_ids"`
		IsRead     *bool   `json:"is_read"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.IsRead == nil {
		WriteError(w, http.StatusBadRequest, "is_read is required")
		return
	}

	updated, err := h.mutations.SetArticlesReadBulk(r.Context(), body.ArticleIDs, *body.IsRead)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		Updated int `json:"updated"`
	}{Updated: updated})
}

// articleSave marks one article saved or unsaved.
func (h *handlers) articleSave(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		IsSaved *bool `json:"is_saved"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if body.IsSaved == nil {
		WriteError(w, http.StatusBadRequest, "is_saved is required")
		return
	}
	if err := h.mutations.SetArticleSaved(r.Context(), id, *body.IsSaved); err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		ArticleID int64 `json:"article_id"`
		IsSaved   bool  `json:"is_saved"`
	}{ArticleID: id, IsSaved: *body.IsSaved})
}

// feedback records an explicit vote on an article, cluster, or topic. Value
// validation and target existence checks belong to the service.
func (h *handlers) feedback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TargetType string `json:"target_type"`
		TargetID   int64  `json:"target_id"`
		Value      int    `json:"value"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	isDimmed, err := h.mutations.SetFeedback(r.Context(), body.TargetType, body.TargetID, body.Value)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		TargetType string `json:"target_type"`
		TargetID   int64  `json:"target_id"`
		Value      int    `json:"value"`
		IsDimmed   bool   `json:"is_dimmed"`
	}{
		TargetType: body.TargetType,
		TargetID:   body.TargetID,
		Value:      body.Value,
		IsDimmed:   isDimmed,
	})
}
