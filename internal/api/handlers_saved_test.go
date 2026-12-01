package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

// savedAPIPage renders a readable article body around one sentinel word.
func savedAPIPage(title, sentinel string) string {
	const paragraph = "The workshop shelves are crowded with half-finished radios, brass fittings, and glass tubes that glow with a warm orange light. Every clock on the bench tells a slightly different story about the passage of time."
	var body strings.Builder
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&body, "<p>%s</p>\n", paragraph)
	}
	fmt.Fprintf(&body, "<p>The project on the bench is called %s.</p>\n", sentinel)
	return "<!doctype html><html><head><title>" + title + "</title></head><body><article><h1>" + title +
		"</h1>" + body.String() + "</article></body></html>"
}

// savedAPIRewriteClient routes every request to the fake upstream so handler
// tests can use realistic bookmark URLs.
func savedAPIRewriteClient(upstream *httptest.Server) *http.Client {
	base, _ := url.Parse(upstream.URL)
	return &http.Client{Transport: savedAPIRewriteTransport{base: base}}
}

type savedAPIRewriteTransport struct {
	base *url.URL
}

func (t savedAPIRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = t.base.Scheme
	clone.URL.Host = t.base.Host
	return http.DefaultTransport.RoundTrip(clone)
}

// newSavedHandlerApp wires a real schema and router for the saved and token
// endpoints. When requireAuth is true the router rejects unauthenticated
// requests and returns the TokenService that verifies Bearer tokens.
func newSavedHandlerApp(t *testing.T, savedClient *http.Client, requireAuth bool) (*apiTestApp, *service.TokenService) {
	t.Helper()
	d := db.NewTestDB(t)
	stream := service.NewStreamService(d)
	tokenService := service.NewTokenService(d)

	var auth *api.AuthManager
	if requireAuth {
		var err error
		auth, err = api.NewAuthManager("hunter2", "", "")
		if err != nil {
			t.Fatalf("create auth manager: %v", err)
		}
		auth.WithTokenVerifier(tokenService)
	}

	router := api.NewRouter(api.RouterDeps{
		Auth:      auth,
		Stream:    stream,
		Mutations: service.NewMutationService(d, &sqlRanker{db: d}),
		Saved:     service.NewSavedService(d, savedClient, nil, stream, false),
		Tokens:    tokenService,
		SPAFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)},
		},
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	return &apiTestApp{db: d, server: server, client: &http.Client{Jar: jar}}, tokenService
}

func (a *apiTestApp) requestBearer(t *testing.T, method, path, token string, payload any) *http.Response {
	t.Helper()
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
	}
	req, err := http.NewRequest(method, a.server.URL+path, strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := a.client.Do(req)
	if err != nil {
		t.Fatalf("send request: %v", err)
	}
	return resp
}

type savedAPIArticleResponse struct {
	Article      model.Article `json:"article"`
	Created      bool          `json:"created"`
	Deduplicated bool          `json:"deduplicated"`
}

func assertNoContent(t *testing.T, resp *http.Response) {
	t.Helper()
	payload := readAPIResponse(t, resp)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("%s %s status = %d, want 204; body = %q",
			resp.Request.Method, resp.Request.URL, resp.StatusCode, payload)
	}
	if len(payload) != 0 {
		t.Fatalf("%s %s body = %q, want empty", resp.Request.Method, resp.Request.URL, payload)
	}
}

