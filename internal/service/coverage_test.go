package service_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

const (
	coverageEmbedModel   = "emb-qwen3"
	coverageDeciderModel = "coverage-test-decider"
	coverageDims         = 1024
)

// coverageStubDecider scores candidates by the historical item shown in the
// state. The same-day burst would score highest if the 24-hour cutoff let it
// through, making a filter regression visible.
type coverageStubDecider struct {
	mu    sync.Mutex
	calls int
}

func (d *coverageStubDecider) Decide(_ context.Context, _ string, state string, prompts map[string]string) (map[string]float64, error) {
	d.mu.Lock()
	d.calls++
	d.mu.Unlock()

	scores := make(map[string]float64, len(prompts))
	for key := range prompts {
		switch {
		case strings.Contains(state, "Acme widget recall"):
			scores[key] = 0.88
		case strings.Contains(state, "Acme widget five-year retrospective"):
			scores[key] = 0.81
		case strings.Contains(state, "Acme widget: the original patent"):
			scores[key] = 0.81
		case strings.Contains(state, "Acme widget same-day burst"):
			scores[key] = 0.95
		default:
			scores[key] = 0.15
		}
	}
	return scores, nil
}

func (d *coverageStubDecider) callCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

var _ model.Decider = (*coverageStubDecider)(nil)

type coverageStubEmbedder struct {
	mu    sync.Mutex
	calls int
	vec   []float32
}

func (e *coverageStubEmbedder) Embed(_ context.Context, _ string, texts []string) ([][]float32, error) {
	e.mu.Lock()
	e.calls++
	e.mu.Unlock()
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = e.vec
	}
	return out, nil
}

func (e *coverageStubEmbedder) callCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

var _ model.Embedder = (*coverageStubEmbedder)(nil)

// coverageAxisVector returns a unit vector along one axis of a 1024-dim
// embedding.
func coverageAxisVector(axis int) []float32 {
	vec := make([]float32, coverageDims)
	vec[axis] = 1
	return vec
}

// coveragePlaneVector returns a unit vector in the first two dimensions.
func coveragePlaneVector(first, second float32) []float32 {
	vec := make([]float32, coverageDims)
	vec[0] = first
	vec[1] = second
	return vec
}

func coverageSizedPlaneVector(dims int, first, second float32) []float32 {
	vec := make([]float32, dims)
	vec[0] = first
	vec[1] = second
	return vec
}

func seedCoverageFeed(t *testing.T, ctx context.Context, pool *pgxpool.Pool, title, url string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO feeds (url, title) VALUES ($1, $2) RETURNING id`, url, title).Scan(&id); err != nil {
		t.Fatalf("seed coverage feed %q: %v", title, err)
	}
	return id
}

func seedCoverageArticle(t *testing.T, ctx context.Context, pool *pgxpool.Pool, feedID int64, title string, publishedAt time.Time, isRead bool) int64 {
	t.Helper()
	slug := strings.ToLower(strings.ReplaceAll(title, " ", "-"))
	var id int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, content_text, published_at, is_read)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`,
		feedID, title, "https://example.com/coverage/"+slug, title,
		title+" background body text for previous coverage.", publishedAt, isRead).Scan(&id); err != nil {
		t.Fatalf("seed coverage article %q: %v", title, err)
	}
	return id
}

func seedCoverageEmbedding(t *testing.T, ctx context.Context, pool *pgxpool.Pool, articleID int64, modelName string, dims int, vec []float32) {
	t.Helper()
	if _, err := pool.Exec(ctx, `
		INSERT INTO article_embeddings (article_id, model, dims, embedding)
		VALUES ($1, $2, $3, $4)`,
		articleID, modelName, dims, pgvector.NewVector(vec)); err != nil {
		t.Fatalf("seed embedding for article %d: %v", articleID, err)
	}
}

