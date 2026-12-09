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
	"github.com/obra/edition/internal/model"
)

var socialTestPostSeq atomic.Uint64

func socialTestSeedAccount(t *testing.T, pool *db.DB, handle, displayName string, followed, muted bool) int64 {
	t.Helper()
	seq := socialTestPostSeq.Add(1)
	var id int64
	err := pool.WriteQueryRow(context.Background(), `
		INSERT INTO social_accounts (platform, remote_id, handle, display_name, is_followed, muted)
		VALUES ('bluesky', ?, ?, ?, ?, ?)
		RETURNING id`,
		fmt.Sprintf("did:plc:%s-%d", handle, seq),
		handle,
		displayName,
		boolToInt(followed),
		boolToInt(muted),
	).Scan(&id)
	if err != nil {
		t.Fatalf("seed social account %q: %v", handle, err)
	}
	return id
}

type socialTestPostInput struct {
	AuthorID          int64
	Text              string
	QuotedText        string
	IsReply           bool
	ReplyRootRemoteID string
	PostedAt          time.Time
}

func socialTestSeedPost(t *testing.T, pool *db.DB, in socialTestPostInput) (int64, string) {
	t.Helper()
	seq := socialTestPostSeq.Add(1)
	remoteID := fmt.Sprintf("at://did:plc:post/app.bsky.feed.post/%d", seq)
	postedAt := in.PostedAt
	if postedAt.IsZero() {
		postedAt = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	}
	var id int64
	err := pool.WriteQueryRow(context.Background(), `
		INSERT INTO social_posts (
			platform, remote_id, author_id, post_url, text, quoted_text,
			reply_root_remote_id, is_reply, posted_at
		) VALUES ('bluesky', ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`,
		remoteID,
		in.AuthorID,
		fmt.Sprintf("https://bsky.app/profile/user/post/%d", seq),
		in.Text,
		in.QuotedText,
		in.ReplyRootRemoteID,
		boolToInt(in.IsReply),
		db.FormatTime(postedAt),
	).Scan(&id)
	if err != nil {
		t.Fatalf("seed social post: %v", err)
	}
	return id, remoteID
}

func socialTestSeedEmbedding(t *testing.T, pool *db.DB, postID int64, modelName string, vec []float32) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO social_post_embeddings (social_post_id, model, dims, vector, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		postID, modelName, len(vec), db.EncodeVector(vec), db.Now(),
	); err != nil {
		t.Fatalf("seed social post embedding %d: %v", postID, err)
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestSocialClustererEmbedPostNoiseRejection(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	followedID := socialTestSeedAccount(t, pool, "alice.bsky.social", "Alice", true, false)
	unfollowedID := socialTestSeedAccount(t, pool, "stranger.bsky.social", "Stranger", false, false)
	mutedID := socialTestSeedAccount(t, pool, "muted.bsky.social", "Muted", true, true)

	// Root posts for reply filtering tests.
	_, strangerRoot := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: unfollowedID,
		Text:     "Stranger root post that has plenty of characters for a reply root.",
	})
	_, mutedRoot := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: mutedID,
		Text:     "Muted root post that has plenty of characters for a reply root.",
	})

	longText := "This is a substantive social media commentary post with plenty of detail and analysis."
	cases := []struct {
		name string
		in   socialTestPostInput
	}{
		{
			name: "short text after URL stripping",
			in: socialTestPostInput{
				AuthorID: followedID,
				Text:     "Great read https://example.com/very/long/path/that/exceeds/fifty/characters/easily",
			},
		},
		{
			name: "unfollowed author",
			in: socialTestPostInput{
				AuthorID: unfollowedID,
				Text:     longText,
			},
		},
		{
			name: "muted followed author",
			in: socialTestPostInput{
				AuthorID: mutedID,
				Text:     longText,
			},
		},
		{
			name: "reply with empty root",
			in: socialTestPostInput{
				AuthorID: followedID,
				Text:     longText,
				IsReply:  true,
			},
		},
		{
			name: "reply to missing root",
			in: socialTestPostInput{
				AuthorID:          followedID,
				Text:              longText,
				IsReply:           true,
				ReplyRootRemoteID: "at://did:plc:missing/app.bsky.feed.post/999",
			},
		},
		{
			name: "reply to unfollowed stranger",
			in: socialTestPostInput{
				AuthorID:          followedID,
				Text:              longText,
				IsReply:           true,
				ReplyRootRemoteID: strangerRoot,
			},
		},
		{
			name: "reply to muted account",
			in: socialTestPostInput{
				AuthorID:          followedID,
				Text:              longText,
				IsReply:           true,
				ReplyRootRemoteID: mutedRoot,
			},
		},
	}

	embedder := &storyFakeEmbedder{vectors: [][]float32{{1, 0, 0}}}
	sc := NewSocialClusterer(pool, embedder, &storyFakeDecider{}, nil, SocialClusterConfig{
		EmbedModel:   "test-embed",
		DeciderModel: "test-decider",
	})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			postID, _ := socialTestSeedPost(t, pool, tc.in)
			if err := sc.EmbedPost(ctx, postID); err != nil {
				t.Fatalf("EmbedPost: %v", err)
			}
			if embedder.calls != 0 {
				t.Fatalf("embedder calls = %d, want 0 for filtered post", embedder.calls)
			}
			var count int
			if err := pool.QueryRow(ctx,
				`SELECT count(*) FROM social_post_embeddings WHERE social_post_id = ?`, postID).Scan(&count); err != nil {
				t.Fatalf("count social_post_embeddings: %v", err)
			}
			if count != 0 {
				t.Fatalf("social_post_embeddings count = %d, want 0", count)
			}
		})
	}
}

