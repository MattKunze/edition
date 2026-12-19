package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

// fixedEmbedder returns a deterministic vector per input text.
type fixedEmbedder struct {
	vectors  map[string][]float32
	calls    int
	lastText []string
	err      error
}

func (e *fixedEmbedder) Embed(_ context.Context, _ string, texts []string) ([][]float32, error) {
	e.calls++
	e.lastText = append([]string(nil), texts...)
	if e.err != nil {
		return nil, e.err
	}
	out := make([][]float32, len(texts))
	for i, text := range texts {
		out[i] = e.vectors[text]
	}
	return out, nil
}

func searchHitIDs(resp *model.SearchResponse) []int64 {
	ids := make([]int64, 0, len(resp.Items))
	for _, hit := range resp.Items {
		ids = append(ids, hit.Article.ID)
	}
	return ids
}

func requireSearchIDs(t *testing.T, resp *model.SearchResponse, want ...int64) {
	t.Helper()
	got := searchHitIDs(resp)
	if len(got) != len(want) {
		t.Fatalf("search hit IDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("search hit IDs = %v, want %v", got, want)
		}
	}
}

func TestSearchValidationDefaultsAndFTSScope(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	svc := service.NewSearchService(d, nil, "embed-model", service.NewStreamService(d))

	invalid := []model.SearchQuery{
		{Query: "   "},
		{Query: "sqlite", Mode: "magic"},
		{Query: "sqlite", Scope: "magic"},
		{Query: "sqlite", Scope: "topic"},
		{Query: "sqlite", Scope: "feed"},
		{Query: "sqlite", Filter: "read"},
		{Query: "sqlite", Limit: -1},
	}
	for _, q := range invalid {
		if _, err := svc.Search(ctx, q); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("Search(%+v) error = %v, want ErrInvalidInput", q, err)
		}
	}
	if _, err := svc.Search(ctx, model.SearchQuery{Query: "sqlite", Mode: "semantic"}); !errors.Is(err, service.ErrUnavailable) {
		t.Fatalf("semantic search without embedder error = %v, want ErrUnavailable", err)
	}

	feedID := seedFeed(t, d, "Feed One")
	otherFeed := seedFeed(t, d, "Feed Two")
	topicID := seedTopic(t, d, "databases", "Databases")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	older := seedArticle(t, d, feedID, articleSpec{
		Title: "SQLite guide", ContentText: "sqlite wal tuning", PublishedAt: now.Add(-48 * time.Hour),
	})
	newer := seedArticle(t, d, feedID, articleSpec{
		Title: "Advanced SQLite", ContentText: "sqlite sqlite sqlite internals", PublishedAt: now.Add(-24 * time.Hour),
	})
	readArticle := seedArticle(t, d, feedID, articleSpec{
		Title: "SQLite read item", ContentText: "sqlite", PublishedAt: now.Add(-12 * time.Hour), IsRead: true,
	})
	savedAt := now.Add(-2 * time.Hour)
	saved := seedArticle(t, d, otherFeed, articleSpec{
		Title: "Saved sqlite", ContentText: "sqlite bookmark body", PublishedAt: now, IsSaved: true, SavedAt: &savedAt,
	})
	clustered := seedArticle(t, d, feedID, articleSpec{
		Title: "Clustered sqlite", ContentText: "sqlite cluster member", PublishedAt: now.Add(-1 * time.Hour),
	})
	seedCluster(t, d, "SQLite cluster", now, clustered)
	var manualFeedID int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&manualFeedID); err != nil {
		t.Fatalf("load manual feed: %v", err)
	}
	manualSaved := seedArticle(t, d, manualFeedID, articleSpec{
		Title: "Manual sqlite bookmark", ContentText: "sqlite saved link", PublishedAt: now.Add(-30 * time.Minute), IsSaved: true, SavedAt: &savedAt,
	})
	addArticleTopic(t, d, older, topicID, 0.9)
	addArticleTopic(t, d, clustered, topicID, 0.85)
	execSeed(t, d, `UPDATE articles SET source_meta = ? WHERE id = ?`,
		`{"note":"remember this","tags":["db"]}`, saved)

	// Hybrid falls back to FTS when semantic search is unavailable.
	// Archive search (scope=all) includes clustered articles and saved bookmarks.
	resp, err := svc.Search(ctx, model.SearchQuery{Query: "sqlite"})
	if err != nil {
		t.Fatalf("hybrid fallback search: %v", err)
	}
	if resp.Mode != "hybrid" || resp.EffectiveMode != "fts" || resp.Scope != "all" || resp.Filter != "all" || resp.SemanticAvailable {
		t.Fatalf("fallback response metadata = %+v", resp)
	}
	if got := searchHitIDs(resp); len(got) != 6 || got[0] != newer {
		t.Fatalf("search hit IDs = %v, want %d first and 5 more hits", got, newer)
	}
	requireSet := func(resp *model.SearchResponse, want ...int64) {
		t.Helper()
		got := searchHitIDs(resp)
		if len(got) != len(want) {
			t.Fatalf("search hit IDs = %v, want set %v", got, want)
		}
		for _, id := range want {
			found := false
			for _, gotID := range got {
				if gotID == id {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("search hit IDs = %v, want set %v", got, want)
			}
		}
	}
	requireSet(resp, newer, older, saved, readArticle, clustered, manualSaved)

	// Unread filter drops read rows while keeping unread clustered and saved rows.
	resp, err = svc.Search(ctx, model.SearchQuery{Query: "sqlite", Filter: "unread"})
	if err != nil {
		t.Fatalf("unread search: %v", err)
	}
	if got := searchHitIDs(resp); len(got) != 5 || got[0] != newer {
		t.Fatalf("unread search hit IDs = %v, want %d first and 4 more hits", got, newer)
	}
	requireSet(resp, newer, saved, older, clustered, manualSaved)

	// Feed scope includes read and clustered rows in that feed.
	resp, err = svc.Search(ctx, model.SearchQuery{Query: "sqlite", Scope: "feed", ScopeID: feedID, Filter: "all"})
	if err != nil {
		t.Fatalf("feed search: %v", err)
	}
	if got := searchHitIDs(resp); len(got) != 4 || got[0] != newer {
		t.Fatalf("feed search hit IDs = %v, want %d first and 3 more hits", got, newer)
	}
	requireSet(resp, newer, readArticle, older, clustered)
	if resp.ScopeID != feedID {
		t.Fatalf("scope id = %d, want %d", resp.ScopeID, feedID)
	}

	// Saved scope returns both starred feed articles and manual bookmarks,
	// hydrating note and snippet.
	resp, err = svc.Search(ctx, model.SearchQuery{Query: "sqlite", Scope: "saved"})
	if err != nil {
		t.Fatalf("saved search: %v", err)
	}
	requireSet(resp, saved, manualSaved)
	var savedHit *model.SearchHit
	for i := range resp.Items {
		if resp.Items[i].Article.ID == saved {
			savedHit = &resp.Items[i]
			break
		}
	}
	if savedHit == nil {
		t.Fatalf("saved article %d not found in saved search", saved)
	}
	if savedHit.Article.Note != "remember this" || savedHit.Article.Snippet == "" || savedHit.Article.FeedTitle != "Feed Two" {
		t.Fatalf("saved hit hydration = %+v", savedHit.Article)
	}
	if savedHit.Article.FeedKind == "" || len(savedHit.Article.Topics) != 0 {
		t.Fatalf("saved hit feed kind/topics = %+v", savedHit.Article)
	}

	// Topic scope includes clustered articles assigned to the topic and hydrates badges.
	resp, err = svc.Search(ctx, model.SearchQuery{Query: "sqlite", Scope: "topic", ScopeID: topicID})
	if err != nil {
		t.Fatalf("topic search: %v", err)
	}
	requireSet(resp, older, clustered)
	if len(resp.Items[0].Article.Topics) != 1 || resp.Items[0].Article.Topics[0].ID != topicID {
		t.Fatalf("topic badge hydration = %+v", resp.Items[0].Article.Topics)
	}

	// Punctuation-only queries return an empty but non-nil result.
	resp, err = svc.Search(ctx, model.SearchQuery{Query: "!!!"})
	if err != nil {
		t.Fatalf("punctuation search: %v", err)
	}
	if resp.Items == nil || len(resp.Items) != 0 {
		t.Fatalf("punctuation items = %#v, want non-nil empty", resp.Items)
	}

	// Limit is honored and clamped above 100.
	resp, err = svc.Search(ctx, model.SearchQuery{Query: "sqlite", Limit: 2})
	if err != nil {
		t.Fatalf("limited search: %v", err)
	}
	if len(resp.Items) != 2 {
		t.Fatalf("limited search items = %d, want 2", len(resp.Items))
	}
	resp, err = svc.Search(ctx, model.SearchQuery{Query: "sqlite", Limit: 250})
	if err != nil {
		t.Fatalf("clamped search: %v", err)
	}
	if len(resp.Items) != 6 {
		t.Fatalf("clamped search items = %d, want 6", len(resp.Items))
	}
}

