package api_test

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

func TestAPISyncEndpointGzipAndValidation(t *testing.T) {
	app := newAPITestApp(t, nil)

	// Seed one feed and one article.
	feedResp := app.requestJSON(t, http.MethodPost, "/api/feeds", map[string]any{
		"url":   "https://sync-api.example/rss.xml",
		"title": "Sync API Feed",
	})
	var feed model.Feed
	decodeAPIResponse(t, feedResp, http.StatusCreated, &feed)

	past := time.Now().UTC().Add(-10 * time.Minute)
	if _, err := app.db.Exec(t.Context(), `
		INSERT INTO articles (feed_id, guid, url, title, content_html, content_text, published_at, fetched_at, state_updated_at)
		VALUES (?, 'sync-g1', 'https://sync-api.example/1', 'Sync Hello', '<p>Hello sync</p>', 'Hello sync', ?, ?, ?)`,
		feed.ID, db.FormatTime(past), db.FormatTime(past), db.FormatTime(past)); err != nil {
		t.Fatalf("insert article: %v", err)
	}

	// Verify /api/auth/status explicitly enforces Cache-Control: no-store.
	authResp := app.request(t, http.MethodGet, "/api/auth/status", "", nil)
	defer authResp.Body.Close()
	if got := authResp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("/api/auth/status Cache-Control = %q, want no-store", got)
	}

	// Request with Accept-Encoding: gzip -> verify gzip compressed response + Cache-Control: no-store.
	req, err := http.NewRequest(http.MethodGet, app.server.URL+"/api/sync", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	// Use a transport with DisableCompression so Go's http.Client does not strip
	// Content-Encoding transparently before we assert it.
	rawClient := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	resp, err := rawClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/sync gzip: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sync status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gz.Close()

	var snap model.SyncSnapshot
	if err := json.NewDecoder(gz).Decode(&snap); err != nil {
		t.Fatalf("decode gzip sync snapshot: %v", err)
	}
	if !snap.Full || len(snap.Articles) != 1 || snap.Articles[0].Title != "Sync Hello" {
		t.Fatalf("sync snapshot = %+v, want full with 1 article", snap)
	}

	// Invalid since query returns 400.
	badResp := app.request(t, http.MethodGet, "/api/sync?since=not-a-timestamp", "", nil)
	if msg := decodeAPIError(t, badResp, http.StatusBadRequest); msg == "" {
		t.Fatal("invalid since expected non-empty 400 error")
	}

	// Valid since query returns incremental delta.
	var delta model.SyncSnapshot
	app.getJSON(t, "/api/sync?since="+snap.ServerTime.UTC().Format(time.RFC3339Nano), http.StatusOK, &delta)
	if delta.Full {
		t.Fatal("delta sync returned full=true, want false")
	}
	if len(delta.Articles) != 0 {
		t.Fatalf("unchanged delta articles = %d, want 0", len(delta.Articles))
	}
}