func TestSocialClustererEmbedPostStoresSocialEmbeddingOnly(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	aliceID := socialTestSeedAccount(t, pool, "alice.bsky.social", "Alice Example", true, false)
	bobID := socialTestSeedAccount(t, pool, "bob.bsky.social", "Bob Example", true, false)

	// Self-authored root and followed-author root for reply checks.
	_, selfRoot := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "Starting a thread on compiler optimizations and register allocation tradeoffs.",
	})
	_, bobRoot := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: bobID,
		Text:     "Bob posted a long thread about GPU memory bandwidth bottlenecks in inference.",
	})

	postID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID:   aliceID,
		Text:       "The new runtime allocator cuts tail latency in half across our benchmarks.",
		QuotedText: "Benchmark report shows 48% p99 latency improvement.",
	})
	selfReplyID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID:          aliceID,
		Text:              "Second part of my thread: profile-guided optimization helped even more.",
		IsReply:           true,
		ReplyRootRemoteID: selfRoot,
	})
	followReplyID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID:          aliceID,
		Text:              "Reply to Bob: quantized KV caches reduce bandwidth pressure substantially too.",
		IsReply:           true,
		ReplyRootRemoteID: bobRoot,
	})

	embedder := &storyFakeEmbedder{vectors: [][]float32{{0.6, 0.8, 0}}}
	sc := NewSocialClusterer(pool, embedder, &storyFakeDecider{}, nil, SocialClusterConfig{
		EmbedModel:   "test-embed",
		DeciderModel: "test-decider",
	})

	if err := sc.EmbedPost(ctx, postID); err != nil {
		t.Fatalf("EmbedPost(postID): %v", err)
	}
	if embedder.calls != 1 || embedder.model != "test-embed" {
		t.Fatalf("embedder = (calls=%d, model=%q), want (1, test-embed)", embedder.calls, embedder.model)
	}
	wantInput := "Author: Alice Example\nPost: The new runtime allocator cuts tail latency in half across our benchmarks.\nQuoted: Benchmark report shows 48% p99 latency improvement."
	if got := embedder.textCalls[0][0]; got != wantInput {
		t.Fatalf("embedding input = %q, want %q", got, wantInput)
	}

	var (
		dims int
		blob []byte
	)
	if err := pool.QueryRow(ctx,
		`SELECT dims, vector FROM social_post_embeddings WHERE social_post_id = ? AND model = 'test-embed'`,
		postID).Scan(&dims, &blob); err != nil {
		t.Fatalf("read social_post_embeddings: %v", err)
	}
	if dims != 3 {
		t.Fatalf("dims = %d, want 3", dims)
	}
	vec, err := db.DecodeVector(blob)
	if err != nil {
		t.Fatalf("DecodeVector: %v", err)
	}
	storyTestAssertVector(t, "social post vector", vec, []float32{0.6, 0.8, 0})

	var articleEmbCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM article_embeddings`).Scan(&articleEmbCount); err != nil {
		t.Fatalf("count article_embeddings: %v", err)
	}
	if articleEmbCount != 0 {
		t.Fatalf("article_embeddings count = %d, want 0 (social embeddings must never pollute article_embeddings)", articleEmbCount)
	}

	// Self-reply and followed-author reply must both pass noise filter and embed.
	if err := sc.EmbedPost(ctx, selfReplyID); err != nil {
		t.Fatalf("EmbedPost(selfReplyID): %v", err)
	}
	if err := sc.EmbedPost(ctx, followReplyID); err != nil {
		t.Fatalf("EmbedPost(followReplyID): %v", err)
	}
	if embedder.calls != 3 {
		t.Fatalf("embedder calls after valid replies = %d, want 3", embedder.calls)
	}

	// Re-embedding updates existing row via ON CONFLICT.
	embedder.vectors = [][]float32{{0, 1, 0}}
	if err := sc.EmbedPost(ctx, postID); err != nil {
		t.Fatalf("EmbedPost(postID) upsert: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT vector FROM social_post_embeddings WHERE social_post_id = ? AND model = 'test-embed'`,
		postID).Scan(&blob); err != nil {
		t.Fatalf("re-read social_post_embeddings: %v", err)
	}
	vec, _ = db.DecodeVector(blob)
	storyTestAssertVector(t, "updated social post vector", vec, []float32{0, 1, 0})
}

