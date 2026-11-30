package clustering

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
)

var storyTestGUIDSeq atomic.Uint64

type storyTestArticleInput struct {
	FeedID        int64
	Title         string
	URL           string
	CanonicalURL  string
	LinkedURLs    []string
	ContentText   string
	ExtractedText string
	PublishedAt   time.Time
}

func storyTestFeed(t *testing.T, pool *db.DB, title, feedURL string) int64 {
	t.Helper()
	var id int64
	if err := pool.WriteQueryRow(context.Background(),
		`INSERT INTO feeds (title, url) VALUES (?, ?) RETURNING id`,
		title, feedURL).Scan(&id); err != nil {
		t.Fatalf("insert feed %q: %v", title, err)
	}
	return id
}

// clusteringTestManualFeed returns the manual read-it-later system feed seeded
// by migration 005.
func clusteringTestManualFeed(t *testing.T, pool *db.DB) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&id); err != nil {
		t.Fatalf("load manual system feed: %v", err)
	}
	return id
}

func storyTestInsertArticle(t *testing.T, pool *db.DB, in storyTestArticleInput) int64 {
	t.Helper()
	if in.LinkedURLs == nil {
		in.LinkedURLs = []string{}
	}
	var id int64
	err := pool.WriteQueryRow(context.Background(), `
		INSERT INTO articles (
			feed_id, guid, url, canonical_url, linked_urls, title,
			content_text, extracted_text, published_at
		) VALUES (?, ?, ?, NULLIF(?, ''), ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?)
		RETURNING id`,
		in.FeedID,
		fmt.Sprintf("story-test-guid-%d", storyTestGUIDSeq.Add(1)),
		in.URL,
		in.CanonicalURL,
		db.JSONStrings(in.LinkedURLs),
		in.Title,
		in.ContentText,
		in.ExtractedText,
		db.FormatTime(in.PublishedAt),
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert article %q: %v", in.Title, err)
	}
	return id
}

func storyTestInsertEmbedding(t *testing.T, pool *db.DB, articleID int64, modelName string, vec []float32) {
	t.Helper()
	if err := db.UpsertArticleEmbedding(context.Background(), pool, articleID, modelName, vec); err != nil {
		t.Fatalf("insert embedding for article %d: %v", articleID, err)
	}
}

func storyTestReadEmbedding(t *testing.T, pool *db.DB, articleID int64, modelName string) (int, []float32) {
	t.Helper()
	var (
		dims int
		blob []byte
	)
	if err := pool.QueryRow(context.Background(), `
		SELECT dims, embedding
		FROM article_embeddings
		WHERE article_id = ? AND model = ?`,
		articleID, modelName).Scan(&dims, &blob); err != nil {
		t.Fatalf("read embedding for article %d: %v", articleID, err)
	}
	vec, err := db.DecodeVector(blob)
	if err != nil {
		t.Fatalf("decode embedding for article %d: %v", articleID, err)
	}
	return dims, vec
}

func storyTestAssertVector(t *testing.T, label string, got, want []float32) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d dims, want %d", label, len(got), len(want))
	}
	for i := range want {
		if math.Abs(float64(got[i]-want[i])) > 1e-5 {
			t.Fatalf("%s: component %d = %v, want %v", label, i, got[i], want[i])
		}
	}
}

func storyTestUnitVector(dims int, values ...float32) []float32 {
	vec := make([]float32, dims)
	copy(vec, values)
	return vec
}

func storyTestPayloadArticleID(t *testing.T, payload any) int64 {
	t.Helper()
	m, ok := payload.(map[string]any)
	if !ok {
		t.Fatalf("payload = %T, want map[string]any", payload)
	}
	id, ok := m["article_id"].(int64)
	if !ok {
		t.Fatalf("payload article_id = %T, want int64", m["article_id"])
	}
	return id
}

type storyJob struct {
	Kind      string
	DedupeKey string
	Payload   any
}

type storyFakeEnqueuer struct {
	jobs []storyJob
	err  error
}

