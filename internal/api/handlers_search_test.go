package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

type apiFixedEmbedder struct {
	vec []float32
	err error
}

func (e apiFixedEmbedder) Embed(_ context.Context, _ string, texts []string) ([][]float32, error) {
	if e.err != nil {
		return nil, e.err
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = e.vec
	}
	return out, nil
}

func newSearchAPITestApp(t *testing.T, embedder model.Embedder, embedModel string, requireAuth bool) (*apiTestApp, *service.TokenService) {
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
		Search:    service.NewSearchService(d, embedder, embedModel, stream),
		Tokens:    tokenService,
		SPAFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)},
		},
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &apiTestApp{db: d, server: server, client: http.DefaultClient}, tokenService
}

func seedSearchArticle(t *testing.T, d *db.DB, title, content, publishedAt string) int64 {
	t.Helper()
	var feedID int64
	if err := d.WriteQueryRow(context.Background(),
		`INSERT INTO feeds (url, title) VALUES (?, ?)
		 ON CONFLICT(url) DO UPDATE SET title = excluded.title
		 RETURNING id`,
		"https://search.example/feed.xml", "Search Feed").Scan(&feedID); err != nil {
		t.Fatalf("seed feed: %v", err)
	}
	var id int64
	if err := d.WriteQueryRow(context.Background(), `
		INSERT INTO articles (feed_id, guid, url, title, content_text, published_at)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
		feedID, title, "https://search.example/"+title, title, content, publishedAt).Scan(&id); err != nil {
		t.Fatalf("seed article: %v", err)
	}
	return id
}

func TestSearchAPIRequiresAuthAndValidates(t *testing.T) {
	app, tokens := newSearchAPITestApp(t, nil, "embed-model", true)
	ctx := context.Background()
	_, token, err := tokens.CreateToken(ctx, "cli", nil)
	if err != nil {
		t.Fatalf("create token: %v", err)
	}

	unauth := app.request(t, http.MethodGet, "/api/search?q=sqlite", "", nil)
	if msg := decodeAPIError(t, unauth, http.StatusUnauthorized); msg == "" {
		t.Fatal("unauthorized response missing error message")
	}

	seedSearchArticle(t, app.db, "SQLite guide", "wal tuning", db.Now())

	resp := app.requestBearer(t, http.MethodGet, "/api/search", token, nil)
	if msg := decodeAPIError(t, resp, http.StatusBadRequest); msg != "invalid input" {
		t.Fatalf("missing q error = %q, want invalid input", msg)
	}

	resp = app.requestBearer(t, http.MethodGet, "/api/search?q=sqlite&id=abc", token, nil)
	if msg := decodeAPIError(t, resp, http.StatusBadRequest); msg != "invalid id" {
		t.Fatalf("bad id error = %q, want invalid id", msg)
	}
	resp = app.requestBearer(t, http.MethodGet, "/api/search?q=sqlite&limit=abc", token, nil)
	if msg := decodeAPIError(t, resp, http.StatusBadRequest); msg != "invalid limit" {
		t.Fatalf("bad limit error = %q, want invalid limit", msg)
	}
	resp = app.requestBearer(t, http.MethodGet, "/api/search?q=sqlite&mode=magic", token, nil)
	if msg := decodeAPIError(t, resp, http.StatusBadRequest); msg != "invalid input" {
		t.Fatalf("bad mode error = %q, want invalid input", msg)
	}
	resp = app.requestBearer(t, http.MethodGet, "/api/search?q=sqlite&mode=semantic", token, nil)
	if msg := decodeAPIError(t, resp, http.StatusServiceUnavailable); msg != "service unavailable" {
		t.Fatalf("semantic unavailable error = %q, want service unavailable", msg)
	}

	resp = app.requestBearer(t, http.MethodGet, "/api/search?q=sqlite", token, nil)
	var body model.SearchResponse
	decodeAPIResponse(t, resp, http.StatusOK, &body)
	if body.EffectiveMode != "fts" || body.Mode != "hybrid" || body.SemanticAvailable || len(body.Items) != 1 {
		t.Fatalf("search response = %+v", body)
	}
	if body.Items[0].Article.Title != "SQLite guide" || body.Items[0].MatchType != "fts" {
		t.Fatalf("search hit = %+v", body.Items[0])
	}
}

func TestSearchAPIHybridSemanticAndScopeParams(t *testing.T) {
	app, _ := newSearchAPITestApp(t, apiFixedEmbedder{vec: []float32{1, 0}}, "embed-model", false)
	ctx := context.Background()

	alpha := seedSearchArticle(t, app.db, "Alpha rust", "rust memory", "2026-12-01T12:00:00Z")
	beta := seedSearchArticle(t, app.db, "Beta", "lifetimes", "2026-12-01T11:00:00Z")
	if err := db.UpsertArticleEmbedding(ctx, app.db, alpha, "embed-model", []float32{1, 0}); err != nil {
		t.Fatalf("embed alpha: %v", err)
	}
	if err := db.UpsertArticleEmbedding(ctx, app.db, beta, "embed-model", []float32{0.8, 0.2}); err != nil {
		t.Fatalf("embed beta: %v", err)
	}

	resp := app.request(t, http.MethodGet, "/api/search?q=rust&mode=hybrid&limit=5", "", nil)
	var body model.SearchResponse
	decodeAPIResponse(t, resp, http.StatusOK, &body)
	if body.EffectiveMode != "hybrid" || !body.SemanticAvailable {
		t.Fatalf("hybrid response = %+v", body)
	}
	if len(body.Items) != 2 {
		t.Fatalf("hybrid items = %d, want 2: %+v", len(body.Items), body.Items)
	}
	if body.Items[0].Article.ID != alpha || body.Items[0].MatchType != "both" || body.Items[0].Similarity == nil {
		t.Fatalf("top hybrid hit = %+v", body.Items[0])
	}
	if body.Items[1].Article.ID != beta || body.Items[1].MatchType != "semantic" || body.Items[1].Similarity == nil {
		t.Fatalf("second hybrid hit = %+v", body.Items[1])
	}

	// Scope params reach the service: feed scope with an unknown feed yields no hits.
	resp = app.request(t, http.MethodGet, "/api/search?q=rust&mode=hybrid&scope=feed&id=999", "", nil)
	decodeAPIResponse(t, resp, http.StatusOK, &body)
	if body.Scope != "feed" || body.ScopeID != 999 || len(body.Items) != 0 || body.Items == nil {
		t.Fatalf("scoped response = %+v", body)
	}

	resp = app.request(t, http.MethodGet, "/api/search?q=rust&scope=feed", "", nil)
	if msg := decodeAPIError(t, resp, http.StatusBadRequest); msg != "invalid input" {
		t.Fatalf("missing scope id error = %q, want invalid input", msg)
	}

	raw := app.request(t, http.MethodGet, "/api/search?q=rust&mode=semantic&filter=unread&limit=1", "", nil)
	var rawBody map[string]any
	decodeAPIResponse(t, raw, http.StatusOK, &rawBody)
	if rawBody["effective_mode"] != "semantic" || rawBody["filter"] != "unread" {
		t.Fatalf("semantic response envelope = %v", rawBody)
	}
	encoded, _ := json.Marshal(rawBody["items"])
	if string(encoded) == "null" || len(rawBody["items"].([]any)) != 1 {
		t.Fatalf("semantic items = %s", encoded)
	}
}