func TestSocialClustererClusterPostMatchesClusterAndUsesPromptResolver(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	aliceID := socialTestSeedAccount(t, pool, "alice.bsky.social", "Alice", true, false)
	postID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "This semiconductor export rule change is going to reshape data center supply chains.",
		PostedAt: t0,
	})
	socialTestSeedEmbedding(t, pool, postID, "test-embed", []float32{1, 0, 0})

	rssFeed := storyTestFeed(t, pool, "Tech Wire", "https://techwire.example/rss")
	manualFeed := clusteringTestManualFeed(t, pool)

	// Matching RSS cluster inside 72h window.
	rssArt := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      rssFeed,
		Title:       "New semiconductor export rules announced",
		URL:         "https://techwire.example/export-rules",
		ContentText: "Commerce department unveiled revised export limits on AI accelerators.",
		PublishedAt: t0.Add(-4 * time.Hour),
	})
	clusterID := storyTestInsertCluster(t, pool, "Semiconductor export rules unveiled", 1, t0.Add(-4*time.Hour), t0.Add(-4*time.Hour))
	storyTestAttachClusterArticle(t, pool, clusterID, rssArt, 1.0)
	if _, err := pool.Exec(ctx, `
		UPDATE story_clusters SET embedding_model = 'test-embed', centroid_dims = 3, centroid = ? WHERE id = ?`,
		db.EncodeVector([]float32{0.9, float32(math.Sqrt(1 - 0.9*0.9)), 0}), clusterID); err != nil {
		t.Fatalf("set cluster centroid: %v", err)
	}

	// Manual-only cluster with identical vector must be skipped.
	manualArt := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      manualFeed,
		Title:       "Manual saved cluster item",
		URL:         "https://saved.example/manual",
		ContentText: "Saved bookmark.",
		PublishedAt: t0.Add(-2 * time.Hour),
	})
	manualClusterID := storyTestInsertCluster(t, pool, "Manual-only cluster", 1, t0.Add(-2*time.Hour), t0.Add(-2*time.Hour))
	storyTestAttachClusterArticle(t, pool, manualClusterID, manualArt, 1.0)
	if _, err := pool.Exec(ctx, `
		UPDATE story_clusters SET embedding_model = 'test-embed', centroid_dims = 3, centroid = ? WHERE id = ?`,
		db.EncodeVector([]float32{1, 0, 0}), manualClusterID); err != nil {
		t.Fatalf("set manual cluster centroid: %v", err)
	}

	// Out-of-window cluster must be skipped.
	oldClusterID := storyTestInsertCluster(t, pool, "Old export cluster", 1, t0.Add(-80*time.Hour), t0.Add(-75*time.Hour))
	if _, err := pool.Exec(ctx, `
		UPDATE story_clusters SET embedding_model = 'test-embed', centroid_dims = 3, centroid = ? WHERE id = ?`,
		db.EncodeVector([]float32{1, 0, 0}), oldClusterID); err != nil {
		t.Fatalf("set old cluster centroid: %v", err)
	}

	const customPrompt = "CUSTOM SOCIAL MATCH PROMPT: confirm exact story reaction."
	resolver := &storyPromptResolver{prompts: map[string]string{
		model.PromptSocialStoryMatch: customPrompt,
	}}
	decider := &storyFakeDecider{scoresByCall: []map[string]float64{
		{"cand_1": 0.89},
		{"cand_1": 0.94},
	}}
	sc := NewSocialClusterer(pool, nil, decider, resolver, SocialClusterConfig{
		EmbedModel:   "test-embed",
		DeciderModel: "test-decider",
	})

	if err := sc.ClusterPost(ctx, postID); err != nil {
		t.Fatalf("ClusterPost: %v", err)
	}
	if len(resolver.calls) != 1 || resolver.calls[0] != model.PromptSocialStoryMatch {
		t.Fatalf("resolver calls = %v, want [%s]", resolver.calls, model.PromptSocialStoryMatch)
	}
	if decider.calls != 1 {
		t.Fatalf("decider calls = %d, want 1", decider.calls)
	}
	if len(decider.promptSets[0]) != 1 {
		t.Fatalf("decider prompts = %#v, want 1 candidate", decider.promptSets[0])
	}
	if !strings.Contains(decider.promptSets[0]["cand_1"], customPrompt) {
		t.Fatalf("decider prompt = %q, want resolved prompt %q", decider.promptSets[0]["cand_1"], customPrompt)
	}
	if strings.Contains(decider.states[0], "Manual-only cluster") || strings.Contains(decider.states[0], "Old export cluster") {
		t.Fatalf("decider state leaked excluded cluster: %q", decider.states[0])
	}
	if !strings.Contains(decider.states[0], "Semiconductor export rules unveiled") {
		t.Fatalf("decider state missing matching cluster headline: %q", decider.states[0])
	}

	var (
		gotClusterID   *int64
		gotArticleID   *int64
		gotMatchKind   string
		gotConfidence  float64
		gotSubstantive int
	)
	if err := pool.QueryRow(ctx, `
		SELECT cluster_id, article_id, match_kind, confidence, is_substantive
		FROM social_post_attachments
		WHERE social_post_id = ?`, postID).Scan(
		&gotClusterID, &gotArticleID, &gotMatchKind, &gotConfidence, &gotSubstantive,
	); err != nil {
		t.Fatalf("query social_post_attachments: %v", err)
	}
	if gotClusterID == nil || *gotClusterID != clusterID {
		t.Fatalf("cluster_id = %v, want %d", gotClusterID, clusterID)
	}
	if gotArticleID != nil {
		t.Fatalf("article_id = %v, want nil", gotArticleID)
	}
	if gotMatchKind != "semantic" || gotSubstantive != 1 {
		t.Fatalf("match_kind=%q is_substantive=%d, want semantic and 1", gotMatchKind, gotSubstantive)
	}
	if math.Abs(gotConfidence-0.89) > 1e-6 {
		t.Fatalf("confidence = %v, want 0.89", gotConfidence)
	}

	// Second pass with higher score upserts MAX(confidence) without duplicating rows.
	if err := sc.ClusterPost(ctx, postID); err != nil {
		t.Fatalf("ClusterPost second call: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM social_post_attachments WHERE social_post_id = ?`, postID).Scan(&count); err != nil {
		t.Fatalf("count attachments: %v", err)
	}
	if count != 1 {
		t.Fatalf("attachment count = %d, want 1 after upsert", count)
	}
	if err := pool.QueryRow(ctx, `SELECT confidence FROM social_post_attachments WHERE social_post_id = ?`, postID).Scan(&gotConfidence); err != nil {
		t.Fatalf("read updated confidence: %v", err)
	}
	if math.Abs(gotConfidence-0.94) > 1e-6 {
		t.Fatalf("updated confidence = %v, want 0.94", gotConfidence)
	}
}