func TestSavedAPIEndpointsLifecycle(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(savedAPIPage("Refetched API Title", "apirefetchword")))
	}))
	defer server.Close()
	app, _ := newSavedHandlerApp(t, savedAPIRewriteClient(server), false)

	invalidSave := app.requestJSON(t, http.MethodPost, "/api/saved", map[string]any{"url": "javascript:alert(1)"})
	if message := decodeAPIError(t, invalidSave, http.StatusBadRequest); message != "invalid input" {
		t.Errorf("invalid url error = %q, want invalid input", message)
	}

	invalidVia := app.requestJSON(t, http.MethodPost, "/api/saved", map[string]any{
		"url": "https://apilife.example/via", "saved_via": "email", "wait": false,
	})
	if message := decodeAPIError(t, invalidVia, http.StatusBadRequest); message != "invalid input" {
		t.Errorf("invalid saved_via error = %q, want invalid input", message)
	}

	url := "https://apilife.example/story?utm_source=feed"
	createdResp := app.requestJSON(t, http.MethodPost, "/api/saved", map[string]any{
		"url":          url,
		"title":        "API bookmark",
		"note":         "  from the api  ",
		"content_html": savedAPIPage("Page Title", "apicreateword"),
		"saved_via":    "api",
	})
	var created savedAPIArticleResponse
	decodeAPIResponse(t, createdResp, http.StatusCreated, &created)
	if !created.Created || created.Deduplicated {
		t.Fatalf("created/deduplicated = %v/%v, want true/false", created.Created, created.Deduplicated)
	}
	if created.Article.ID == 0 || created.Article.FeedKind != "manual" {
		t.Fatalf("article id/kind = %d/%q, want positive/manual", created.Article.ID, created.Article.FeedKind)
	}
	if created.Article.Title != "API bookmark" || created.Article.Note != "from the api" {
		t.Errorf("title/note = %q/%q, want caller values", created.Article.Title, created.Article.Note)
	}
	if created.Article.ExtractionStatus != "ok" || !strings.Contains(created.Article.ExtractedHTML, "apicreateword") {
		t.Errorf("extraction = %q/%q, want ok with apicreateword", created.Article.ExtractionStatus, created.Article.ExtractedHTML)
	}

	dedupeResp := app.requestJSON(t, http.MethodPost, "/api/saved", map[string]any{
		"url": url, "wait": false,
	})
	var dedupe savedAPIArticleResponse
	decodeAPIResponse(t, dedupeResp, http.StatusOK, &dedupe)
	if dedupe.Created || !dedupe.Deduplicated {
		t.Fatalf("dedupe created/deduplicated = %v/%v, want false/true", dedupe.Created, dedupe.Deduplicated)
	}
	if dedupe.Article.ID != created.Article.ID {
		t.Errorf("dedupe id = %d, want %d", dedupe.Article.ID, created.Article.ID)
	}

	patchResp := app.requestJSON(t, http.MethodPatch, fmt.Sprintf("/api/saved/%d", created.Article.ID), map[string]any{
		"title": "Edited API title",
		"note":  "edited note",
	})
	var patched struct {
		Article model.Article `json:"article"`
	}
	decodeAPIResponse(t, patchResp, http.StatusOK, &patched)
	if patched.Article.Title != "Edited API title" || patched.Article.Note != "edited note" {
		t.Errorf("patched title/note = %q/%q", patched.Article.Title, patched.Article.Note)
	}

	invalidPatch := app.requestJSON(t, http.MethodPatch, fmt.Sprintf("/api/saved/%d", created.Article.ID), map[string]any{
		"title": "   ",
	})
	if message := decodeAPIError(t, invalidPatch, http.StatusBadRequest); message != "invalid input" {
		t.Errorf("blank title error = %q, want invalid input", message)
	}
	missingPatch := app.requestJSON(t, http.MethodPatch, "/api/saved/999999", map[string]any{"note": "x"})
	if message := decodeAPIError(t, missingPatch, http.StatusNotFound); message != "not found" {
		t.Errorf("missing patch error = %q, want not found", message)
	}

	refetchResp := app.requestJSON(t, http.MethodPost, fmt.Sprintf("/api/saved/%d/refetch", created.Article.ID), nil)
	var refetched struct {
		Article model.Article `json:"article"`
	}
	decodeAPIResponse(t, refetchResp, http.StatusOK, &refetched)
	if refetched.Article.ExtractionStatus != "ok" || !strings.Contains(refetched.Article.ExtractedHTML, "apirefetchword") {
		t.Errorf("refetched extraction = %q/%q", refetched.Article.ExtractionStatus, refetched.Article.ExtractedHTML)
	}
	if refetched.Article.Title != "Edited API title" {
		t.Errorf("refetched title = %q, want the user-edited title preserved", refetched.Article.Title)
	}

	deleteResp := app.request(t, http.MethodDelete, fmt.Sprintf("/api/saved/%d", created.Article.ID), "", nil)
	assertNoContent(t, deleteResp)
	var count int
	if err := app.db.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, created.Article.ID).Scan(&count); err != nil {
		t.Fatalf("count deleted bookmark: %v", err)
	}
	if count != 0 {
		t.Errorf("manual bookmark count = %d, want 0", count)
	}
	missingDelete := app.request(t, http.MethodDelete, fmt.Sprintf("/api/saved/%d", created.Article.ID), "", nil)
	decodeAPIError(t, missingDelete, http.StatusNotFound)
}

