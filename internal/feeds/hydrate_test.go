package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
)

func seedArticle(t *testing.T, d *db.DB, articleURL string, linkedURLs []string, contentText string) int64 {
	t.Helper()
	ctx := context.Background()
	if linkedURLs == nil {
		linkedURLs = []string{}
	}

	var feedID int64
	if err := d.WriteQueryRow(ctx,
		`INSERT INTO feeds (url, title) VALUES (?, ?) RETURNING id`,
		articleURL+"/feed", articleURL+"/feed",
	).Scan(&feedID); err != nil {
		t.Fatalf("insert feed: %v", err)
	}

	var articleID int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, linked_urls, title, content_text, published_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`,
		feedID, "guid:"+articleURL, articleURL, db.JSONStrings(linkedURLs), "Test article", contentText, db.Now(),
	).Scan(&articleID); err != nil {
		t.Fatalf("insert article: %v", err)
	}
	return articleID
}

type articleState struct {
	extractionStatus string
	extractedHTML    string
	extractedText    string
	contentText      string
	title            string
	author           string
	sourceMeta       string
	stateUpdatedAt   string
}

func loadArticleState(t *testing.T, d *db.DB, articleID int64) articleState {
	t.Helper()
	var state articleState
	err := d.QueryRow(context.Background(), `
		SELECT extraction_status,
		       COALESCE(extracted_html, ''),
		       COALESCE(extracted_text, ''),
		       COALESCE(content_text, ''),
		       title,
		       COALESCE(author, ''),
		       COALESCE(source_meta, ''),
		       state_updated_at
		FROM articles WHERE id = ?`, articleID,
	).Scan(&state.extractionStatus, &state.extractedHTML, &state.extractedText, &state.contentText,
		&state.title, &state.author, &state.sourceMeta, &state.stateUpdatedAt)
	if err != nil {
		t.Fatalf("query article %d: %v", articleID, err)
	}
	return state
}

const hydrateOldStateUpdatedAt = "2020-01-01T00:00:00.000000000Z"

func setArticleState(t *testing.T, d *db.DB, articleID int64, sourceMeta, stateUpdatedAt string) {
	t.Helper()
	if _, err := d.Exec(context.Background(),
		`UPDATE articles SET source_meta = ?, state_updated_at = ? WHERE id = ?`,
		sourceMeta, stateUpdatedAt, articleID); err != nil {
		t.Fatalf("set article state: %v", err)
	}
}

func seedManualArticle(t *testing.T, d *db.DB, articleURL, title, sourceMeta string) int64 {
	t.Helper()
	ctx := context.Background()
	if sourceMeta == "" {
		sourceMeta = "null"
	}

	var feedID int64
	if err := d.WriteQueryRow(ctx,
		`INSERT INTO feeds (kind, url, title) VALUES ('manual', ?, ?) RETURNING id`,
		"edition://saved-urls-"+articleURL, "Saved URLs",
	).Scan(&feedID); err != nil {
		t.Fatalf("insert manual feed: %v", err)
	}

	var articleID int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, source_meta, extraction_status, published_at)
		VALUES (?, ?, ?, ?, ?, ?, 'none', ?)
		RETURNING id`,
		feedID, "guid:"+articleURL, articleURL, articleURL, title, sourceMeta, db.Now(),
	).Scan(&articleID); err != nil {
		t.Fatalf("insert manual article: %v", err)
	}
	return articleID
}

func decodeTestSourceMeta(t *testing.T, raw string) map[string]any {
	t.Helper()
	meta := map[string]any{}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return meta
	}
	if err := json.Unmarshal([]byte(trimmed), &meta); err != nil {
		t.Fatalf("decode source_meta %q: %v", raw, err)
	}
	return meta
}