func TestSocialClustererClusterPostStandaloneArticleTopFiveAndThreshold(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	aliceID := socialTestSeedAccount(t, pool, "alice.bsky.social", "Alice", true, false)
	postID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "Wait until everyone reads the independent battery degradation findings in today's study.",
		PostedAt: t0,
	})
	socialTestSeedEmbedding(t, pool, postID, "test-embed", []float32{1, 0, 0})

	rssFeed := storyTestFeed(t, pool, "Science Feed", "https://science.example/rss")
	manualFeed := clusteringTestManualFeed(t, pool)

	// Manual article with similarity 1.0 must be excluded.
	manualID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      manualFeed,
		Title:       "Manual saved battery article",
		URL:         "https://saved.example/battery",
		ContentText: "Manual saved body.",
		PublishedAt: t0.Add(-time.Hour),
	})
	storyTestInsertEmbedding(t, pool, manualID, "test-embed", []float32{1, 0, 0})

	// Seed 6 standalone RSS articles with similarities >= 0.62 so top-5 cap is tested.
	sims := []float32{0.99, 0.95, 0.90, 0.85, 0.80, 0.70}
	articleIDs := make([]int64, len(sims))
	for i, sim := range sims {
		id := storyTestInsertArticle(t, pool, storyTestArticleInput{
			FeedID:      rssFeed,
			Title:       fmt.Sprintf("Battery study report %d", i),
			URL:         fmt.Sprintf("https://science.example/battery-%d", i),
			ContentText: fmt.Sprintf("Battery degradation data report %d.", i),
			PublishedAt: t0.Add(-time.Duration(i+1) * time.Hour),
		})
		vec := []float32{sim, float32(math.Sqrt(1 - float64(sim)*float64(sim))), 0}
		storyTestInsertEmbedding(t, pool, id, "test-embed", vec)
		articleIDs[i] = id
	}

	// Below-threshold article (sim = 0.50 < 0.62) must be excluded.
	lowSimID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      rssFeed,
		Title:       "Low similarity article",
		URL:         "https://science.example/low-sim",
		ContentText: "Low similarity content.",
		PublishedAt: t0.Add(-time.Hour),
	})
	storyTestInsertEmbedding(t, pool, lowSimID, "test-embed", []float32{0.5, float32(math.Sqrt(0.75)), 0})

	// First call: decider returns 0.71 (< 0.72 DecideThreshold) -> no attachment.
	// Second call: decider returns 0.84 for cand_2 (second-highest similarity) -> attaches articleIDs[1].
	decider := &storyFakeDecider{scoresByCall: []map[string]float64{
		{"cand_1": 0.71, "cand_2": 0.50},
		{"cand_1": 0.60, "cand_2": 0.84},
	}}
	// nil PromptResolver falls back to model.DefaultPrompt(model.PromptSocialStoryMatch).
	sc := NewSocialClusterer(pool, nil, decider, nil, SocialClusterConfig{
		EmbedModel:   "test-embed",
		DeciderModel: "test-decider",
	})

	if err := sc.ClusterPost(ctx, postID); err != nil {
		t.Fatalf("ClusterPost below threshold: %v", err)
	}
	if len(decider.promptSets[0]) != 5 {
		t.Fatalf("candidate prompt count = %d, want 5 (top 5 cap)", len(decider.promptSets[0]))
	}
	wantDefaultPrompt, _ := model.DefaultPrompt(model.PromptSocialStoryMatch)
	if !strings.Contains(decider.promptSets[0]["cand_1"], wantDefaultPrompt) {
		t.Fatalf("default prompt not forwarded to decider: %q", decider.promptSets[0]["cand_1"])
	}
	if strings.Contains(decider.states[0], "Manual saved battery article") ||
		strings.Contains(decider.states[0], "Battery study report 5") ||
		strings.Contains(decider.states[0], "Low similarity article") {
		t.Fatalf("decider state included excluded candidate: %q", decider.states[0])
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM social_post_attachments WHERE social_post_id = ?`, postID).Scan(&count); err != nil {
		t.Fatalf("count attachments below threshold: %v", err)
	}
	if count != 0 {
		t.Fatalf("attachments = %d, want 0 when score < DecideThreshold", count)
	}

	if err := sc.ClusterPost(ctx, postID); err != nil {
		t.Fatalf("ClusterPost above threshold: %v", err)
	}
	var (
		gotArticleID *int64
		gotClusterID *int64
		gotMatchKind string
		gotConf      float64
	)
	if err := pool.QueryRow(ctx, `
		SELECT article_id, cluster_id, match_kind, confidence
		FROM social_post_attachments
		WHERE social_post_id = ?`, postID).Scan(&gotArticleID, &gotClusterID, &gotMatchKind, &gotConf); err != nil {
		t.Fatalf("query article attachment: %v", err)
	}
	if gotArticleID == nil || *gotArticleID != articleIDs[1] {
		t.Fatalf("article_id = %v, want %d", gotArticleID, articleIDs[1])
	}
	if gotClusterID != nil || gotMatchKind != "semantic" || math.Abs(gotConf-0.84) > 1e-6 {
		t.Fatalf("unexpected attachment: cluster=%v kind=%q conf=%v", gotClusterID, gotMatchKind, gotConf)
	}

	// Unembedded post and muted author skip cleanly without calling decider.
	unembeddedID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "Another substantive post that has not been embedded yet in the database.",
		PostedAt: t0,
	})
	mutedID := socialTestSeedAccount(t, pool, "muted2.bsky.social", "Muted Two", true, true)
	mutedPostID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: mutedID,
		Text:     "Muted author post that already had an embedding stored earlier.",
		PostedAt: t0,
	})
	socialTestSeedEmbedding(t, pool, mutedPostID, "test-embed", []float32{1, 0, 0})

	callsBefore := decider.calls
	if err := sc.ClusterPost(ctx, unembeddedID); err != nil {
		t.Fatalf("ClusterPost(unembedded): %v", err)
	}
	if err := sc.ClusterPost(ctx, mutedPostID); err != nil {
		t.Fatalf("ClusterPost(muted): %v", err)
	}
	if decider.calls != callsBefore {
		t.Fatalf("decider called on unembedded or muted post: got %d, want %d", decider.calls, callsBefore)
	}
}

func TestSocialClustererAssignTopicsFiltersOrthogonalAndEnforcesThresholds(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()

	aliceID := socialTestSeedAccount(t, pool, "alice.bsky.social", "Alice", true, false)
	postID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "Comparing split mechanical keyboard firmwares QMK and ZMK over Bluetooth LE.",
	})
	socialTestSeedEmbedding(t, pool, postID, "test-embed", []float32{1, 0, 0, 0})

	// Four high-similarity (>= 0.35) auto topics, plus one failing decider (< 0.65).
	autoPassSlugs := []string{"auto-a", "auto-b", "auto-c", "auto-d"}
	autoIDs := make(map[string]int64)
	for i, slug := range autoPassSlugs {
		id := topicSeedTopic(t, pool, slug, "Auto "+slug, "desc "+slug, "active")
		vec := []float32{0.95 - float32(i)*0.05, float32(i+1) * 0.1, 0, 0}
		topicSetTopicCentroid(t, pool, id, "test-embed", vec)
		autoIDs[slug] = id
	}
	autoBelowDeciderID := topicSeedTopic(t, pool, "auto-low-score", "Auto Low", "low score", "active")
	topicSetTopicCentroid(t, pool, autoBelowDeciderID, "test-embed", []float32{0.8, 0.6, 0, 0})

	// Orthogonal auto topic (cosine = 0.0 < 0.35) must NEVER be sent to decider.
	orthoID := topicSeedTopic(t, pool, "orthogonal-cooking", "Cooking", "recipes", "active")
	topicSetTopicCentroid(t, pool, orthoID, "test-embed", []float32{0, 0, 1, 0})

	// Archived auto topic with high similarity must not be sent.
	archivedID := topicSeedTopic(t, pool, "archived-topic", "Archived", "old", "archived")
	topicSetTopicCentroid(t, pool, archivedID, "test-embed", []float32{1, 0, 0, 0})

	// Manual custom topic without centroid must always be evaluated and not crowded out by auto cap.
	var manualID int64
	if err := pool.WriteQueryRow(ctx, `
		INSERT INTO topics (slug, name, description, source, prompt, status)
		VALUES ('keyboards', 'Keyboards', 'DIY keyboards', 'manual', 'Split ergonomic keyboards and firmware.', 'active')
		RETURNING id`).Scan(&manualID); err != nil {
		t.Fatalf("seed manual topic: %v", err)
	}

	// Seed a stale assignment that must be removed when auto-low-score fails threshold.
	if _, err := pool.Exec(ctx, `
		INSERT INTO social_post_topics (social_post_id, topic_id, confidence) VALUES (?, ?, 0.9)`,
		postID, autoBelowDeciderID); err != nil {
		t.Fatalf("seed stale social_post_topics: %v", err)
	}

	decider := &topicStubDecider{
		scores: map[string]float64{
			"auto-a":         0.92,
			"auto-b":         0.85,
			"auto-c":         0.78,
			"auto-d":         0.70, // 4th auto topic, should be capped at 3
			"auto-low-score": 0.64, // below 0.65 threshold
			"keyboards":      0.81, // manual topic kept alongside top 3 auto
		},
	}
	sc := NewSocialClusterer(pool, nil, decider, nil, SocialClusterConfig{
		EmbedModel:   "test-embed",
		DeciderModel: "test-decider",
	})

	if err := sc.AssignTopics(ctx, postID); err != nil {
		t.Fatalf("AssignTopics: %v", err)
	}
	if decider.calls != 1 {
		t.Fatalf("decider calls = %d, want 1", decider.calls)
	}
	if _, ok := decider.lastPrompts["orthogonal-cooking"]; ok {
		t.Fatalf("orthogonal topic leaked into decider prompts: %v", decider.lastPrompts)
	}
	if _, ok := decider.lastPrompts["archived-topic"]; ok {
		t.Fatalf("archived topic leaked into decider prompts: %v", decider.lastPrompts)
	}
	if !strings.Contains(decider.lastPrompts["keyboards"], "Split ergonomic keyboards and firmware.") {
		t.Fatalf("manual topic prompt missing custom prompt: %q", decider.lastPrompts["keyboards"])
	}

	rows, err := pool.Query(ctx, `
		SELECT t.slug, spt.confidence
		FROM social_post_topics spt
		JOIN topics t ON t.id = spt.topic_id
		WHERE spt.social_post_id = ?
		ORDER BY t.slug`, postID)
	if err != nil {
		t.Fatalf("query social_post_topics: %v", err)
	}
	defer rows.Close()

	got := make(map[string]float64)
	for rows.Next() {
		var slug string
		var conf float64
		if err := rows.Scan(&slug, &conf); err != nil {
			t.Fatalf("scan social_post_topics: %v", err)
		}
		got[slug] = conf
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate social_post_topics: %v", err)
	}

	want := map[string]float64{
		"auto-a":    0.92,
		"auto-b":    0.85,
		"auto-c":    0.78,
		"keyboards": 0.81,
	}
	if len(got) != len(want) {
		t.Fatalf("social_post_topics = %v, want %v", got, want)
	}
	for slug, wantConf := range want {
		if math.Abs(got[slug]-wantConf) > 1e-6 {
			t.Fatalf("topic %q confidence = %v, want %v", slug, got[slug], wantConf)
		}
	}

	// Clearing stale topics when no candidates match (>= 0.35), plus skip checks.
	orthoPostID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "Post pointing in an orthogonal direction with no matching topics at all.",
	})
	socialTestSeedEmbedding(t, pool, orthoPostID, "test-embed", []float32{0, 0, 0, 1})
	if _, err := pool.Exec(ctx, `
		INSERT INTO social_post_topics (social_post_id, topic_id, confidence) VALUES (?, ?, 0.8)`,
		orthoPostID, autoIDs["auto-a"]); err != nil {
		t.Fatalf("seed stale ortho post topic: %v", err)
	}
	// Delete the manual topic so only auto topics exist and none pass >= 0.35.
	if _, err := pool.Exec(ctx, `DELETE FROM topics WHERE id = ?`, manualID); err != nil {
		t.Fatalf("delete manual topic: %v", err)
	}
	if err := sc.AssignTopics(ctx, orthoPostID); err != nil {
		t.Fatalf("AssignTopics(no candidates): %v", err)
	}
	if decider.calls != 1 {
		t.Fatalf("decider calls = %d, want 1 when no topic candidates pass floor", decider.calls)
	}
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM social_post_topics WHERE social_post_id = ?`, orthoPostID).Scan(&remaining); err != nil {
		t.Fatalf("count remaining topics: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("stale social_post_topics count = %d, want 0", remaining)
	}

	unfollowedID := socialTestSeedAccount(t, pool, "stranger2.bsky.social", "Stranger", false, false)
	unfollowedPostID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: unfollowedID,
		Text:     "Unfollowed post with embedding that must be skipped by AssignTopics.",
	})
	socialTestSeedEmbedding(t, pool, unfollowedPostID, "test-embed", []float32{1, 0, 0, 0})
	unembeddedPostID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "Followed post without an embedding that must be skipped by AssignTopics.",
	})
	if err := sc.AssignTopics(ctx, unfollowedPostID); err != nil {
		t.Fatalf("AssignTopics(unfollowed): %v", err)
	}
	if err := sc.AssignTopics(ctx, unembeddedPostID); err != nil {
		t.Fatalf("AssignTopics(unembedded): %v", err)
	}
	if decider.calls != 1 {
		t.Fatalf("decider calls after skipped posts = %d, want 1", decider.calls)
	}
}

