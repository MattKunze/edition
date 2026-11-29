package clustering

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

type storyFakeGenerator struct {
	calls        int
	model        string
	instructions string
	input        string
	headline     string
	overviewMD   string
	err          error
}

// storyPromptResolver is a hand-written model.PromptResolver fake shared by
// the clustering prompt tests.
type storyPromptResolver struct {
	prompts map[string]string
	err     error
	calls   []string
}

func (r *storyPromptResolver) ResolvePrompt(_ context.Context, key string) (string, error) {
	r.calls = append(r.calls, key)
	if r.err != nil {
		return "", r.err
	}
	prompt, ok := r.prompts[key]
	if !ok {
		return "", fmt.Errorf("unexpected prompt key %q", key)
	}
	return prompt, nil
}

func (g *storyFakeGenerator) GenerateJSON(_ context.Context, modelName, instructions, input string, out any) error {
	g.calls++
	g.model = modelName
	g.instructions = instructions
	g.input = input
	if g.err != nil {
		return g.err
	}
	payload, err := json.Marshal(struct {
		Headline   string `json:"headline"`
		OverviewMD string `json:"overview_md"`
	}{
		Headline:   g.headline,
		OverviewMD: g.overviewMD,
	})
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, out)
}

type storyTestOverviewRow struct {
	Headline             string
	OverviewMD           string
	OverviewHTML         string
	OverviewArticleCount int
	OverviewUpdatedAt    *time.Time
	UpdatedAt            time.Time
}

func storyTestLoadOverview(t *testing.T, pool *db.DB, clusterID int64) storyTestOverviewRow {
	t.Helper()
	var row storyTestOverviewRow
	if err := pool.QueryRow(context.Background(), `
		SELECT headline,
			COALESCE(overview_md, ''),
			COALESCE(overview_html, ''),
			overview_article_count,
			overview_updated_at,
			updated_at
		FROM story_clusters
		WHERE id = ?`, clusterID).Scan(
		&row.Headline,
		&row.OverviewMD,
		&row.OverviewHTML,
		&row.OverviewArticleCount,
		db.ScanNullTime(&row.OverviewUpdatedAt),
		db.ScanTime(&row.UpdatedAt),
	); err != nil {
		t.Fatalf("load overview for cluster %d: %v", clusterID, err)
	}
	return row
}