func seedCoverageCluster(
	t *testing.T, ctx context.Context, pool *pgxpool.Pool,
	headline, embedModel string, centroid []float32, centroidDims int,
	firstPublished, lastPublished time.Time, articleCount, distinctFeeds int,
	memberIDs []int64,
) int64 {
	t.Helper()
	var centroidArg any
	if len(centroid) > 0 {
		centroidArg = pgvector.NewVector(centroid)
	}
	var id int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO story_clusters (
			headline, embedding_model, centroid_dims, centroid,
			first_published_at, last_published_at, article_count, distinct_feed_count
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id`,
		headline, embedModel, centroidDims, centroidArg,
		firstPublished, lastPublished, articleCount, distinctFeeds).Scan(&id); err != nil {
		t.Fatalf("seed coverage cluster %q: %v", headline, err)
	}
	for _, articleID := range memberIDs {
		if _, err := pool.Exec(ctx, `
			INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES ($1, $2)`,
			id, articleID); err != nil {
			t.Fatalf("add article %d to coverage cluster %d: %v", articleID, id, err)
		}
	}
	return id
}

func assertCoverageItemsEqual(t *testing.T, got, want []model.PreviousCoverageItem) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("coverage items = %d, want %d\n got: %+v\nwant: %+v", len(got), len(want), got, want)
	}
	for i := range got {
		if got[i].Kind != want[i].Kind || got[i].ID != want[i].ID ||
			got[i].ArticleID != want[i].ArticleID || got[i].Headline != want[i].Headline ||
			got[i].FeedTitle != want[i].FeedTitle || got[i].SourceCount != want[i].SourceCount ||
			got[i].URL != want[i].URL || got[i].Snippet != want[i].Snippet ||
			got[i].IsRead != want[i].IsRead || got[i].Confidence != want[i].Confidence ||
			!got[i].PublishedAt.Equal(want[i].PublishedAt) {
			t.Fatalf("coverage item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestCoverageServiceClusterAndArticlePreviousCoverage(t *testing.T) {
	pool := db.NewTestPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	now := time.Now().UTC().Truncate(time.Second)

	feedA := seedCoverageFeed(t, ctx, pool, "Alpha News", "https://alpha.example/rss")
	feedB := seedCoverageFeed(t, ctx, pool, "Beta Wire", "https://beta.example/rss")
	feedC := seedCoverageFeed(t, ctx, pool, "Gamma Review", "https://gamma.example/rss")

	// Current cluster: two members published today, plus a stale centroid from
	// an older embedding model. The stale centroid points along an unused axis,
	// so using it instead of averaging the member embeddings would return no
	// previous coverage at all.
	currentRef := now.Add(-2 * time.Hour)
	currentA1 := seedCoverageArticle(t, ctx, pool, feedA, "Acme unveils a new widget", now.Add(-90*time.Minute), false)
	currentA2 := seedCoverageArticle(t, ctx, pool, feedB, "Acme widget launch hands-on", now.Add(-80*time.Minute), true)
	seedCoverageEmbedding(t, ctx, pool, currentA1, coverageEmbedModel, coverageDims, coverageAxisVector(0))
	seedCoverageEmbedding(t, ctx, pool, currentA2, coverageEmbedModel, coverageDims, coverageAxisVector(0))
	currentCluster := seedCoverageCluster(t, ctx, pool,
		"Acme unveils the new widget", "old-model", coverageAxisVector(1023), coverageDims,
		currentRef, now.Add(-80*time.Minute), 2, 2, []int64{currentA1, currentA2})

	// Historical cluster 20 days ago, two members from two feeds. The lead
	// article is read while a sibling is still unread, so a collapsed cluster
	// item whose is_read reflects the whole cluster (not the lead) is false.
	historicalFirst := now.Add(-20 * 24 * time.Hour)
	historicalLast := historicalFirst.Add(time.Hour)
	historicalB1 := seedCoverageArticle(t, ctx, pool, feedA, "Acme widget recall expands", historicalFirst, true)
	historicalB2 := seedCoverageArticle(t, ctx, pool, feedB, "Acme widget recall: what owners should know", historicalLast, false)
	for _, id := range []int64{historicalB1, historicalB2} {
		seedCoverageEmbedding(t, ctx, pool, id, coverageEmbedModel, coverageDims, coveragePlaneVector(0.995, 0.0999))
	}
	historicalCluster := seedCoverageCluster(t, ctx, pool,
		"Acme widget recall", coverageEmbedModel, coverageAxisVector(0), coverageDims,
		historicalFirst, historicalLast, 2, 2, []int64{historicalB1, historicalB2})

	// Related standalone post 60 days ago: close enough to the current cluster
	// to pass the vector floor, and approved by the decider.
	relatedAt := now.Add(-60 * 24 * time.Hour)
	relatedArticle := seedCoverageArticle(t, ctx, pool, feedC, "Acme widget five-year retrospective", relatedAt, true)
	seedCoverageEmbedding(t, ctx, pool, relatedArticle, coverageEmbedModel, coverageDims, coveragePlaneVector(0.8, 0.6))

	// Unrelated post 30 days ago: orthogonal to the current story.
	unrelatedArticle := seedCoverageArticle(t, ctx, pool, feedC, "Local bakery wins an award", now.Add(-30*24*time.Hour), true)
	seedCoverageEmbedding(t, ctx, pool, unrelatedArticle, coverageEmbedModel, coverageDims, coverageAxisVector(1))

	// Same-day burst post: only two hours older than the current story and
	// vectorially identical, so only the 24-hour cutoff keeps it out.
	sameDayArticle := seedCoverageArticle(t, ctx, pool, feedA, "Acme widget same-day burst", now.Add(-4*time.Hour), false)
	seedCoverageEmbedding(t, ctx, pool, sameDayArticle, coverageEmbedModel, coverageDims, coverageAxisVector(0))

	// Ancient standalone post 90 days ago. It is similar to the 60-day-old
	// article but not to the current cluster, so it only surfaces on the
	// article's own previous-coverage lookup.
	ancientArticle := seedCoverageArticle(t, ctx, pool, feedC, "Acme widget: the original patent", now.Add(-90*24*time.Hour), true)
	seedCoverageEmbedding(t, ctx, pool, ancientArticle, coverageEmbedModel, coverageDims, coveragePlaneVector(0.342, 0.94))

	decider := &coverageStubDecider{}
	svc := service.NewCoverageService(pool, nil, decider, coverageEmbedModel, coverageDeciderModel)

	first, err := svc.GetClusterPreviousCoverage(ctx, currentCluster, false)
	if err != nil {
		t.Fatalf("GetClusterPreviousCoverage: %v", err)
	}
	if first.Cached {
		t.Fatal("first GetClusterPreviousCoverage reported Cached = true, want false")
	}
	if first.EmbeddedCoveragePct != 100 {
		t.Fatalf("EmbeddedCoveragePct = %d, want 100 with every article embedded", first.EmbeddedCoveragePct)
	}
	if len(first.Items) != 2 {
		t.Fatalf("cluster previous coverage items = %d, want 2 (%+v)", len(first.Items), first.Items)
	}

	clusterItem := first.Items[0]
	if clusterItem.Kind != "cluster" || clusterItem.ID != historicalCluster {
		t.Fatalf("newest item = %+v, want the collapsed historical cluster %d", clusterItem, historicalCluster)
	}
	if clusterItem.SourceCount != 2 {
		t.Fatalf("collapsed cluster source_count = %d, want 2", clusterItem.SourceCount)
	}
	if clusterItem.Headline != "Acme widget recall" {
		t.Fatalf("collapsed cluster headline = %q, want the cluster headline", clusterItem.Headline)
	}
	if clusterItem.IsRead {
		t.Fatal("collapsed cluster is_read = true, want false because a member is unread")
	}
	if clusterItem.ArticleID != historicalB1 && clusterItem.ArticleID != historicalB2 {
		t.Fatalf("collapsed cluster article_id = %d, want one of the historical members", clusterItem.ArticleID)
	}
	if !clusterItem.PublishedAt.Equal(historicalLast) {
		t.Fatalf("collapsed cluster published_at = %v, want cluster last_published_at %v",
			clusterItem.PublishedAt, historicalLast)
	}
	if clusterItem.Confidence != 0.88 {
		t.Fatalf("collapsed cluster confidence = %v, want 0.88", clusterItem.Confidence)
	}
	if clusterItem.URL == "" || clusterItem.Snippet == "" {
		t.Fatalf("collapsed cluster url/snippet = %q/%q, want both populated", clusterItem.URL, clusterItem.Snippet)
	}

	articleItem := first.Items[1]
	if articleItem.Kind != "article" || articleItem.ID != relatedArticle || articleItem.ArticleID != relatedArticle {
		t.Fatalf("second item = %+v, want standalone article %d", articleItem, relatedArticle)
	}
	if articleItem.SourceCount != 1 {
		t.Fatalf("standalone source_count = %d, want 1", articleItem.SourceCount)
	}
	if articleItem.FeedTitle != "Gamma Review" {
		t.Fatalf("standalone feed_title = %q, want Gamma Review", articleItem.FeedTitle)
	}
	if !articleItem.IsRead {
		t.Fatal("standalone is_read = false, want true")
	}
	if articleItem.Confidence != 0.81 {
		t.Fatalf("standalone confidence = %v, want 0.81", articleItem.Confidence)
	}
	if !articleItem.PublishedAt.Equal(relatedAt) {
		t.Fatalf("standalone published_at = %v, want %v", articleItem.PublishedAt, relatedAt)
	}

	for _, item := range first.Items {
		switch item.ArticleID {
		case currentA1, currentA2, sameDayArticle, unrelatedArticle:
			t.Fatalf("excluded article %d leaked into previous coverage: %+v", item.ArticleID, item)
		}
		if item.ID == currentCluster {
			t.Fatalf("current cluster leaked into its own previous coverage: %+v", item)
		}
	}
	if !first.Items[0].PublishedAt.After(first.Items[1].PublishedAt) {
		t.Fatalf("items are not newest-first: %v then %v",
			first.Items[0].PublishedAt, first.Items[1].PublishedAt)
	}

	callsAfterFirst := decider.callCount()
	if callsAfterFirst != 2 {
		t.Fatalf("decider calls after first lookup = %d, want 2 candidates", callsAfterFirst)
	}

	// A fresh lookup within the 24-hour TTL must serve the cache and skip the
	// decider entirely.
	second, err := svc.GetClusterPreviousCoverage(ctx, currentCluster, false)
	if err != nil {
		t.Fatalf("cached GetClusterPreviousCoverage: %v", err)
	}
	if !second.Cached {
		t.Fatal("second GetClusterPreviousCoverage reported Cached = false, want true")
	}
	if decider.callCount() != callsAfterFirst {
		t.Fatalf("decider calls after cached lookup = %d, want %d", decider.callCount(), callsAfterFirst)
	}
	assertCoverageItemsEqual(t, second.Items, first.Items)

	// refresh=true bypasses the cache and recomputes.
	refreshed, err := svc.GetClusterPreviousCoverage(ctx, currentCluster, true)
	if err != nil {
		t.Fatalf("refresh GetClusterPreviousCoverage: %v", err)
	}
	if refreshed.Cached {
		t.Fatal("refresh GetClusterPreviousCoverage reported Cached = true, want false")
	}
	if decider.callCount() != callsAfterFirst+2 {
		t.Fatalf("decider calls after refresh = %d, want %d", decider.callCount(), callsAfterFirst+2)
	}
	assertCoverageItemsEqual(t, refreshed.Items, first.Items)

	// The standalone article's own history contains only the older, related
	// post, and excludes itself.
	articleCoverage, err := svc.GetArticlePreviousCoverage(ctx, relatedArticle, false)
	if err != nil {
		t.Fatalf("GetArticlePreviousCoverage: %v", err)
	}
	if articleCoverage.Cached {
		t.Fatal("article previous coverage reported Cached = true, want false")
	}
	if len(articleCoverage.Items) != 1 {
		t.Fatalf("article previous coverage items = %d, want 1 (%+v)",
			len(articleCoverage.Items), articleCoverage.Items)
	}
	ancientItem := articleCoverage.Items[0]
	if ancientItem.Kind != "article" || ancientItem.ID != ancientArticle || ancientItem.ArticleID != ancientArticle {
		t.Fatalf("article previous coverage item = %+v, want article %d", ancientItem, ancientArticle)
	}
	if ancientItem.Confidence != 0.81 {
		t.Fatalf("ancient article confidence = %v, want 0.81", ancientItem.Confidence)
	}

	if _, err := svc.GetArticlePreviousCoverage(ctx, 99999999, false); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("GetArticlePreviousCoverage missing error = %v, want ErrNotFound", err)
	}
	if _, err := svc.GetClusterPreviousCoverage(ctx, 99999999, false); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("GetClusterPreviousCoverage missing error = %v, want ErrNotFound", err)
	}
}

// TestCoverageServiceFallbackDimensionsWithoutDecider covers the generic
// vector-cast fallback used by non-production dimensions, the nil-decider
// similarity threshold, same-cluster sibling exclusion, and on-demand article
// embedding.
func TestCoverageServiceFallbackDimensionsWithoutDecider(t *testing.T) {
	pool := db.NewTestPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	const modelName = "coverage-fallback-4d"
	now := time.Now().UTC().Truncate(time.Second)
	feedA := seedCoverageFeed(t, ctx, pool, "Fallback Alpha", "https://fallback-alpha.example/rss")
	feedB := seedCoverageFeed(t, ctx, pool, "Fallback Beta", "https://fallback-beta.example/rss")

	relatedAt := now.Add(-10 * 24 * time.Hour)
	current := seedCoverageArticle(t, ctx, pool, feedA, "Narrow current story", now.Add(-time.Hour), false)
	seedCoverageEmbedding(t, ctx, pool, current, modelName, 4, []float32{1, 0, 0, 0})

	// Same-cluster sibling ten days old: older than the burst cutoff, so only
	// the explicit sibling exclusion keeps it out of the current article's
	// previous coverage.
	sibling := seedCoverageArticle(t, ctx, pool, feedB, "Narrow current story sibling", relatedAt, true)
	seedCoverageEmbedding(t, ctx, pool, sibling, modelName, 4, []float32{0.8, 0.6, 0, 0})
	seedCoverageCluster(t, ctx, pool, "Narrow current story cluster", "",
		nil, 0, now.Add(-time.Hour), now.Add(-time.Hour), 2, 2, []int64{current, sibling})

	related := seedCoverageArticle(t, ctx, pool, feedB, "Narrow related story", relatedAt, true)
	seedCoverageEmbedding(t, ctx, pool, related, modelName, 4, []float32{0.8, 0.6, 0, 0})

	unrelated := seedCoverageArticle(t, ctx, pool, feedA, "Narrow unrelated story", relatedAt, true)
	seedCoverageEmbedding(t, ctx, pool, unrelated, modelName, 4, []float32{0, 1, 0, 0})

	// This article has no embedding yet and is older than every other article,
	// so the lookup returns nothing while still storing the on-demand vector.
	unembedded := seedCoverageArticle(t, ctx, pool, feedA, "Narrow ancient story", now.Add(-200*24*time.Hour), true)

	embedder := &coverageStubEmbedder{vec: []float32{0.8, 0.6, 0, 0}}
	svc := service.NewCoverageService(pool, embedder, nil, modelName, "")

	coverage, err := svc.GetArticlePreviousCoverage(ctx, current, false)
	if err != nil {
		t.Fatalf("GetArticlePreviousCoverage with fallback dimensions: %v", err)
	}
	if coverage.Cached {
		t.Fatal("fallback lookup reported Cached = true, want false")
	}
	if len(coverage.Items) != 1 {
		t.Fatalf("fallback lookup items = %d, want 1 (%+v)", len(coverage.Items), coverage.Items)
	}
	item := coverage.Items[0]
	if item.Kind != "article" || item.ID != related || item.ArticleID != related {
		t.Fatalf("fallback lookup item = %+v, want related article %d", item, related)
	}
	if math.Abs(item.Confidence-0.8) > 1e-6 {
		t.Fatalf("fallback lookup confidence = %v, want 0.8", item.Confidence)
	}
	for _, item := range coverage.Items {
		if item.ID == sibling {
			t.Fatalf("same-cluster sibling leaked into article coverage: %+v", item)
		}
	}

	unembeddedCoverage, err := svc.GetArticlePreviousCoverage(ctx, unembedded, false)
	if err != nil {
		t.Fatalf("GetArticlePreviousCoverage for unembedded article: %v", err)
	}
	if len(unembeddedCoverage.Items) != 0 {
		t.Fatalf("unembedded article coverage items = %d, want 0 (%+v)",
			len(unembeddedCoverage.Items), unembeddedCoverage.Items)
	}
	if embedder.callCount() != 1 {
		t.Fatalf("embedder calls = %d, want 1", embedder.callCount())
	}
	var (
		storedDims int
		storedText string
	)
	if err := pool.QueryRow(ctx, `
		SELECT dims, embedding::text
		FROM article_embeddings
		WHERE article_id = $1 AND model = $2`,
		unembedded, modelName).Scan(&storedDims, &storedText); err != nil {
		t.Fatalf("load on-demand article embedding: %v", err)
	}
	if storedDims != 4 || storedText == "" {
		t.Fatalf("stored on-demand embedding dims=%d text=%q, want 4 dims", storedDims, storedText)
	}
}

// TestCoverageServiceStandardDimensionQueries exercises the exact vector and
// halfvec cast expressions used by the 768- and 3584-dim partial HNSW indexes.
func TestCoverageServiceStandardDimensionQueries(t *testing.T) {
	for _, dims := range []int{768, 3584} {
		t.Run(fmt.Sprintf("%dd", dims), func(t *testing.T) {
			pool := db.NewTestPool(t)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			now := time.Now().UTC().Truncate(time.Second)
			feed := seedCoverageFeed(t, ctx, pool, "Dimension Wire", fmt.Sprintf("https://dimension-%d.example/rss", dims))

			current := seedCoverageArticle(t, ctx, pool, feed, "Dimension current story", now.Add(-time.Hour), false)
			seedCoverageEmbedding(t, ctx, pool, current, coverageEmbedModel, dims, coverageSizedPlaneVector(dims, 1, 0))

			related := seedCoverageArticle(t, ctx, pool, feed, "Dimension related story", now.Add(-10*24*time.Hour), true)
			seedCoverageEmbedding(t, ctx, pool, related, coverageEmbedModel, dims, coverageSizedPlaneVector(dims, 0.8, 0.6))

			unrelated := seedCoverageArticle(t, ctx, pool, feed, "Dimension unrelated story", now.Add(-10*24*time.Hour), true)
			seedCoverageEmbedding(t, ctx, pool, unrelated, coverageEmbedModel, dims, coverageSizedPlaneVector(dims, 0, 1))

			svc := service.NewCoverageService(pool, nil, nil, coverageEmbedModel, "")
			coverage, err := svc.GetArticlePreviousCoverage(ctx, current, false)
			if err != nil {
				t.Fatalf("GetArticlePreviousCoverage for %d dims: %v", dims, err)
			}
			if len(coverage.Items) != 1 {
				t.Fatalf("%d-dim coverage items = %d, want 1 (%+v)", dims, len(coverage.Items), coverage.Items)
			}
			item := coverage.Items[0]
			if item.ID != related {
				t.Fatalf("%d-dim coverage item = %+v, want related article %d", dims, item, related)
			}
			if math.Abs(item.Confidence-0.8) > 1e-3 {
				t.Fatalf("%d-dim coverage confidence = %v, want 0.8", dims, item.Confidence)
			}
		})
	}
}