func (f *storyFakeEnqueuer) Enqueue(_ context.Context, kind string, dedupeKey string, payload any) error {
	if f.err != nil {
		return f.err
	}
	f.jobs = append(f.jobs, storyJob{Kind: kind, DedupeKey: dedupeKey, Payload: payload})
	return nil
}

type storyFakeEmbedder struct {
	calls     int
	model     string
	textCalls [][]string
	vectors   [][]float32
	err       error
}

func (f *storyFakeEmbedder) Embed(_ context.Context, modelName string, texts []string) ([][]float32, error) {
	f.calls++
	f.model = modelName
	f.textCalls = append(f.textCalls, append([]string{}, texts...))
	if f.err != nil {
		return nil, f.err
	}
	return f.vectors, nil
}

func TestArticleEmbedderCombinesExtractedTextAndEnqueuesDownstream(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	feedID := storyTestFeed(t, pool, "Feed One", "https://feed-one.example/rss")
	longExtract := strings.Repeat("Extracted detail. ", 200)
	articleID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:        feedID,
		Title:         "Acme unveils rocket",
		URL:           "https://feed-one.example/rocket",
		ContentText:   "  Short feed summary.  ",
		ExtractedText: "  " + longExtract + "  ",
		PublishedAt:   time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC),
	})

	embedder := &storyFakeEmbedder{vectors: [][]float32{{0.1, 0.2, 0.3, 0.4}}}
	enqueuer := &storyFakeEnqueuer{}
	embedderImpl := NewArticleEmbedder(pool, embedder, enqueuer, "test-embed")

	if err := embedderImpl.EmbedArticle(ctx, articleID); err != nil {
		t.Fatalf("EmbedArticle: %v", err)
	}

	if embedder.calls != 1 {
		t.Fatalf("embedder calls = %d, want 1", embedder.calls)
	}
	if embedder.model != "test-embed" {
		t.Fatalf("embedder model = %q, want test-embed", embedder.model)
	}
	if len(embedder.textCalls) != 1 || len(embedder.textCalls[0]) != 1 {
		t.Fatalf("embedder texts = %#v, want one call with one text", embedder.textCalls)
	}

	wantBodyRunes := []rune("Short feed summary.\n" + strings.TrimSpace(longExtract))
	if len(wantBodyRunes) > 1500 {
		wantBodyRunes = wantBodyRunes[:1500]
	}
	wantText := "Acme unveils rocket\n" + string(wantBodyRunes)
	if got := embedder.textCalls[0][0]; got != wantText {
		t.Fatalf("embedding text mismatch\n got: %q\nwant: %q", got, wantText)
	}

	dims, vec := storyTestReadEmbedding(t, pool, articleID, "test-embed")
	if dims != 4 {
		t.Fatalf("stored dims = %d, want 4", dims)
	}
	storyTestAssertVector(t, "stored embedding", vec, []float32{0.1, 0.2, 0.3, 0.4})

	wantJobs := []struct {
		kind string
		key  string
	}{
		{"story_cluster", fmt.Sprintf("story_cluster:%d", articleID)},
		{"topic_assign", fmt.Sprintf("topic_assign:%d", articleID)},
	}
	if len(enqueuer.jobs) != len(wantJobs) {
		t.Fatalf("enqueued %d jobs, want %d: %#v", len(enqueuer.jobs), len(wantJobs), enqueuer.jobs)
	}
	for i, want := range wantJobs {
		got := enqueuer.jobs[i]
		if got.Kind != want.kind || got.DedupeKey != want.key {
			t.Fatalf("job %d = (%q, %q), want (%q, %q)", i, got.Kind, got.DedupeKey, want.kind, want.key)
		}
		if gotID := storyTestPayloadArticleID(t, got.Payload); gotID != articleID {
			t.Fatalf("job %d payload article_id = %d, want %d", i, gotID, articleID)
		}
	}
}