func TestSearchSemanticAndHybridRRF(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	feedID := seedFeed(t, d, "Vectors")
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	both := seedArticle(t, d, feedID, articleSpec{Title: "Rust ownership", ContentText: "rust memory safety", PublishedAt: now})
	semanticOnly := seedArticle(t, d, feedID, articleSpec{Title: "Borrow checker", ContentText: "lifetimes and references", PublishedAt: now.Add(-time.Hour)})
	ftsOnly := seedArticle(t, d, feedID, articleSpec{Title: "Rust news", ContentText: "release notes", PublishedAt: now.Add(-2 * time.Hour)})
	low := seedArticle(t, d, feedID, articleSpec{Title: "Gardening", ContentText: "tomatoes", PublishedAt: now})

	modelName := "embed-model"
	mustEmbed := func(id int64, vec []float32) {
		t.Helper()
		if err := db.UpsertArticleEmbedding(ctx, d, id, modelName, vec); err != nil {
			t.Fatalf("upsert embedding %d: %v", id, err)
		}
	}
	mustEmbed(both, []float32{1, 0})
	mustEmbed(semanticOnly, []float32{0.9, 0.1})
	mustEmbed(ftsOnly, []float32{0, 1})
	mustEmbed(low, []float32{0, 1})

	embedder := &fixedEmbedder{vectors: map[string][]float32{"rust": {1, 0}}}
	svc := service.NewSearchService(d, embedder, modelName, nil)

	if _, err := svc.Search(ctx, model.SearchQuery{Query: "rust", Mode: "bogus"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("invalid mode error = %v", err)
	}

	semResp, err := svc.Search(ctx, model.SearchQuery{Query: "rust", Mode: "semantic"})
	if err != nil {
		t.Fatalf("semantic search: %v", err)
	}
	if !semResp.SemanticAvailable || semResp.EffectiveMode != "semantic" {
		t.Fatalf("semantic metadata = %+v", semResp)
	}
	if embedder.calls == 0 || len(embedder.lastText) != 1 || embedder.lastText[0] != "rust" {
		t.Fatalf("embedder calls = %d text = %v", embedder.calls, embedder.lastText)
	}
	requireSearchIDs(t, semResp, both, semanticOnly)
	for _, hit := range semResp.Items {
		if hit.MatchType != "semantic" || hit.Similarity == nil {
			t.Fatalf("semantic hit = %+v, want match_type semantic and similarity", hit)
		}
	}
	if math.Abs(*semResp.Items[0].Similarity-1.0) > 1e-6 {
		t.Fatalf("top similarity = %v, want 1", *semResp.Items[0].Similarity)
	}
	if semResp.Items[1].Similarity == nil || *semResp.Items[1].Similarity >= 1.0 {
		t.Fatalf("second similarity = %v, want below 1", semResp.Items[1].Similarity)
	}

	// Hybrid fuses "both" (matched by FTS and semantic), semantic-only, and fts-only.
	hybResp, err := svc.Search(ctx, model.SearchQuery{Query: "rust", Mode: "hybrid"})
	if err != nil {
		t.Fatalf("hybrid search: %v", err)
	}
	if hybResp.EffectiveMode != "hybrid" || !hybResp.SemanticAvailable {
		t.Fatalf("hybrid metadata = %+v", hybResp)
	}
	requireSearchIDs(t, hybResp, both, semanticOnly, ftsOnly)
	if hybResp.Items[0].MatchType != "both" || hybResp.Items[0].Similarity == nil {
		t.Fatalf("top hybrid hit = %+v, want both with similarity", hybResp.Items[0])
	}
	if hybResp.Items[1].MatchType != "semantic" || hybResp.Items[1].Similarity == nil {
		t.Fatalf("second hybrid hit = %+v, want semantic with similarity", hybResp.Items[1])
	}
	if hybResp.Items[2].MatchType != "fts" || hybResp.Items[2].Similarity != nil {
		t.Fatalf("third hybrid hit = %+v, want fts without similarity", hybResp.Items[2])
	}
	// RRF score for the "both" article must be the sum of its two leg ranks.
	wantBoth := 1.0/61.0 + 1.0/61.0
	if math.Abs(hybResp.Items[0].Score-wantBoth) > 1e-9 {
		t.Fatalf("both RRF score = %v, want %v", hybResp.Items[0].Score, wantBoth)
	}
	if !(hybResp.Items[0].Score > hybResp.Items[1].Score && hybResp.Items[1].Score >= hybResp.Items[2].Score) {
		t.Fatalf("hybrid scores not descending: %+v", hybResp.Items)
	}

	// FTS-only mode returns match_type fts and no similarity.
	ftsResp, err := svc.Search(ctx, model.SearchQuery{Query: "rust", Mode: "fts"})
	if err != nil {
		t.Fatalf("fts search: %v", err)
	}
	if ftsResp.EffectiveMode != "fts" || ftsResp.SemanticAvailable != true {
		t.Fatalf("fts metadata = %+v", ftsResp)
	}
	requireSearchIDs(t, ftsResp, both, ftsOnly)
	for _, hit := range ftsResp.Items {
		if hit.MatchType != "fts" || hit.Similarity != nil {
			t.Fatalf("fts hit = %+v, want fts without similarity", hit)
		}
	}

	// Semantic scope filtering keeps only in-scope matches and preserves similarity.
	topicsID := seedTopic(t, d, "systems", "Systems")
	addArticleTopic(t, d, semanticOnly, topicsID, 0.8)
	scoped, err := svc.Search(ctx, model.SearchQuery{Query: "rust", Mode: "semantic", Scope: "topic", ScopeID: topicsID})
	if err != nil {
		t.Fatalf("scoped semantic search: %v", err)
	}
	requireSearchIDs(t, scoped, semanticOnly)
	if scoped.Items[0].Similarity == nil || *scoped.Items[0].Similarity <= 0 {
		t.Fatalf("scoped similarity = %v", scoped.Items[0].Similarity)
	}

	// Embedder errors propagate.
	embedder.err = errors.New("embed boom")
	if _, err := svc.Search(ctx, model.SearchQuery{Query: "rust", Mode: "semantic"}); err == nil {
		t.Fatal("semantic search with embedder error succeeded, want error")
	}
	embedder.err = nil
}

func TestSavedTagsAndCLIVia(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	saved := service.NewSavedService(d, nil, nil, service.NewStreamService(d), false)

	res, err := saved.SaveURL(ctx, service.SaveURLInput{
		URL:         "https://tags.example/article",
		Title:       "Tagged",
		Tags:        []string{"  rust ", "go", "rust", "", " go "},
		SavedVia:    "cli",
		ContentHTML: "<html><body><article><p>hello tags</p></article></body></html>",
	})
	if err != nil {
		t.Fatalf("save with tags and cli via: %v", err)
	}
	var meta model.SavedMeta
	if err := json.Unmarshal(res.Article.SourceMeta, &meta); err != nil {
		t.Fatalf("decode saved meta: %v", err)
	}
	if meta.SavedVia != "cli" {
		t.Fatalf("saved_via = %q, want cli", meta.SavedVia)
	}
	if len(meta.Tags) != 2 || meta.Tags[0] != "rust" || meta.Tags[1] != "go" {
		t.Fatalf("tags = %v, want [rust go]", meta.Tags)
	}

	if _, err := saved.SaveURL(ctx, service.SaveURLInput{
		URL: "https://tags.example/bad", SavedVia: "carrier-pigeon",
	}); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("invalid saved_via error = %v, want ErrInvalidInput", err)
	}
}