func TestSocialClustererClusterPostCombinesClustersAndArticlesTopFive(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	aliceID := socialTestSeedAccount(t, pool, "alice.bsky.social", "Alice", true, false)
	postID, _ := socialTestSeedPost(t, pool, socialTestPostInput{
		AuthorID: aliceID,
		Text:     "Comparing the latest browser rendering engine security patches across vendors.",
		PostedAt: t0,
	})
	socialTestSeedEmbedding(t, pool, postID, "test-embed", []float32{1, 0, 0})

	rssFeed := storyTestFeed(t, pool, "Security Feed", "https://sec.example/rss")
	// 3 clusters (sims: 0.96, 0.88, 0.75) and 3 standalone articles (sims: 0.92, 0.84, 0.70).
	// Top 5 should keep clusters 0.96, 0.88, 0.75 and articles 0.92, 0.84, dropping article 0.70.
	for i, sim := range []float32{0.96, 0.88, 0.75} {
		cid := storyTestInsertCluster(t, pool, fmt.Sprintf("Cluster %d", i), 1, t0.Add(-time.Hour), t0.Add(-time.Hour))
		vec := []float32{sim, float32(math.Sqrt(1 - float64(sim)*float64(sim))), 0}
		if _, err := pool.Exec(ctx, `
			UPDATE story_clusters SET embedding_model = 'test-embed', centroid_dims = 3, centroid = ? WHERE id = ?`,
			db.EncodeVector(vec), cid); err != nil {
			t.Fatalf("set cluster %d centroid: %v", cid, err)
		}
	}
	for i, sim := range []float32{0.92, 0.84, 0.70} {
		aid := storyTestInsertArticle(t, pool, storyTestArticleInput{
			FeedID: rssFeed, Title: fmt.Sprintf("Standalone %d", i),
			URL: fmt.Sprintf("https://sec.example/a-%d", i), ContentText: "Security patch details.",
			PublishedAt: t0.Add(-time.Hour),
		})
		vec := []float32{sim, float32(math.Sqrt(1 - float64(sim)*float64(sim))), 0}
		storyTestInsertEmbedding(t, pool, aid, "test-embed", vec)
	}

	decider := &storyFakeDecider{scoresByCall: []map[string]float64{{"cand_1": 0.90}}}
	sc := NewSocialClusterer(pool, nil, decider, nil, SocialClusterConfig{
		EmbedModel: "test-embed", DeciderModel: "test-decider",
	})
	if err := sc.ClusterPost(ctx, postID); err != nil {
		t.Fatalf("ClusterPost: %v", err)
	}
	if len(decider.promptSets[0]) != 5 {
		t.Fatalf("prompt count = %d, want 5", len(decider.promptSets[0]))
	}
	if strings.Contains(decider.states[0], "Standalone 2") {
		t.Fatalf("lowest-similarity 6th candidate leaked into top 5: %q", decider.states[0])
	}
}