func TestArticleEmbedderBatch(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	feedOne := storyTestFeed(t, pool, "Feed One", "https://feed-one.example/rss")
	feedTwo := storyTestFeed(t, pool, "Feed Two", "https://feed-two.example/rss")
	bodyOne := strings.Repeat("First article body text. ", 40)
	bodyTwo := strings.Repeat("Second article body text. ", 40)
	firstID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:        feedOne,
		Title:         "First batch article",
		URL:           "https://feed-one.example/first",
		ContentText:   bodyOne,
		ExtractedText: "Extracted text must not be appended when content is long.",
		PublishedAt:   time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC),
	})
	secondID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      feedTwo,
		Title:       "Second batch article",
		URL:         "https://feed-two.example/second",
		ContentText: bodyTwo,
		PublishedAt: time.Date(2026, 11, 20, 13, 0, 0, 0, time.UTC),
	})

	embedder := &storyFakeEmbedder{vectors: [][]float32{{1, 0, 0}, {0, 1, 0}}}
	enqueuer := &storyFakeEnqueuer{}
	embedderImpl := NewArticleEmbedder(pool, embedder, enqueuer, "batch-embed")

	if err := embedderImpl.EmbedBatch(ctx, []int64{firstID, secondID}); err != nil {
		t.Fatalf("EmbedBatch: %v", err)
	}

	if embedder.calls != 1 {
		t.Fatalf("embedder calls = %d, want 1", embedder.calls)
	}
	if len(embedder.textCalls) != 1 || len(embedder.textCalls[0]) != 2 {
		t.Fatalf("embedder texts = %#v, want one call with two texts", embedder.textCalls)
	}
	if got, want := embedder.textCalls[0][0], "First batch article\n"+strings.TrimSpace(bodyOne); got != want {
		t.Fatalf("first text = %q, want %q", got, want)
	}
	if got, want := embedder.textCalls[0][1], "Second batch article\n"+strings.TrimSpace(bodyTwo); got != want {
		t.Fatalf("second text = %q, want %q", got, want)
	}

	firstDims, firstVec := storyTestReadEmbedding(t, pool, firstID, "batch-embed")
	if firstDims != 3 {
		t.Fatalf("first dims = %d, want 3", firstDims)
	}
	storyTestAssertVector(t, "first embedding", firstVec, []float32{1, 0, 0})
	secondDims, secondVec := storyTestReadEmbedding(t, pool, secondID, "batch-embed")
	if secondDims != 3 {
		t.Fatalf("second dims = %d, want 3", secondDims)
	}
	storyTestAssertVector(t, "second embedding", secondVec, []float32{0, 1, 0})

	wantKeys := []string{
		fmt.Sprintf("story_cluster:%d", firstID),
		fmt.Sprintf("topic_assign:%d", firstID),
		fmt.Sprintf("story_cluster:%d", secondID),
		fmt.Sprintf("topic_assign:%d", secondID),
	}
	if len(enqueuer.jobs) != len(wantKeys) {
		t.Fatalf("enqueued %d jobs, want %d: %#v", len(enqueuer.jobs), len(wantKeys), enqueuer.jobs)
	}
	for i, wantKey := range wantKeys {
		got := enqueuer.jobs[i]
		if got.DedupeKey != wantKey {
			t.Fatalf("job %d dedupe key = %q, want %q", i, got.DedupeKey, wantKey)
		}
		wantKind := "topic_assign"
		if i%2 == 0 {
			wantKind = "story_cluster"
		}
		if got.Kind != wantKind {
			t.Fatalf("job %d kind = %q, want %q", i, got.Kind, wantKind)
		}
		wantArticle := firstID
		if i >= 2 {
			wantArticle = secondID
		}
		if gotID := storyTestPayloadArticleID(t, got.Payload); gotID != wantArticle {
			t.Fatalf("job %d payload article_id = %d, want %d", i, gotID, wantArticle)
		}
	}
}