// readablePage renders a realistic article page with navigation, ads, and a
// script around a long article body containing sentinel.
func readablePage(sentinel string) string {
	const paragraph = "The workshop shelves are crowded with half-finished radios, brass fittings, and glass tubes that glow with a warm orange light. Every clock on the bench tells a slightly different story about the passage of time, and the owner insists that each one keeps better time than the phone in his pocket."

	var body strings.Builder
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&body, "<p>%s</p>\n", paragraph)
	}
	fmt.Fprintf(&body, "<p>The project on the bench right now is called %s, and it has taken over most of the free space in the room.</p>\n", sentinel)

	return `<!doctype html>
<html>
<head><title>Nixie tube workshop</title><script>window.tracker = "bad";</script></head>
<body>
<header><nav><a href="/">Home</a><a href="/about">About</a></nav></header>
<div class="ad-banner">Advertisement: buy a new soldering iron today!</div>
<article>
<h1>A workshop full of glowing clocks</h1>
` + body.String() + `</article>
<aside class="sidebar"><p>Related posts you may enjoy reading later.</p></aside>
<footer><p>Copyright 2026</p></footer>
</body>
</html>`
}

func TestShouldHydrateAndTargetURL(t *testing.T) {
	d := db.NewTestDB(t)
	h := NewHydrator(d, http.DefaultClient)

	hydrateCases := []struct {
		name string
		text string
		want bool
	}{
		{"empty", "", true},
		{"whitespace only", "  \n\t  ", true},
		{"399 characters", strings.Repeat("a", 399), true},
		{"400 characters", strings.Repeat("a", 400), false},
	}
	for _, tc := range hydrateCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := h.ShouldHydrate(tc.text); got != tc.want {
				t.Errorf("ShouldHydrate(%d characters) = %v, want %v", len(tc.text), got, tc.want)
			}
		})
	}

	const articleURL = "https://example.com/article"
	targetCases := []struct {
		name       string
		linkedURLs []string
		want       string
	}{
		{"no linked URLs", nil, articleURL},
		{"empty linked URLs", []string{}, articleURL},
		{"first linked URL", []string{"https://example.com/linked", "https://example.com/other"}, "https://example.com/linked"},
		{"first non-empty linked URL", []string{"", "https://example.com/linked", "https://example.com/other"}, "https://example.com/linked"},
	}
	for _, tc := range targetCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := h.TargetURL(articleURL, tc.linkedURLs); got != tc.want {
				t.Errorf("TargetURL(%q) = %q, want %q", tc.linkedURLs, got, tc.want)
			}
		})
	}
}

func TestHydrateArticleExtractsReadableContent(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/article" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, readablePage("NIXIE_TUBE_PROSE_SENTINEL"))
	}))
	defer srv.Close()

	articleID := seedArticle(t, d, srv.URL+"/article", nil, "short teaser")
	h := NewHydrator(d, srv.Client())

	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "ok" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "ok")
	}
	if !strings.Contains(state.extractedText, "NIXIE_TUBE_PROSE_SENTINEL") {
		t.Errorf("extracted_text is missing sentinel: %q", state.extractedText)
	}
	if strings.TrimSpace(state.extractedHTML) == "" {
		t.Error("extracted_html is empty")
	}
	if strings.Contains(strings.ToLower(state.extractedHTML), "<script") {
		t.Errorf("extracted_html contains script markup: %q", state.extractedHTML)
	}
	if strings.Contains(state.extractedText, "Advertisement: buy a new soldering iron") {
		t.Errorf("extracted_text kept page chrome instead of only readable content: %q", state.extractedText)
	}
	if state.contentText != "short teaser" {
		t.Errorf("content_text = %q, want original %q", state.contentText, "short teaser")
	}
}