func TestSocialClustererCuratedFeedbackKinds(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	unfollowedID := socialTestSeedAccount(t, pool, "curated.example", "Curated Author", false, false)
	mutedID := socialTestSeedAccount(t, pool, "muted.example", "Muted Author", false, true)
	longText := "Substantive systems commentary exceeding fifty runes for semantic clustering verification."

	seedWithKind := func(authorID int64, sourceKind string, isReply bool, replyRoot string) int64 {
		t.Helper()
		seq := socialTestPostSeq.Add(1)
		var id int64
		err := pool.WriteQueryRow(ctx, `
			INSERT INTO social_posts (
				platform, remote_id, author_id, post_url, text,
				reply_root_remote_id, is_reply, source_kind, posted_at
			) VALUES ('x', ?, ?, ?, ?, ?, ?, ?, ?)
			RETURNING id`,
			fmt.Sprintf("fb-%d", seq),
			authorID,
			fmt.Sprintf("https://x.com/user/status/%d", seq),
			longText,
			replyRoot,
			boolToInt(isReply),
			sourceKind,
			db.FormatTime(t0),
		).Scan(&id)
		if err != nil {
			t.Fatalf("seed post kind=%s: %v", sourceKind, err)
		}
		return id
	}

	admitted := []struct {
		name string
		id   int64
	}{
		{"following", seedWithKind(unfollowedID, "following", false, "")},
		{"list", seedWithKind(unfollowedID, "list", false, "")},
		{"bookmarks", seedWithKind(unfollowedID, "bookmarks", false, "")},
		{"profile", seedWithKind(unfollowedID, "profile", false, "")},
		{"mentions_reply_no_root", seedWithKind(unfollowedID, "mentions", true, "")},
		{"replies_reply_unfollowed_root", seedWithKind(unfollowedID, "replies", true, "stranger-root")},
	}
	rejected := []struct {
		name string
		id   int64
	}{
		{"search", seedWithKind(unfollowedID, "search", false, "")},
		{"empty_kind_unfollowed", seedWithKind(unfollowedID, "", false, "")},
		{"bookmarks_reply_missing_root", seedWithKind(unfollowedID, "bookmarks", true, "stranger-root")},
		{"muted_mentions", seedWithKind(mutedID, "mentions", true, "")},
	}

	embedder := &storyFakeEmbedder{vectors: [][]float32{{1, 0, 0}}}
	decider := &storyFakeDecider{scoresByCall: []map[string]float64{
		{"cand_1": 0.90}, {"cand_1": 0.90}, {"cand_1": 0.90},
		{"cand_1": 0.90}, {"cand_1": 0.90}, {"cand_1": 0.90},
	}}
	sc := NewSocialClusterer(pool, embedder, decider, nil, SocialClusterConfig{
		EmbedModel:   "test-embed",
		DeciderModel: "test-decider",
	})

	rssFeed := storyTestFeed(t, pool, "Tech RSS", "https://tech.example/rss")
	artID := storyTestInsertArticle(t, pool, storyTestArticleInput{
		FeedID:      rssFeed,
		Title:       "Storage Engine Internals",
		URL:         "https://tech.example/storage",
		ContentText: "Deep dive into storage engine internals.",
		PublishedAt: t0.Add(-time.Hour),
	})
	storyTestInsertEmbedding(t, pool, artID, "test-embed", []float32{1, 0, 0})

	for _, tc := range admitted {
		before := embedder.calls
		if err := sc.EmbedPost(ctx, tc.id); err != nil {
			t.Fatalf("EmbedPost(%s): %v", tc.name, err)
		}
		if embedder.calls != before+1 {
			t.Fatalf("EmbedPost(%s) did not embed (calls %d -> %d)", tc.name, before, embedder.calls)
		}
		if err := sc.ClusterPost(ctx, tc.id); err != nil {
			t.Fatalf("ClusterPost(%s): %v", tc.name, err)
		}
	}
	if decider.calls != len(admitted) {
		t.Fatalf("ClusterPost decider calls = %d, want %d", decider.calls, len(admitted))
	}

	for _, tc := range rejected {
		before := embedder.calls
		if err := sc.EmbedPost(ctx, tc.id); err != nil {
			t.Fatalf("EmbedPost(%s): %v", tc.name, err)
		}
		if embedder.calls != before {
			t.Fatalf("EmbedPost(%s) embedded rejected post!", tc.name)
		}
		socialTestSeedEmbedding(t, pool, tc.id, "test-embed", []float32{1, 0, 0})
		deciderBefore := decider.calls
		if err := sc.ClusterPost(ctx, tc.id); err != nil {
			t.Fatalf("ClusterPost(%s): %v", tc.name, err)
		}
		if decider.calls != deciderBefore && tc.name != "bookmarks_reply_missing_root" {
			t.Fatalf("ClusterPost(%s) admitted rejected post to decider!", tc.name)
		}
	}
}