func TestFormatEmbeddingInputModelLimits(t *testing.T) {
	longBody := strings.Repeat("word ", 1200)
	nomic := formatEmbeddingInput("emb-nomic-moe", "Headline", longBody, "")
	if n := len([]rune(nomic)); n > 900 {
		t.Fatalf("emb-nomic-moe input length = %d runes, want <= 900", n)
	}
	granite := formatEmbeddingInput("emb-granite", "Headline", longBody, "")
	if n := len([]rune(granite)); n > 900 {
		t.Fatalf("emb-granite input length = %d runes, want <= 900", n)
	}
	qwen := formatEmbeddingInput("emb-qwen3", "Headline", longBody, "")
	if n := len([]rune(qwen)); n > 1600 || n < 1400 {
		t.Fatalf("emb-qwen3 input length = %d runes, want around 1500", n)
	}
}

func TestArticleEmbedderEmbedArchiveBatchNewestFirstAndNoDownstreamJobs(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	feedID := storyTestFeed(t, pool, "Archive Feed", "https://archive.example/rss")
	base := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	insertArticle := func(hoursAfterBase int, title, body string) int64 {
		return storyTestInsertArticle(t, pool, storyTestArticleInput{
			FeedID:      feedID,
			Title:       title,
			URL:         fmt.Sprintf("https://archive.example/%d", hoursAfterBase),
			ContentText: body,
			PublishedAt: base.Add(time.Duration(hoursAfterBase) * time.Hour),
		})
	}

	// Insert in a shuffled order so article ids do not track publication order.
	thirdNewestID := insertArticle(2, "Archive third newest", "third newest body")
	newestID := insertArticle(4, "Archive newest", "newest body")
	oldestID := insertArticle(0, "Archive oldest", "")
	secondNewestID := insertArticle(3, "Archive second newest", "second newest body")
	secondOldestID := insertArticle(1, "Archive second oldest", "second oldest body")

	storyTestInsertEmbedding(t, pool, secondNewestID, "archive-embed", []float32{9, 9})

	embedder := &storyFakeEmbedder{vectors: [][]float32{{0.1, 0.2, 0.3}, {0.4, 0.5, 0.6}}}
	enqueuer := &storyFakeEnqueuer{}
	embedderImpl := NewArticleEmbedder(pool, embedder, enqueuer, "archive-embed")

	count, err := embedderImpl.EmbedArchiveBatch(ctx, 2)
	if err != nil {
		t.Fatalf("EmbedArchiveBatch first call: %v", err)
	}
	if count != 2 {
		t.Fatalf("first call count = %d, want 2", count)
	}
	if embedder.calls != 1 {
		t.Fatalf("embedder calls = %d, want 1", embedder.calls)
	}
	if embedder.model != "archive-embed" {
		t.Fatalf("embedder model = %q, want archive-embed", embedder.model)
	}
	wantFirstTexts := []string{
		"Archive newest\nnewest body",
		"Archive third newest\nthird newest body",
	}
	if len(embedder.textCalls) != 1 || len(embedder.textCalls[0]) != len(wantFirstTexts) {
		t.Fatalf("first embedder texts = %#v, want one call with %d texts", embedder.textCalls, len(wantFirstTexts))
	}
	for i, want := range wantFirstTexts {
		if got := embedder.textCalls[0][i]; got != want {
			t.Fatalf("first call text %d = %q, want %q", i, got, want)
		}
	}

	dims, vec := storyTestReadEmbedding(t, pool, newestID, "archive-embed")
	if dims != 3 {
		t.Fatalf("newest dims = %d, want 3", dims)
	}
	storyTestAssertVector(t, "newest archive embedding", vec, []float32{0.1, 0.2, 0.3})
	dims, vec = storyTestReadEmbedding(t, pool, thirdNewestID, "archive-embed")
	if dims != 3 {
		t.Fatalf("third newest dims = %d, want 3", dims)
	}
	storyTestAssertVector(t, "third newest archive embedding", vec, []float32{0.4, 0.5, 0.6})

	// The pre-existing embedding must be left exactly as it was.
	dims, vec = storyTestReadEmbedding(t, pool, secondNewestID, "archive-embed")
	if dims != 2 {
		t.Fatalf("pre-embedded dims = %d, want 2", dims)
	}
	storyTestAssertVector(t, "pre-existing embedding", vec, []float32{9, 9})

	count, err = embedderImpl.EmbedArchiveBatch(ctx, 10)
	if err != nil {
		t.Fatalf("EmbedArchiveBatch second call: %v", err)
	}
	if count != 2 {
		t.Fatalf("second call count = %d, want 2", count)
	}
	if embedder.calls != 2 {
		t.Fatalf("embedder calls after second call = %d, want 2", embedder.calls)
	}
	wantSecondTexts := []string{
		"Archive second oldest\nsecond oldest body",
		"Archive oldest\n",
	}
	if len(embedder.textCalls) != 2 || len(embedder.textCalls[1]) != len(wantSecondTexts) {
		t.Fatalf("second embedder texts = %#v, want a second call with %d texts", embedder.textCalls, len(wantSecondTexts))
	}
	for i, want := range wantSecondTexts {
		if got := embedder.textCalls[1][i]; got != want {
			t.Fatalf("second call text %d = %q, want %q", i, got, want)
		}
	}
	dims, vec = storyTestReadEmbedding(t, pool, secondOldestID, "archive-embed")
	if dims != 3 {
		t.Fatalf("second oldest dims = %d, want 3", dims)
	}
	storyTestAssertVector(t, "second oldest archive embedding", vec, []float32{0.1, 0.2, 0.3})
	dims, vec = storyTestReadEmbedding(t, pool, oldestID, "archive-embed")
	if dims != 3 {
		t.Fatalf("oldest dims = %d, want 3", dims)
	}
	storyTestAssertVector(t, "oldest archive embedding", vec, []float32{0.4, 0.5, 0.6})

	count, err = embedderImpl.EmbedArchiveBatch(ctx, 10)
	if err != nil {
		t.Fatalf("EmbedArchiveBatch third call: %v", err)
	}
	if count != 0 {
		t.Fatalf("third call count = %d, want 0", count)
	}
	if embedder.calls != 2 {
		t.Fatalf("embedder calls after exhausted batch = %d, want 2", embedder.calls)
	}

	if len(enqueuer.jobs) != 0 {
		t.Fatalf("archive backfill enqueued %d jobs, want 0: %#v", len(enqueuer.jobs), enqueuer.jobs)
	}
	var jobCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&jobCount); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	if jobCount != 0 {
		t.Fatalf("jobs table has %d rows after archive backfill, want 0", jobCount)
	}
}

