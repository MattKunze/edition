package api

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// syncSnapshot serves GET /api/sync?since=<RFC3339>&limit=<N> for the PWA's
// background sync worker. It supports gzip compression and sets no-store so
// caches never serve stale sync deltas.
func (h *handlers) syncSnapshot(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var since *time.Time
	if rawSince := strings.TrimSpace(query.Get("since")); rawSince != "" {
		parsed, err := time.Parse(time.RFC3339Nano, rawSince)
		if err != nil {
			WriteError(w, http.StatusBadRequest, "invalid since timestamp")
			return
		}
		utc := parsed.UTC()
		since = &utc
	}

	var limit int
	if rawLimit := strings.TrimSpace(query.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 {
			WriteError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = parsed
	}

	snapshot, err := h.stream.GetSync(r.Context(), since, limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Accept-Encoding")

	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		gz := gzip.NewWriter(w)
		defer gz.Close()
		_ = json.NewEncoder(gz).Encode(snapshot)
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(snapshot)
}
