package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

type stubTopicPreviewer struct {
	result *model.TopicPreview
	err    error
	name   string
	prompt string
}

func (s *stubTopicPreviewer) PreviewTopic(_ context.Context, name, prompt string, _ int) (*model.TopicPreview, error) {
	s.name = name
	s.prompt = prompt
	if s.err != nil {
		return nil, s.err
	}
	return s.result, nil
}

func TestAPITopicPreviewEndpoint(t *testing.T) {
	// 1. Without previewer configured -> 400 on blank input, 503 Service Unavailable on valid input.
	app := newAPITestApp(t, nil)

	blankResp := app.requestJSON(t, http.MethodPost, "/api/topics/preview", map[string]any{
		"name":   "Keyboards",
		"prompt": "   ",
	})
	if msg := decodeAPIError(t, blankResp, http.StatusBadRequest); msg == "" {
		t.Fatal("blank prompt expected 400 error message")
	}

	unavailResp := app.requestJSON(t, http.MethodPost, "/api/topics/preview", map[string]any{
		"name":   "Keyboards",
		"prompt": "Mechanical keyboards and QMK firmware.",
	})
	if msg := decodeAPIError(t, unavailResp, http.StatusServiceUnavailable); msg == "" {
		t.Fatal("nil previewer expected 503 error message")
	}

	// 2. With previewer wired -> returns 200 OK with Cache-Control: no-store and matches.
	pool := db.NewTestPool(t)
	previewer := &stubTopicPreviewer{
		result: &model.TopicPreview{
			Matches: []model.TopicPreviewArticle{
				{
					ID:          42,
					Title:       "Split Keyboard Build Log",
					FeedTitle:   "Keeb Weekly",
					URL:         "https://keeb.example/42",
					Snippet:     "Building a split QMK board.",
					PublishedAt: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC),
					Confidence:  0.91,
				},
			},
			ScannedCount: 45,
			TotalRecent:  120,
			LookbackDays: 14,
		},
	}
	router := api.NewRouter(api.RouterDeps{
		Stream:    service.NewStreamService(pool),
		Mutations: service.NewMutationService(pool, nil),
		Feeds:     service.NewFeedService(pool, nil, nil, nil),
		Topics:    service.NewTopicService(pool, nil).WithPreviewer(previewer),
		SPAFS:     fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}},
	})
	srv := httptest.NewServer(router)
	defer srv.Close()

	body, err := json.Marshal(map[string]any{
		"name":   "Keyboards",
		"prompt": "Split ergonomic keyboards.",
	})
	if err != nil {
		t.Fatalf("marshal preview payload: %v", err)
	}
	resp, err := http.Post(srv.URL+"/api/topics/preview", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/topics/preview: %v", err)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var got model.TopicPreview
	decodeAPIResponse(t, resp, http.StatusOK, &got)
	if len(got.Matches) != 1 || got.Matches[0].ID != 42 || got.ScannedCount != 45 {
		t.Fatalf("preview response = %+v, want 1 match ID=42 scanned=45", got)
	}
	if previewer.name != "Keyboards" || previewer.prompt != "Split ergonomic keyboards." {
		t.Fatalf("previewer received name=%q prompt=%q", previewer.name, previewer.prompt)
	}
}