// archiveSizedFakeEmbedder returns one vector per input text and records the
// size of each batch so tests can prove the default batch size.
type archiveSizedFakeEmbedder struct {
	calls int
	sizes []int
}

func (f *archiveSizedFakeEmbedder) Embed(_ context.Context, _ string, texts []string) ([][]float32, error) {
	f.calls++
	f.sizes = append(f.sizes, len(texts))
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{float32(i), 1}
	}
	return vectors, nil
}

func TestArticleEmbedderEmbedArchiveBatchDefaultsBatchSize(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	feedID := storyTestFeed(t, pool, "Bulk Archive Feed", "https://bulk-archive.example/rss")
	const total = 65
	for i := 0; i < total; i++ {
		storyTestInsertArticle(t, pool, storyTestArticleInput{
			FeedID:      feedID,
			Title:       fmt.Sprintf("Bulk article %02d", i),
			URL:         fmt.Sprintf("https://bulk-archive.example/%d", i),
			ContentText: "bulk body",
			PublishedAt: time.Date(2026, 11, 20, 0, 0, i, 0, time.UTC),
		})
	}

	embedder := &archiveSizedFakeEmbedder{}
	embedderImpl := NewArticleEmbedder(pool, embedder, &storyFakeEnqueuer{}, "bulk-embed")

	count, err := embedderImpl.EmbedArchiveBatch(ctx, 0)
	if err != nil {
		t.Fatalf("EmbedArchiveBatch with default batch size: %v", err)
	}
	if count != 64 {
		t.Fatalf("default batch count = %d, want 64", count)
	}
	if len(embedder.sizes) != 1 || embedder.sizes[0] != 64 {
		t.Fatalf("embedder batch sizes = %v, want [64]", embedder.sizes)
	}

	count, err = embedderImpl.EmbedArchiveBatch(ctx, -1)
	if err != nil {
		t.Fatalf("EmbedArchiveBatch with non-positive batch size: %v", err)
	}
	if count != 1 {
		t.Fatalf("remaining batch count = %d, want 1", count)
	}

	var stored int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM article_embeddings WHERE model = 'bulk-embed'`).Scan(&stored); err != nil {
		t.Fatalf("count bulk embeddings: %v", err)
	}
	if stored != total {
		t.Fatalf("stored embeddings = %d, want %d", stored, total)
	}
}

// TestArticleEmbedderStoresManualEmbeddingWithoutDownstreamJobs proves manual
// read-it-later articles stay in article_embeddings for semantic search while
// never entering story clustering or topic assignment.
func TestArticleEmbedderStoresManualEmbeddingWithoutDownstreamJobs(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	rssFeed := storyTestFeed(t, pool, "RSS Feed", "https://rss.example/rss")
	manualFeed := clusteringTestManualFeed(t, pool)
	publishedAt := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	rssID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      rssFeed,
		Title:       "RSS article",
		URL:         "https://rss.example/article",
		ContentText: "RSS article body.",
		PublishedAt: publishedAt,
	})
	manualID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      manualFeed,
		Title:       "Saved manual article",
		URL:         "https://saved.example/article",
		ContentText: "Manual article body.",
		PublishedAt: publishedAt,
	})

	embedder := &storyFakeEmbedder{vectors: [][]float32{{1, 0}, {0, 1}}}
	enqueuer := &storyFakeEnqueuer{}
	embedderImpl := NewArticleEmbedder(pool, embedder, enqueuer, "manual-embed")

	if err := embedderImpl.EmbedBatch(ctx, []int64{rssID, manualID}); err != nil {
		t.Fatalf("EmbedBatch: %v", err)
	}

	dims, vec := storyTestReadEmbedding(t, pool, rssID, "manual-embed")
	if dims != 2 {
		t.Fatalf("RSS dims = %d, want 2", dims)
	}
	storyTestAssertVector(t, "RSS embedding", vec, []float32{1, 0})
	dims, vec = storyTestReadEmbedding(t, pool, manualID, "manual-embed")
	if dims != 2 {
		t.Fatalf("manual dims = %d, want 2", dims)
	}
	storyTestAssertVector(t, "manual embedding", vec, []float32{0, 1})

	wantKeys := []string{
		fmt.Sprintf("story_cluster:%d", rssID),
		fmt.Sprintf("topic_assign:%d", rssID),
	}
	wantKinds := []string{"story_cluster", "topic_assign"}
	if len(enqueuer.jobs) != len(wantKeys) {
		t.Fatalf("enqueued %d jobs, want only RSS jobs %v: %#v",
			len(enqueuer.jobs), wantKeys, enqueuer.jobs)
	}
	for i, wantKey := range wantKeys {
		got := enqueuer.jobs[i]
		if got.Kind != wantKinds[i] {
			t.Fatalf("job %d kind = %q, want %q", i, got.Kind, wantKinds[i])
		}
		if got.DedupeKey != wantKey {
			t.Fatalf("job %d dedupe key = %q, want %q", i, got.DedupeKey, wantKey)
		}
		if gotID := storyTestPayloadArticleID(t, got.Payload); gotID != rssID {
			t.Fatalf("job %d payload article_id = %d, want RSS article %d", i, gotID, rssID)
		}
	}
}