func TestOverviewGeneratorSanitizesAndPersists(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	firstPublished := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	secondPublished := firstPublished.Add(2 * time.Hour)

	feedAlpha := storyTestFeed(t, pool, "Alpha News", "https://alpha.example/rss")
	feedBeta := storyTestFeed(t, pool, "Beta Wire", "https://beta.example/rss")
	alphaID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:        feedAlpha,
		Title:         "Alpha: rocket launch set",
		URL:           "https://alpha.example/rocket",
		ExtractedText: "Extracted alpha detail about the launch.",
		PublishedAt:   firstPublished,
	})
	betaContent := strings.Repeat("Beta reports the launch in detail. ", 100)
	betaID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      feedBeta,
		Title:       "Beta: rocket launch confirmed",
		URL:         "https://beta.example/rocket",
		ContentText: betaContent,
		PublishedAt: secondPublished,
	})
	clusterID := storyTestInsertCluster(t, pool, "Old headline", 2, firstPublished, secondPublished)
	storyTestAttachClusterArticle(t, pool, clusterID, alphaID, 1.0)
	storyTestAttachClusterArticle(t, pool, clusterID, betaID, 0.9)

	longHeadline := strings.Repeat("Long headline ", 10)
	overviewMD := "## What happened\n\n" +
		"The [Alpha report](https://alpha.example/rocket) and the [Beta wire](https://beta.example/rocket) agree on the launch.\n\n" +
		"<script>alert('bad')</script>\n\n" +
		"Coverage differs in emphasis."
	generator := &storyFakeGenerator{headline: longHeadline, overviewMD: overviewMD}
	overviewer := NewOverviewGenerator(pool, generator, "test-llm", nil)

	started := time.Now().Add(-time.Minute)
	if err := overviewer.GenerateOverview(ctx, clusterID); err != nil {
		t.Fatalf("GenerateOverview: %v", err)
	}
	if generator.calls != 1 {
		t.Fatalf("generator calls = %d, want 1", generator.calls)
	}
	if generator.model != "test-llm" {
		t.Fatalf("generator model = %q, want test-llm", generator.model)
	}
	for _, want := range []string{"neutral", "actual story", "concrete facts", "not meta-commentary", "hype"} {
		if !strings.Contains(strings.ToLower(generator.instructions), want) {
			t.Fatalf("instructions missing %q: %q", want, generator.instructions)
		}
	}
	alphaIndex := strings.Index(generator.input, "Alpha News")
	betaIndex := strings.Index(generator.input, "Beta Wire")
	if alphaIndex < 0 || betaIndex < 0 || alphaIndex > betaIndex {
		t.Fatalf("input does not list sources in published order: %q", generator.input)
	}
	wantBetaExcerpt := string([]rune(strings.TrimSpace(betaContent))[:1500])
	for _, want := range []string{
		"Alpha News",
		firstPublished.Format(time.RFC3339),
		"Alpha: rocket launch set",
		"https://alpha.example/rocket",
		"Extracted alpha detail about the launch.",
		"Beta Wire",
		secondPublished.Format(time.RFC3339),
		"Beta: rocket launch confirmed",
		wantBetaExcerpt,
	} {
		if !strings.Contains(generator.input, want) {
			t.Fatalf("input missing %q: %q", want, generator.input)
		}
	}

	row := storyTestLoadOverview(t, pool, clusterID)
	wantHeadlineRunes := []rune(strings.TrimSpace(longHeadline))
	if len(wantHeadlineRunes) > 90 {
		wantHeadlineRunes = wantHeadlineRunes[:90]
	}
	if row.Headline != string(wantHeadlineRunes) {
		t.Fatalf("headline = %q, want %q", row.Headline, string(wantHeadlineRunes))
	}
	if row.OverviewMD != overviewMD {
		t.Fatalf("overview_md = %q, want %q", row.OverviewMD, overviewMD)
	}
	if !strings.Contains(row.OverviewHTML, `<a href="https://alpha.example/rocket"`) {
		t.Fatalf("overview_html missing alpha link: %q", row.OverviewHTML)
	}
	if !strings.Contains(row.OverviewHTML, `<a href="https://beta.example/rocket"`) {
		t.Fatalf("overview_html missing beta link: %q", row.OverviewHTML)
	}
	if !strings.Contains(row.OverviewHTML, `target="_blank"`) {
		t.Fatalf("overview_html links missing target=_blank: %q", row.OverviewHTML)
	}
	if !strings.Contains(row.OverviewHTML, `noopener`) {
		t.Fatalf("overview_html links missing noopener: %q", row.OverviewHTML)
	}
	if strings.Contains(row.OverviewHTML, "<script") || strings.Contains(row.OverviewHTML, "alert(") {
		t.Fatalf("overview_html retained script content: %q", row.OverviewHTML)
	}
	if !strings.Contains(row.OverviewHTML, "Alpha report") {
		t.Fatalf("overview_html missing cited source name: %q", row.OverviewHTML)
	}
	if row.OverviewArticleCount != 2 {
		t.Fatalf("overview_article_count = %d, want 2", row.OverviewArticleCount)
	}
	if row.OverviewUpdatedAt == nil || row.OverviewUpdatedAt.Before(started) {
		t.Fatalf("overview_updated_at = %v, want a fresh timestamp", row.OverviewUpdatedAt)
	}
	if row.UpdatedAt.Before(started) {
		t.Fatalf("updated_at = %v, want a fresh timestamp", row.UpdatedAt)
	}
}