func TestHydrateArticleLinkblogFollowsLinkedURL(t *testing.T) {
	d := db.NewTestDB(t)

	mux := http.NewServeMux()
	mux.HandleFunc("/techmeme", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><html><body><h1>Techmeme</h1><p>Aggregated links from around the web.</p></body></html>`)
	})
	mux.HandleFunc("/story", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, readablePage("LINKBLOG_STORY_SENTINEL"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	articleID := seedArticle(t, d, srv.URL+"/techmeme", []string{srv.URL + "/story"}, "aggregator teaser")
	h := NewHydrator(d, srv.Client())

	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "ok" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "ok")
	}
	if !strings.Contains(state.extractedText, "LINKBLOG_STORY_SENTINEL") {
		t.Errorf("extracted_text is missing linked-story sentinel: %q", state.extractedText)
	}
}

func TestHydrateArticlePaywallOr403GracefulFallback(t *testing.T) {
	d := db.NewTestDB(t)

	t.Run("403 response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<html><body><p>Subscribe to read this story.</p></body></html>")
		}))
		defer srv.Close()

		articleID := seedArticle(t, d, srv.URL+"/paywall", nil, "ORIGINAL_PROSE_SENTINEL")
		h := NewHydrator(d, srv.Client())

		if err := h.HydrateArticle(context.Background(), articleID); err != nil {
			t.Fatalf("HydrateArticle returned error for 403: %v", err)
		}

		state := loadArticleState(t, d, articleID)
		if state.extractionStatus != "failed" {
			t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "failed")
		}
		if state.contentText != "ORIGINAL_PROSE_SENTINEL" {
			t.Errorf("content_text = %q, want original", state.contentText)
		}
		if state.extractedHTML != "" || state.extractedText != "" {
			t.Errorf("extracted columns changed on fallback: html=%q text=%q", state.extractedHTML, state.extractedText)
		}
	})

	t.Run("non-HTML content type", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/pdf")
			fmt.Fprint(w, "%PDF-1.7 pretend payload")
		}))
		defer srv.Close()

		articleID := seedArticle(t, d, srv.URL+"/paper.pdf", nil, "ORIGINAL_PROSE_SENTINEL")
		h := NewHydrator(d, srv.Client())

		if err := h.HydrateArticle(context.Background(), articleID); err != nil {
			t.Fatalf("HydrateArticle returned error for PDF: %v", err)
		}

		state := loadArticleState(t, d, articleID)
		if state.extractionStatus != "skipped" {
			t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "skipped")
		}
		if state.contentText != "ORIGINAL_PROSE_SENTINEL" {
			t.Errorf("content_text = %q, want original", state.contentText)
		}
	})
}

func TestHydrateArticleTransportErrorGracefulFallback(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, readablePage("UNREACHABLE_SENTINEL"))
	}))
	articleURL := srv.URL + "/article"
	srv.Close()

	articleID := seedArticle(t, d, articleURL, nil, "original body")
	h := NewHydrator(d, http.DefaultClient)

	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle returned error for transport failure: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "failed" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "failed")
	}
	if state.contentText != "original body" {
		t.Errorf("content_text = %q, want original", state.contentText)
	}
}

func TestHydrateArticleMissingArticleReturnsError(t *testing.T) {
	d := db.NewTestDB(t)
	h := NewHydrator(d, http.DefaultClient)

	if err := h.HydrateArticle(context.Background(), 987654321); err == nil {
		t.Fatal("HydrateArticle returned nil error for a missing article")
	}
}

// upgradeReadablePage is readablePage with a known extractable title, byline,
// site name, and lead image.
func upgradeReadablePage(sentinel string) string {
	return strings.Replace(readablePage(sentinel),
		"<title>Nixie tube workshop</title>",
		`<title>Upgraded Clock Story</title><meta name="author" content="Grace Hopper"><meta property="og:site_name" content="Clock Quarterly"><meta property="og:image" content="/lead.png">`,
		1)
}

func TestHydrateArticlePersistsExtractionErrorAndBumpsState(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "<html><body><p>Subscribe to read this story.</p></body></html>")
	}))
	defer srv.Close()

	articleID := seedArticle(t, d, srv.URL+"/paywall", nil, "teaser")
	setArticleState(t, d, articleID, `{"note":"keep me","saved_via":"api"}`, hydrateOldStateUpdatedAt)

	h := NewHydrator(d, srv.Client())
	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "failed" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "failed")
	}
	if state.stateUpdatedAt == hydrateOldStateUpdatedAt {
		t.Errorf("state_updated_at was not bumped: %q", state.stateUpdatedAt)
	}
	meta := decodeTestSourceMeta(t, state.sourceMeta)
	if got := meta["extraction_error"]; got != "HTTP 403 Forbidden" {
		t.Errorf("source_meta.extraction_error = %v, want %q", got, "HTTP 403 Forbidden")
	}
	if got := meta["note"]; got != "keep me" {
		t.Errorf("source_meta.note = %v, want %q", got, "keep me")
	}
	if got := meta["saved_via"]; got != "api" {
		t.Errorf("source_meta.saved_via = %v, want %q", got, "api")
	}
}

func TestHydrateArticleClearsExtractionErrorOnSuccess(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, readablePage("CLEAR_ERROR_SENTINEL"))
	}))
	defer srv.Close()

	articleID := seedArticle(t, d, srv.URL+"/article", nil, "teaser")
	setArticleState(t, d, articleID, `{"extraction_error":"stale failure","note":"keep me"}`, hydrateOldStateUpdatedAt)

	h := NewHydrator(d, srv.Client())
	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "ok" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "ok")
	}
	if state.stateUpdatedAt == hydrateOldStateUpdatedAt {
		t.Errorf("state_updated_at was not bumped: %q", state.stateUpdatedAt)
	}
	if !strings.Contains(state.extractedText, "CLEAR_ERROR_SENTINEL") {
		t.Errorf("extracted_text is missing sentinel: %q", state.extractedText)
	}
	meta := decodeTestSourceMeta(t, state.sourceMeta)
	if _, ok := meta["extraction_error"]; ok {
		t.Errorf("source_meta.extraction_error was not deleted: %v", meta)
	}
	if got := meta["note"]; got != "keep me" {
		t.Errorf("source_meta.note = %v, want %q", got, "keep me")
	}
}

// TestHydrateArticlePreservesConcurrentNote proves hydration merges its
// extraction into the latest source_meta, so a note saved while the page fetch
// was in flight survives.
func TestHydrateArticlePreservesConcurrentNote(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	fetchStarted := make(chan struct{})
	releaseFetch := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(fetchStarted)
		<-releaseFetch
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, readablePage("CONCURRENT_NOTE_SENTINEL"))
	}))
	defer srv.Close()

	articleID := seedArticle(t, d, srv.URL+"/story", nil, "teaser")
	setArticleState(t, d, articleID, `{"saved_via":"api"}`, hydrateOldStateUpdatedAt)

	h := NewHydrator(d, srv.Client())
	done := make(chan error, 1)
	go func() { done <- h.HydrateArticle(ctx, articleID) }()
	select {
	case <-fetchStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("HydrateArticle never started its page fetch")
	}
	if _, err := d.Exec(ctx,
		`UPDATE articles SET source_meta = json_set(source_meta, '$.note', ?) WHERE id = ?`,
		"saved while hydrating", articleID); err != nil {
		t.Fatalf("write concurrent note: %v", err)
	}
	close(releaseFetch)
	if err := <-done; err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	meta := decodeTestSourceMeta(t, state.sourceMeta)
	if got := meta["note"]; got != "saved while hydrating" {
		t.Errorf("source_meta.note = %v, want the concurrent note preserved", got)
	}
	if got := meta["saved_via"]; got != "api" {
		t.Errorf("source_meta.saved_via = %v, want %q preserved", got, "api")
	}
	if !strings.Contains(state.extractedText, "CONCURRENT_NOTE_SENTINEL") {
		t.Errorf("extracted_text is missing sentinel: %q", state.extractedText)
	}
}

func TestHydrateArticleMarksNonHTMLAsSkipped(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		fmt.Fprint(w, "%PDF-1.7 pretend payload")
	}))
	defer srv.Close()

	articleID := seedArticle(t, d, srv.URL+"/paper.pdf", nil, "teaser")
	setArticleState(t, d, articleID, `{"note":"keep me"}`, hydrateOldStateUpdatedAt)

	h := NewHydrator(d, srv.Client())
	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "skipped" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "skipped")
	}
	if state.stateUpdatedAt == hydrateOldStateUpdatedAt {
		t.Errorf("state_updated_at was not bumped: %q", state.stateUpdatedAt)
	}
	if state.extractedHTML != "" || state.extractedText != "" {
		t.Errorf("skipped extraction wrote content: html=%q text=%q", state.extractedHTML, state.extractedText)
	}
	meta := decodeTestSourceMeta(t, state.sourceMeta)
	wantError := `unsupported content type "application/pdf"`
	if got := meta["extraction_error"]; got != wantError {
		t.Errorf("source_meta.extraction_error = %v, want %q", got, wantError)
	}
	if got := meta["note"]; got != "keep me" {
		t.Errorf("source_meta.note = %v, want %q", got, "keep me")
	}
}

func TestHydrateArticleManualUpgradesFallbackTitleAndMetadata(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, upgradeReadablePage("MANUAL_UPGRADE_SENTINEL"))
	}))
	defer srv.Close()

	articleID := seedManualArticle(t, d, srv.URL+"/story", "127.0.0.1/story", `{"title_source":"fallback","note":"read later"}`)

	h := NewHydrator(d, srv.Client())
	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "ok" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "ok")
	}
	if state.title != "Upgraded Clock Story" {
		t.Errorf("title = %q, want %q", state.title, "Upgraded Clock Story")
	}
	if state.author != "Grace Hopper" {
		t.Errorf("author = %q, want %q", state.author, "Grace Hopper")
	}
	if !strings.Contains(state.extractedText, "MANUAL_UPGRADE_SENTINEL") {
		t.Errorf("extracted_text is missing sentinel: %q", state.extractedText)
	}

	meta := decodeTestSourceMeta(t, state.sourceMeta)
	if got := meta["title_source"]; got != "extracted" {
		t.Errorf("source_meta.title_source = %v, want %q", got, "extracted")
	}
	if got := meta["note"]; got != "read later" {
		t.Errorf("source_meta.note = %v, want %q", got, "read later")
	}
	if got := meta["site_name"]; got != "Clock Quarterly" {
		t.Errorf("source_meta.site_name = %v, want %q", got, "Clock Quarterly")
	}
	srvURL, _ := url.Parse(srv.URL)
	wantDomain := strings.TrimPrefix(strings.ToLower(srvURL.Hostname()), "www.")
	if got := meta["domain"]; got != wantDomain {
		t.Errorf("source_meta.domain = %v, want %q", got, wantDomain)
	}
	if got := meta["image_url"]; got != srv.URL+"/lead.png" {
		t.Errorf("source_meta.image_url = %v, want %q", got, srv.URL+"/lead.png")
	}
}

// TestHydrateArticleManualTitlelessPageKeepsFallback proves a manual bookmark
// keeps its URL-derived title and fallback provenance when the fetched page has
// no title of its own.
func TestHydrateArticleManualTitlelessPageKeepsFallback(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		var body strings.Builder
		for i := 0; i < 8; i++ {
			fmt.Fprintf(&body, "<p>%s</p>\n", extractTestParagraph)
		}
		fmt.Fprint(w, "<!doctype html><html><body>"+body.String()+"</body></html>")
	}))
	defer srv.Close()

	articleID := seedManualArticle(t, d, srv.URL+"/story", "127.0.0.1/story", `{"title_source":"fallback","note":"read later"}`)

	h := NewHydrator(d, srv.Client())
	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "ok" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "ok")
	}
	if state.title != "127.0.0.1/story" {
		t.Errorf("title = %q, want the fallback title preserved", state.title)
	}
	meta := decodeTestSourceMeta(t, state.sourceMeta)
	if got := meta["title_source"]; got != "fallback" {
		t.Errorf("source_meta.title_source = %v, want %q", got, "fallback")
	}
	if got := meta["note"]; got != "read later" {
		t.Errorf("source_meta.note = %v, want %q", got, "read later")
	}
}

func TestHydrateArticleDoesNotUpgradeRSSFallbackTitle(t *testing.T) {
	d := db.NewTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, upgradeReadablePage("RSS_NO_UPGRADE_SENTINEL"))
	}))
	defer srv.Close()

	articleID := seedArticle(t, d, srv.URL+"/story", nil, "teaser")
	setArticleState(t, d, articleID, `{"title_source":"fallback"}`, hydrateOldStateUpdatedAt)

	h := NewHydrator(d, srv.Client())
	if err := h.HydrateArticle(context.Background(), articleID); err != nil {
		t.Fatalf("HydrateArticle: %v", err)
	}

	state := loadArticleState(t, d, articleID)
	if state.extractionStatus != "ok" {
		t.Errorf("extraction_status = %q, want %q", state.extractionStatus, "ok")
	}
	if state.title != "Test article" {
		t.Errorf("title = %q, want the existing RSS title %q", state.title, "Test article")
	}
	meta := decodeTestSourceMeta(t, state.sourceMeta)
	if got := meta["title_source"]; got != "fallback" {
		t.Errorf("source_meta.title_source = %v, want %q", got, "fallback")
	}
	if _, ok := meta["site_name"]; ok {
		t.Errorf("RSS hydration unexpectedly wrote source_meta.site_name: %v", meta)
	}
}