func TestSavedAPIDeleteSubscribedArticleKeepsRow(t *testing.T) {
	ctx := context.Background()
	app, _ := newSavedHandlerApp(t, http.DefaultClient, false)

	var feedID int64
	if err := app.db.WriteQueryRow(ctx,
		`INSERT INTO feeds (url, title) VALUES ('https://api-delete.example/feed.xml', 'Delete Feed') RETURNING id`).
		Scan(&feedID); err != nil {
		t.Fatalf("seed feed: %v", err)
	}
	var articleID int64
	if err := app.db.WriteQueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, published_at, is_saved, saved_at)
		VALUES (?, 'api-delete-guid', 'https://api-delete.example/story', 'Saved story', ?, 1, ?)
		RETURNING id`,
		feedID, db.FormatTime(time.Now().UTC()), db.Now()).Scan(&articleID); err != nil {
		t.Fatalf("seed article: %v", err)
	}

	resp := app.request(t, http.MethodDelete, fmt.Sprintf("/api/saved/%d", articleID), "", nil)
	assertNoContent(t, resp)
	var isSaved bool
	var savedAt *time.Time
	if err := app.db.QueryRow(ctx, `SELECT is_saved, saved_at FROM articles WHERE id = ?`, articleID).
		Scan(&isSaved, db.ScanNullTime(&savedAt)); err != nil {
		t.Fatalf("load article: %v", err)
	}
	if isSaved || savedAt != nil {
		t.Errorf("subscribed delete left saved=%v savedAt=%v, want false/nil", isSaved, savedAt)
	}
}

func TestSavedAPIRequiresBearerToken(t *testing.T) {
	app, tokens := newSavedHandlerApp(t, http.DefaultClient, true)
	ctx := context.Background()

	unauthorized := app.requestJSON(t, http.MethodPost, "/api/saved", map[string]any{
		"url": "https://auth.example/story", "content_html": savedAPIPage("Auth", "authword"),
	})
	if message := decodeAPIError(t, unauthorized, http.StatusUnauthorized); message != "unauthorized" {
		t.Errorf("unauthenticated error = %q, want unauthorized", message)
	}

	_, plaintext, err := tokens.CreateToken(ctx, "Shortcut", nil)
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	authorized := app.requestBearer(t, http.MethodPost, "/api/saved", plaintext, map[string]any{
		"url": "https://auth.example/story", "content_html": savedAPIPage("Auth", "authword"),
	})
	var result savedAPIArticleResponse
	decodeAPIResponse(t, authorized, http.StatusCreated, &result)
	if !result.Created || result.Article.FeedKind != "manual" {
		t.Errorf("authorized save created/kind = %v/%q", result.Created, result.Article.FeedKind)
	}

	badToken := app.requestBearer(t, http.MethodPost, "/api/saved", "ed_bogus", map[string]any{"url": "https://auth.example/other"})
	decodeAPIError(t, badToken, http.StatusUnauthorized)
}

func TestSavedAPIConcurrentDuplicateSaves(t *testing.T) {
	app, _ := newSavedHandlerApp(t, http.DefaultClient, false)
	ctx := context.Background()
	url := "https://api-race.example/duplicate"

	const workers = 8
	type outcome struct {
		status int
		err    error
	}
	outcomes := make(chan outcome, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, buildErr := http.NewRequest(http.MethodPost, app.server.URL+"/api/saved",
				strings.NewReader(`{"url":"`+url+`","wait":false}`))
			if buildErr != nil {
				outcomes <- outcome{err: buildErr}
				return
			}
			req.Header.Set("Content-Type", "application/json")
			resp, doErr := app.client.Do(req)
			if doErr != nil {
				outcomes <- outcome{err: doErr}
				return
			}
			buf, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			var err error
			if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
				err = fmt.Errorf("status %d body %s", resp.StatusCode, buf)
			}
			outcomes <- outcome{status: resp.StatusCode, err: err}
		}()
	}
	wg.Wait()
	close(outcomes)

	createdCount := 0
	for result := range outcomes {
		if result.err != nil {
			t.Error(result.err)
		}
		if result.status == http.StatusCreated {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Errorf("201 responses = %d, want 1", createdCount)
	}
	var count int
	if err := app.db.QueryRow(ctx, `
		SELECT count(*) FROM articles a JOIN feeds f ON f.id = a.feed_id
		WHERE f.kind = 'manual' AND a.canonical_url = ?`,
		feeds.CanonicalizeURL(url)).Scan(&count); err != nil {
		t.Fatalf("count duplicates: %v", err)
	}
	if count != 1 {
		t.Errorf("saved rows = %d, want 1", count)
	}
}

func TestSavedAPISSRFBookmarkPersists(t *testing.T) {
	app, _ := newSavedHandlerApp(t, feeds.NewSafeHTTPClient(5*time.Second, false), false)

	resp := app.requestJSON(t, http.MethodPost, "/api/saved", map[string]any{
		"url": "http://127.0.0.1:9/private",
	})
	var result savedAPIArticleResponse
	decodeAPIResponse(t, resp, http.StatusCreated, &result)
	if result.Article.ExtractionStatus != "failed" {
		t.Errorf("SSRF extraction_status = %q, want failed", result.Article.ExtractionStatus)
	}
	var meta map[string]any
	if err := json.Unmarshal(result.Article.SourceMeta, &meta); err != nil {
		t.Fatalf("decode source_meta: %v", err)
	}
	if meta["extraction_error"] != "request blocked" {
		t.Errorf("SSRF extraction_error = %v, want request blocked", meta["extraction_error"])
	}
}

func TestTokenAPIEndpoints(t *testing.T) {
	app, _ := newSavedHandlerApp(t, http.DefaultClient, false)

	createResp := app.requestJSON(t, http.MethodPost, "/api/settings/tokens", map[string]any{"name": "iOS Shortcut"})
	var created struct {
		Token     model.APIToken `json:"token"`
		Plaintext string         `json:"plaintext"`
	}
	decodeAPIResponse(t, createResp, http.StatusCreated, &created)
	if created.Token.ID == 0 || created.Token.Name != "iOS Shortcut" {
		t.Errorf("created token = %+v", created.Token)
	}
	if !strings.HasPrefix(created.Plaintext, "ed_") || len(created.Plaintext) < 20 {
		t.Errorf("plaintext = %q, want ed_ token", created.Plaintext)
	}
	if created.Token.TokenPrefix != created.Plaintext[:10] {
		t.Errorf("token prefix = %q, want first 10 chars of plaintext", created.Token.TokenPrefix)
	}

	listResp := app.request(t, http.MethodGet, "/api/settings/tokens", "", nil)
	var listed struct {
		Tokens []model.APIToken `json:"tokens"`
	}
	decodeAPIResponse(t, listResp, http.StatusOK, &listed)
	if len(listed.Tokens) != 1 || listed.Tokens[0].ID != created.Token.ID {
		t.Fatalf("listed tokens = %+v, want the created token", listed.Tokens)
	}

	deleteResp := app.request(t, http.MethodDelete, fmt.Sprintf("/api/settings/tokens/%d", created.Token.ID), "", nil)
	assertNoContent(t, deleteResp)
	listResp = app.request(t, http.MethodGet, "/api/settings/tokens", "", nil)
	listed = struct {
		Tokens []model.APIToken `json:"tokens"`
	}{}
	decodeAPIResponse(t, listResp, http.StatusOK, &listed)
	if len(listed.Tokens) != 0 {
		t.Errorf("tokens after delete = %+v, want empty", listed.Tokens)
	}

	missingDelete := app.request(t, http.MethodDelete, "/api/settings/tokens/999999", "", nil)
	decodeAPIError(t, missingDelete, http.StatusNotFound)
	blankCreate := app.requestJSON(t, http.MethodPost, "/api/settings/tokens", map[string]any{"name": "  "})
	if message := decodeAPIError(t, blankCreate, http.StatusBadRequest); message != "invalid input" {
		t.Errorf("blank token name error = %q, want invalid input", message)
	}
}