func TestOverviewGeneratorMalformedJSONLeavesExistingUntouched(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	firstPublished := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	secondPublished := firstPublished.Add(time.Hour)

	feedAlpha := storyTestFeed(t, pool, "Alpha News", "https://alpha.example/rss")
	feedBeta := storyTestFeed(t, pool, "Beta Wire", "https://beta.example/rss")
	alphaID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      feedAlpha,
		Title:       "Alpha article",
		URL:         "https://alpha.example/article",
		ContentText: "Alpha content.",
		PublishedAt: firstPublished,
	})
	betaID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      feedBeta,
		Title:       "Beta article",
		URL:         "https://beta.example/article",
		ContentText: "Beta content.",
		PublishedAt: secondPublished,
	})
	clusterID := storyTestInsertCluster(t, pool, "Seed headline", 2, firstPublished, secondPublished)
	storyTestAttachClusterArticle(t, pool, clusterID, alphaID, 1.0)
	storyTestAttachClusterArticle(t, pool, clusterID, betaID, 0.9)

	existingOverviewAt := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `
		UPDATE story_clusters
		SET headline = ?, overview_md = ?, overview_html = ?,
			overview_article_count = 1, overview_updated_at = ?
		WHERE id = ?`,
		"Existing headline", "Existing overview", "<p>Existing</p>",
		db.FormatTime(existingOverviewAt), clusterID); err != nil {
		t.Fatalf("seed existing overview: %v", err)
	}
	before := storyTestLoadOverview(t, pool, clusterID)

	generator := &storyFakeGenerator{err: errors.New("malformed JSON: unexpected end of input")}
	overviewer := NewOverviewGenerator(pool, generator, "test-llm", nil)
	if err := overviewer.GenerateOverview(ctx, clusterID); err == nil {
		t.Fatal("GenerateOverview succeeded with a malformed JSON error, want failure")
	}
	if generator.calls != 1 {
		t.Fatalf("generator calls = %d, want 1", generator.calls)
	}
	afterFailure := storyTestLoadOverview(t, pool, clusterID)
	storyTestAssertOverviewUnchanged(t, before, afterFailure)

	emptyHeadline := &storyFakeGenerator{headline: "   ", overviewMD: "Body text"}
	if err := NewOverviewGenerator(pool, emptyHeadline, "test-llm", nil).GenerateOverview(ctx, clusterID); err == nil {
		t.Fatal("GenerateOverview succeeded with an empty headline, want failure")
	}
	afterEmptyHeadline := storyTestLoadOverview(t, pool, clusterID)
	storyTestAssertOverviewUnchanged(t, before, afterEmptyHeadline)

	emptyOverview := &storyFakeGenerator{headline: "Valid headline", overviewMD: "   "}
	if err := NewOverviewGenerator(pool, emptyOverview, "test-llm", nil).GenerateOverview(ctx, clusterID); err == nil {
		t.Fatal("GenerateOverview succeeded with an empty overview, want failure")
	}
	afterEmptyOverview := storyTestLoadOverview(t, pool, clusterID)
	storyTestAssertOverviewUnchanged(t, before, afterEmptyOverview)
}

func storyTestAssertOverviewUnchanged(t *testing.T, before, after storyTestOverviewRow) {
	t.Helper()
	if after.Headline != before.Headline {
		t.Fatalf("headline changed after error: got %q, want %q", after.Headline, before.Headline)
	}
	if after.OverviewMD != before.OverviewMD {
		t.Fatalf("overview_md changed after error: got %q, want %q", after.OverviewMD, before.OverviewMD)
	}
	if after.OverviewHTML != before.OverviewHTML {
		t.Fatalf("overview_html changed after error: got %q, want %q", after.OverviewHTML, before.OverviewHTML)
	}
	if after.OverviewArticleCount != before.OverviewArticleCount {
		t.Fatalf("overview_article_count changed after error: got %d, want %d",
			after.OverviewArticleCount, before.OverviewArticleCount)
	}
	if before.OverviewUpdatedAt == nil || after.OverviewUpdatedAt == nil {
		t.Fatalf("overview_updated_at is nil: before=%v after=%v", before.OverviewUpdatedAt, after.OverviewUpdatedAt)
	}
	if !after.OverviewUpdatedAt.Equal(*before.OverviewUpdatedAt) {
		t.Fatalf("overview_updated_at changed after error: got %v, want %v",
			after.OverviewUpdatedAt, before.OverviewUpdatedAt)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("updated_at changed after error: got %v, want %v", after.UpdatedAt, before.UpdatedAt)
	}
}

