package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/jobs"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

// newEditionsCoverageTestApp mounts the editions and previous-coverage routes
// on the shared real-Postgres API harness.
func newEditionsCoverageTestApp(t *testing.T, pool *pgxpool.Pool, auth *api.AuthManager, aiEnabled bool) *apiTestApp {
	t.Helper()

	editions := service.NewEditionService(pool, jobs.NewQueue(pool), aiEnabled)
	coverage := service.NewCoverageService(pool, nil, nil, "api-coverage-model", "")

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	router := api.NewRouter(api.RouterDeps{
		Auth:      auth,
		Stream:    service.NewStreamService(pool).WithEditions(editions),
		Mutations: service.NewMutationService(pool, nil),
		Feeds:     service.NewFeedService(pool, nil, nil, nil),
		Topics:    service.NewTopicService(pool, nil),
		Editions:  editions,
		Coverage:  coverage,
		SPAFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)},
		},
	})

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &apiTestApp{pool: pool, server: server, client: &http.Client{Jar: jar}}
}

func seedAPIEdition(t *testing.T, ctx context.Context, pool *pgxpool.Pool, title string, start, end time.Time) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO editions (
			cadence, title, period_start, period_end,
			summary_md, summary_html, source_article_count
		) VALUES ('edition', $1, $2, $3, $4, $5, 1)
		RETURNING id`,
		title, start, end, title+" summary", "<p>"+title+" summary</p>").Scan(&id); err != nil {
		t.Fatalf("seed edition %q: %v", title, err)
	}
	return id
}

func requireNoStore(t *testing.T, resp *http.Response) {
	t.Helper()
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("%s %s Cache-Control = %q, want no-store",
			resp.Request.Method, resp.Request.URL, got)
	}
}

// TestAPIEditionsAndPreviousCoverageRoutes covers the six new protected routes:
// the uniform latest-edition envelope, refresh queueing and dedupe, edition
// listing and detail, previous-coverage cache/refresh behavior, and auth.
func TestAPIEditionsAndPreviousCoverageRoutes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := db.NewTestPool(t)
	app := newEditionsCoverageTestApp(t, pool, nil, false)

	// GET /api/editions/latest always answers 200 with the uniform envelope.
	resp := app.request(t, http.MethodGet, "/api/editions/latest", "", nil)
	requireNoStore(t, resp)
	var emptyLatest model.LatestEditionResponse
	decodeAPIResponse(t, resp, http.StatusOK, &emptyLatest)
	if emptyLatest.Edition != nil || emptyLatest.Generating || emptyLatest.AIEnabled {
		t.Fatalf("empty latest = %+v, want nil edition, not generating, AI disabled", emptyLatest)
	}

	// POST /api/editions/refresh is unavailable while AI is disabled.
	resp = app.requestJSON(t, http.MethodPost, "/api/editions/refresh", nil)
	requireNoStore(t, resp)
	if msg := decodeAPIError(t, resp, http.StatusServiceUnavailable); msg != "service unavailable" {
		t.Errorf("refresh with AI disabled error = %q, want %q", msg, "service unavailable")
	}

	feedID := app.seedFeed(t, ctx, "https://api-editions.example/feed.xml", "Editions Feed")
	articleID := app.seedArticle(t, ctx, feedID, "api-editions-article",
		time.Now().UTC().Add(-2*time.Hour), false)
	clusterID := app.seedCluster(t, ctx, "API editions cluster", articleID)

	now := time.Now().UTC().Truncate(time.Second)
	olderID := seedAPIEdition(t, ctx, pool, "Older Edition",
		now.Add(-30*time.Hour), now.Add(-24*time.Hour))
	newerID := seedAPIEdition(t, ctx, pool, "Newer Edition",
		now.Add(-12*time.Hour), now.Add(-6*time.Hour))

	// GET /api/editions lists seeded editions newest period_end first.
	resp = app.request(t, http.MethodGet, "/api/editions", "", nil)
	requireNoStore(t, resp)
	var listed []model.EditionSummary
	decodeAPIResponse(t, resp, http.StatusOK, &listed)
	if len(listed) != 2 {
		t.Fatalf("listed editions = %d, want 2 (%+v)", len(listed), listed)
	}
	if listed[0].ID != newerID || listed[1].ID != olderID {
		t.Fatalf("listed edition order = [%d, %d], want [%d, %d]",
			listed[0].ID, listed[1].ID, newerID, olderID)
	}

	// The latest envelope now carries the newest edition.
	resp = app.request(t, http.MethodGet, "/api/editions/latest", "", nil)
	requireNoStore(t, resp)
	var latest model.LatestEditionResponse
	decodeAPIResponse(t, resp, http.StatusOK, &latest)
	if latest.Edition == nil || latest.Edition.ID != newerID {
		t.Fatalf("latest edition = %+v, want edition %d", latest.Edition, newerID)
	}
	if latest.AIEnabled || latest.Generating {
		t.Fatalf("latest flags = generated %v AI %v, want false and false", latest.Generating, latest.AIEnabled)
	}

	// GET /api/editions/{id} returns the edition and 404s on unknown IDs.
	resp = app.request(t, http.MethodGet, fmt.Sprintf("/api/editions/%d", newerID), "", nil)
	requireNoStore(t, resp)
	var edition model.Edition
	decodeAPIResponse(t, resp, http.StatusOK, &edition)
	if edition.ID != newerID || edition.Title != "Newer Edition" {
		t.Fatalf("edition detail = %+v, want ID %d title Newer Edition", edition, newerID)
	}
	resp = app.request(t, http.MethodGet, fmt.Sprintf("/api/editions/%d", newerID+olderID+9999), "", nil)
	requireNoStore(t, resp)
	if msg := decodeAPIError(t, resp, http.StatusNotFound); msg != "not found" {
		t.Errorf("unknown edition error = %q, want %q", msg, "not found")
	}

	// Seed fresh cache entries so a normal lookup reports Cached while
	// ?refresh=1 / ?refresh=true bypasses them.
	if _, err := pool.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json, generated_at)
		VALUES ('cluster', $1, 'api-coverage-model', '[]'::jsonb, now())`, clusterID); err != nil {
		t.Fatalf("seed cluster coverage cache: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json, generated_at)
		VALUES ('article', $1, 'api-coverage-model', '[]'::jsonb, now())`, articleID); err != nil {
		t.Fatalf("seed article coverage cache: %v", err)
	}

	resp = app.request(t, http.MethodGet,
		fmt.Sprintf("/api/clusters/%d/previous-coverage", clusterID), "", nil)
	requireNoStore(t, resp)
	var clusterCoverage model.PreviousCoverage
	decodeAPIResponse(t, resp, http.StatusOK, &clusterCoverage)
	if !clusterCoverage.Cached {
		t.Fatalf("cluster previous coverage Cached = false, want a cache hit: %+v", clusterCoverage)
	}
	if len(clusterCoverage.Items) != 0 {
		t.Fatalf("cluster previous coverage items = %+v, want empty", clusterCoverage.Items)
	}

	resp = app.request(t, http.MethodGet,
		fmt.Sprintf("/api/clusters/%d/previous-coverage?refresh=1", clusterID), "", nil)
	requireNoStore(t, resp)
	var refreshedCluster model.PreviousCoverage
	decodeAPIResponse(t, resp, http.StatusOK, &refreshedCluster)
	if refreshedCluster.Cached {
		t.Fatalf("refresh=1 cluster previous coverage Cached = true, want a recompute: %+v", refreshedCluster)
	}

	resp = app.request(t, http.MethodGet,
		fmt.Sprintf("/api/articles/%d/previous-coverage", articleID), "", nil)
	requireNoStore(t, resp)
	var articleCoverage model.PreviousCoverage
	decodeAPIResponse(t, resp, http.StatusOK, &articleCoverage)
	if !articleCoverage.Cached {
		t.Fatalf("article previous coverage Cached = false, want a cache hit: %+v", articleCoverage)
	}

	resp = app.request(t, http.MethodGet,
		fmt.Sprintf("/api/articles/%d/previous-coverage?refresh=true", articleID), "", nil)
	requireNoStore(t, resp)
	var refreshedArticle model.PreviousCoverage
	decodeAPIResponse(t, resp, http.StatusOK, &refreshedArticle)
	if refreshedArticle.Cached {
		t.Fatalf("refresh=true article previous coverage Cached = true, want a recompute: %+v", refreshedArticle)
	}

	for _, path := range []string{
		"/api/clusters/99999999/previous-coverage",
		"/api/articles/99999999/previous-coverage",
	} {
		resp = app.request(t, http.MethodGet, path, "", nil)
		requireNoStore(t, resp)
		if msg := decodeAPIError(t, resp, http.StatusNotFound); msg != "not found" {
			t.Errorf("%s missing error = %q, want %q", path, msg, "not found")
		}
	}

	// Every new route sits behind RequireAuth when auth is configured.
	auth, err := api.NewAuthManager("hunter2", "", "test-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	authApp := newEditionsCoverageTestApp(t, pool, auth, true)
	protected := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/editions"},
		{http.MethodGet, "/api/editions/latest"},
		{http.MethodGet, fmt.Sprintf("/api/editions/%d", newerID)},
		{http.MethodPost, "/api/editions/refresh"},
		{http.MethodGet, fmt.Sprintf("/api/clusters/%d/previous-coverage", clusterID)},
		{http.MethodGet, fmt.Sprintf("/api/articles/%d/previous-coverage", articleID)},
	}
	for _, route := range protected {
		resp := authApp.request(t, route.method, route.path, "", nil)
		if msg := decodeAPIError(t, resp, http.StatusUnauthorized); msg != "unauthorized" {
			t.Errorf("%s %s unauthenticated error = %q, want %q",
				route.method, route.path, msg, "unauthorized")
		}
	}

	// With AI enabled, refresh queues one job and dedupes the next request.
	aiApp := newEditionsCoverageTestApp(t, pool, nil, true)
	resp = aiApp.requestJSON(t, http.MethodPost, "/api/editions/refresh", nil)
	requireNoStore(t, resp)
	var queued struct {
		Status string `json:"status"`
	}
	decodeAPIResponse(t, resp, http.StatusAccepted, &queued)
	if queued.Status != "queued" {
		t.Fatalf("first refresh status = %q, want queued", queued.Status)
	}

	resp = aiApp.requestJSON(t, http.MethodPost, "/api/editions/refresh", nil)
	requireNoStore(t, resp)
	var deduped struct {
		Status string `json:"status"`
	}
	decodeAPIResponse(t, resp, http.StatusAccepted, &deduped)
	if deduped.Status != "already_running" {
		t.Fatalf("second refresh status = %q, want already_running", deduped.Status)
	}

	// The latest endpoint keeps answering 200 while generation is queued.
	resp = aiApp.request(t, http.MethodGet, "/api/editions/latest", "", nil)
	requireNoStore(t, resp)
	var generating model.LatestEditionResponse
	decodeAPIResponse(t, resp, http.StatusOK, &generating)
	if !generating.Generating || !generating.AIEnabled {
		t.Fatalf("latest while generating = %+v, want generating and AI enabled", generating)
	}
}