func TestStoryOverviewPromptTellsStoryAndUsesHydratedExcerpt(t *testing.T) {
	if strings.Contains(storyOverviewInstructions, "How coverage differs") {
		t.Fatalf("storyOverviewInstructions still pushes 'How coverage differs' boilerplate")
	}
	lower := strings.ToLower(storyOverviewInstructions)
	if !strings.Contains(lower, "tell the story") {
		t.Fatalf("storyOverviewInstructions should emphasize telling the story: %q", storyOverviewInstructions)
	}

	got := storyPreferredExcerpt("Short linkblog blurb.", "Full hydrated technical reporting with concrete details.", 500)
	if !strings.Contains(got, "Full hydrated technical reporting") {
		t.Fatalf("storyPreferredExcerpt = %q, want hydrated text supplemented for short blurb", got)
	}
}

func storyTestSeedSingleCluster(t *testing.T, pool *db.DB) int64 {
	t.Helper()
	published := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	feedID := storyTestFeed(t, pool, "Alpha News", "https://alpha.example/rss")
	articleID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      feedID,
		Title:       "Alpha article",
		URL:         "https://alpha.example/article",
		ContentText: "Alpha content.",
		PublishedAt: published,
	})
	clusterID := storyTestInsertCluster(t, pool, "Seed headline", 1, published, published)
	storyTestAttachClusterArticle(t, pool, clusterID, articleID, 1.0)
	return clusterID
}

func TestOverviewGeneratorUsesResolvedPrompt(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	clusterID := storyTestSeedSingleCluster(t, pool)

	const custom = "CUSTOM OVERVIEW INSTRUCTIONS: answer in exactly nine words."
	resolver := &storyPromptResolver{prompts: map[string]string{
		model.PromptStoryOverview: custom,
	}}
	generator := &storyFakeGenerator{headline: "Resolved headline", overviewMD: "Resolved body."}
	overviewer := NewOverviewGenerator(pool, generator, "test-llm", nil).WithPromptResolver(resolver)

	if err := overviewer.GenerateOverview(ctx, clusterID); err != nil {
		t.Fatalf("GenerateOverview: %v", err)
	}
	if generator.instructions != custom {
		t.Fatalf("instructions = %q, want the resolved custom prompt", generator.instructions)
	}
	if len(resolver.calls) != 1 || resolver.calls[0] != model.PromptStoryOverview {
		t.Fatalf("resolver calls = %v, want [%s]", resolver.calls, model.PromptStoryOverview)
	}
}

func TestOverviewGeneratorResolverErrorFails(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	clusterID := storyTestSeedSingleCluster(t, pool)

	resolver := &storyPromptResolver{err: errors.New("database unavailable")}
	generator := &storyFakeGenerator{headline: "Headline", overviewMD: "Body"}
	overviewer := NewOverviewGenerator(pool, generator, "test-llm", nil).WithPromptResolver(resolver)

	if err := overviewer.GenerateOverview(ctx, clusterID); err == nil {
		t.Fatal("GenerateOverview succeeded with a failing prompt resolver, want an error")
	}
	if generator.calls != 0 {
		t.Fatalf("generator calls = %d, want 0 after a resolver error", generator.calls)
	}
}
