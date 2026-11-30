package ranking

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

var _ model.ScoreRecomputer = (*Ranker)(nil)

func TestRankerExplicitVoteTopicAndEmbeddingAffinityAndFutureDateClamp(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)

	feedOne := rankerTestSeedFeed(t, ctx, d, "https://example.com/one.xml", "Feed One")
	feedTwo := rankerTestSeedFeed(t, ctx, d, "https://example.com/two.xml", "Feed Two")
	feedThree := rankerTestSeedFeed(t, ctx, d, "https://example.com/three.xml", "Feed Three")

	now := time.Now().UTC()

	clusterA1 := rankerTestSeedArticle(t, ctx, d, feedOne, "cluster-a1", "Cluster article one", now.Add(-1*time.Hour), false)
	clusterA2 := rankerTestSeedArticle(t, ctx, d, feedTwo, "cluster-a2", "Cluster article two", now.Add(-90*time.Minute), false)
	clusterID := rankerTestSeedCluster(t, ctx, d, "Downvoted story", 2, clusterA1, clusterA2)
	rankerTestSeedFeedback(t, ctx, d, "cluster", clusterID, -1)

	articleNeg := rankerTestSeedArticle(t, ctx, d, feedThree, "article-neg", "Downvoted article", now.Add(-3*time.Hour), false)
	rankerTestSeedFeedback(t, ctx, d, "article", articleNeg, -1)

	topicTarget := rankerTestSeedArticle(t, ctx, d, feedOne, "topic-target", "Topic target", now.Add(-4*time.Hour), false)
	topicNeighbor := rankerTestSeedArticle(t, ctx, d, feedTwo, "topic-neighbor", "Topic neighbor", now.Add(-5*time.Hour), false)
	unrelated := rankerTestSeedArticle(t, ctx, d, feedThree, "unrelated", "Unrelated article", now.Add(-6*time.Hour), false)

	topicID := rankerTestSeedTopic(t, ctx, d, "downvoted-topic", "Downvoted topic")
	rankerTestSeedArticleTopic(t, ctx, d, topicTarget, topicID, 1.0)
	rankerTestSeedFeedback(t, ctx, d, "topic", topicID, -1)

	baseVector := make([]float32, 8)
	baseVector[0] = 1
	orthogonalVector := make([]float32, 8)
	orthogonalVector[1] = 1
	rankerTestSeedEmbedding(t, ctx, d, topicTarget, "emb-test", baseVector)
	rankerTestSeedEmbedding(t, ctx, d, topicNeighbor, "emb-test", baseVector)
	rankerTestSeedEmbedding(t, ctx, d, unrelated, "emb-test", orthogonalVector)
	rankerTestSeedFeedback(t, ctx, d, "article", topicNeighbor, -1)

	positive := rankerTestSeedArticle(t, ctx, d, feedOne, "positive", "Liked article", now.Add(-7*time.Hour), false)
	rankerTestSeedFeedback(t, ctx, d, "article", positive, 1)

	neutral := rankerTestSeedArticle(t, ctx, d, feedTwo, "neutral", "Neutral article", now.Add(-8*time.Hour), false)

	future := rankerTestSeedArticle(t, ctx, d, feedThree, "future", "Future article", now.Add(2*time.Hour), false)
	readRecent := rankerTestSeedArticle(t, ctx, d, feedOne, "read-recent", "Read article", now.Add(-9*time.Hour), true)
	oldUnread := rankerTestSeedArticle(t, ctx, d, feedTwo, "old-unread", "Old article", now.Add(-40*24*time.Hour), false)

	ranker := NewRanker(d, "emb-test", -0.35)
	if err := ranker.RecomputeRecent(ctx); err != nil {
		t.Fatalf("RecomputeRecent: %v", err)
	}

	t.Run("explicit cluster vote dims every member and leaves it unread", func(t *testing.T) {
		for _, id := range []int64{clusterA1, clusterA2} {
			affinity, dimmed, ok := rankerTestScore(t, ctx, d, id)
			if !ok {
				t.Fatalf("article %d has no article_scores row", id)
			}
			if math.Abs(float64(affinity)+1) > 1e-6 {
				t.Errorf("article %d affinity = %v, want -1", id, affinity)
			}
			if !dimmed {
				t.Errorf("article %d is_dimmed = false, want true", id)
			}
			if rankerTestIsRead(t, ctx, d, id) {
				t.Errorf("article %d is_read = true, want false (dimming must not mark read)", id)
			}
		}
	})

	t.Run("explicit article vote dims the article", func(t *testing.T) {
		affinity, dimmed, ok := rankerTestScore(t, ctx, d, articleNeg)
		if !ok {
			t.Fatal("downvoted article has no article_scores row")
		}
		if math.Abs(float64(affinity)+1) > 1e-6 {
			t.Errorf("affinity = %v, want -1", affinity)
		}
		if !dimmed {
			t.Error("is_dimmed = false, want true")
		}
	})

	t.Run("topic vote plus similar negative neighbor drives affinity negative", func(t *testing.T) {
		affinity, dimmed, ok := rankerTestScore(t, ctx, d, topicTarget)
		if !ok {
			t.Fatal("topic target has no article_scores row")
		}
		if affinity > -0.35 {
			t.Errorf("affinity = %v, want <= -0.35", affinity)
		}
		if affinity > -0.9 {
			t.Errorf("affinity = %v, want both topic (-0.55) and embedding (-0.45) contributions", affinity)
		}
		if !dimmed {
			t.Error("is_dimmed = false, want true")
		}

		unrelatedAffinity, unrelatedDimmed, ok := rankerTestScore(t, ctx, d, unrelated)
		if !ok {
			t.Fatal("unrelated article has no article_scores row")
		}
		if math.Abs(float64(unrelatedAffinity)) > 1e-6 {
			t.Errorf("unrelated affinity = %v, want ~0", unrelatedAffinity)
		}
		if unrelatedDimmed {
			t.Error("unrelated is_dimmed = true, want false")
		}
	})

	t.Run("explicit positive vote is not dimmed", func(t *testing.T) {
		affinity, dimmed, ok := rankerTestScore(t, ctx, d, positive)
		if !ok {
			t.Fatal("liked article has no article_scores row")
		}
		if math.Abs(float64(affinity)-1) > 1e-6 {
			t.Errorf("affinity = %v, want 1", affinity)
		}
		if dimmed {
			t.Error("is_dimmed = true, want false")
		}
	})

	t.Run("no feedback gives zero affinity", func(t *testing.T) {
		affinity, dimmed, ok := rankerTestScore(t, ctx, d, neutral)
		if !ok {
			t.Fatal("neutral article has no article_scores row")
		}
		if math.Abs(float64(affinity)) > 1e-6 {
			t.Errorf("affinity = %v, want 0", affinity)
		}
		if dimmed {
			t.Error("is_dimmed = true, want false")
		}
	})

	t.Run("future published date is still scored", func(t *testing.T) {
		if _, _, ok := rankerTestScore(t, ctx, d, future); !ok {
			t.Error("future-dated unread article has no article_scores row")
		}
	})

	t.Run("rank score formula clamps future age and counts feeds", func(t *testing.T) {
		if got := ranker.ComputeRankScore(0, -5, 1); math.Abs(got-1.0) > 1e-9 {
			t.Errorf("ComputeRankScore(0, -5, 1) = %v, want 1.0", got)
		}
		multi := ranker.ComputeRankScore(0, 10, 4)
		single := ranker.ComputeRankScore(0, 10, 1)
		if want := 0.35 * math.Log(4); math.Abs((multi-single)-want) > 1e-9 {
			t.Errorf("multi-feed delta = %v, want %v", multi-single, want)
		}
		if got := ranker.ComputeRankScore(0.5, 0, 1); math.Abs(got-2.0) > 1e-9 {
			t.Errorf("ComputeRankScore(0.5, 0, 1) = %v, want 2.0", got)
		}
	})

	t.Run("scores cover only unread recent articles and never touch read state", func(t *testing.T) {
		var scoreCount, targetCount int
		if err := d.QueryRow(ctx, `SELECT count(*) FROM article_scores`).Scan(&scoreCount); err != nil {
			t.Fatalf("count article_scores: %v", err)
		}
		if err := d.QueryRow(ctx, `
			SELECT count(*) FROM articles
			WHERE NOT is_read AND published_at >= ?`,
			db.FormatTime(now.Add(-30*24*time.Hour))).Scan(&targetCount); err != nil {
			t.Fatalf("count ranking targets: %v", err)
		}
		if scoreCount != targetCount {
			t.Errorf("article_scores rows = %d, want %d", scoreCount, targetCount)
		}
		if scoreCount != 9 {
			t.Errorf("article_scores rows = %d, want 9", scoreCount)
		}

		for _, id := range []int64{readRecent, oldUnread} {
			if _, _, ok := rankerTestScore(t, ctx, d, id); ok {
				t.Errorf("article %d has an article_scores row but is outside the target set", id)
			}
		}

		var readCount int
		if err := d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE is_read`).Scan(&readCount); err != nil {
			t.Fatalf("count read articles: %v", err)
		}
		if readCount != 1 {
			t.Errorf("read article count = %d, want 1 (RecomputeRecent must not mark anything read)", readCount)
		}
		if rankerTestIsRead(t, ctx, d, articleNeg) {
			t.Error("downvoted article became read, want unread")
		}
	})
}

func rankerTestSeedFeed(t *testing.T, ctx context.Context, d *db.DB, url, title string) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx,
		`INSERT INTO feeds (kind, url, title) VALUES ('rss', ?, ?) RETURNING id`,
		url, title).Scan(&id); err != nil {
		t.Fatalf("seed feed %q: %v", title, err)
	}
	return id
}

func rankerTestSeedArticle(t *testing.T, ctx context.Context, d *db.DB, feedID int64, guid, title string, publishedAt time.Time, isRead bool) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, content_text, published_at, is_read)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`,
		feedID, guid, "https://example.com/"+guid, title, strings.ToLower(title)+" body", db.FormatTime(publishedAt), isRead).Scan(&id); err != nil {
		t.Fatalf("seed article %q: %v", title, err)
	}
	return id
}

func rankerTestSeedCluster(t *testing.T, ctx context.Context, d *db.DB, headline string, distinctFeedCount int, articleIDs ...int64) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO story_clusters (headline, first_published_at, last_published_at, article_count, distinct_feed_count)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`,
		headline, db.Now(), db.Now(), len(articleIDs), distinctFeedCount).Scan(&id); err != nil {
		t.Fatalf("seed cluster %q: %v", headline, err)
	}
	for _, articleID := range articleIDs {
		if _, err := d.Exec(ctx,
			`INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?)`, id, articleID); err != nil {
			t.Fatalf("seed cluster member %d: %v", articleID, err)
		}
	}
	return id
}

func rankerTestSeedEmbedding(t *testing.T, ctx context.Context, d *db.DB, articleID int64, modelName string, vector []float32) {
	t.Helper()
	if _, err := d.Exec(ctx, `
		INSERT INTO article_embeddings (article_id, model, dims, embedding)
		VALUES (?, ?, ?, ?)`,
		articleID, modelName, len(vector), db.EncodeVector(vector)); err != nil {
		t.Fatalf("seed embedding for article %d: %v", articleID, err)
	}
}

func rankerTestSeedTopic(t *testing.T, ctx context.Context, d *db.DB, slug, name string) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx,
		`INSERT INTO topics (slug, name, description) VALUES (?, ?, ?) RETURNING id`,
		slug, name, name+" description").Scan(&id); err != nil {
		t.Fatalf("seed topic %q: %v", slug, err)
	}
	return id
}

func rankerTestSeedArticleTopic(t *testing.T, ctx context.Context, d *db.DB, articleID, topicID int64, confidence float64) {
	t.Helper()
	if _, err := d.Exec(ctx,
		`INSERT INTO article_topics (article_id, topic_id, confidence) VALUES (?, ?, ?)`,
		articleID, topicID, confidence); err != nil {
		t.Fatalf("seed article topic: %v", err)
	}
}

func rankerTestSeedFeedback(t *testing.T, ctx context.Context, d *db.DB, targetType string, targetID int64, value int16) {
	t.Helper()
	if _, err := d.Exec(ctx,
		`INSERT INTO feedback (target_type, target_id, value) VALUES (?, ?, ?)`,
		targetType, targetID, value); err != nil {
		t.Fatalf("seed feedback %s/%d: %v", targetType, targetID, err)
	}
}

func rankerTestScore(t *testing.T, ctx context.Context, d *db.DB, articleID int64) (float32, bool, bool) {
	t.Helper()
	var affinity float32
	var dimmed bool
	err := d.QueryRow(ctx,
		`SELECT affinity_score, is_dimmed FROM article_scores WHERE article_id = ?`, articleID).
		Scan(&affinity, &dimmed)
	if errors.Is(err, db.ErrNoRows) {
		return 0, false, false
	}
	if err != nil {
		t.Fatalf("read article_scores for %d: %v", articleID, err)
	}
	return affinity, dimmed, true
}

func rankerTestIsRead(t *testing.T, ctx context.Context, d *db.DB, articleID int64) bool {
	t.Helper()
	var isRead bool
	if err := d.QueryRow(ctx, `SELECT is_read FROM articles WHERE id = ?`, articleID).Scan(&isRead); err != nil {
		t.Fatalf("read is_read for %d: %v", articleID, err)
	}
	return isRead
}

// TestRankerRecomputeRecentSkipsManualFeedArticles proves the attention
// firewall never scores read-it-later bookmarks.
func TestRankerRecomputeRecentSkipsManualFeedArticles(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)

	rssFeed := rankerTestSeedFeed(t, ctx, d, "https://example.com/rss.xml", "RSS Feed")
	var manualFeedID int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&manualFeedID); err != nil {
		t.Fatalf("load manual system feed: %v", err)
	}

	now := time.Now().UTC()
	rssID := rankerTestSeedArticle(t, ctx, d, rssFeed, "rss-article", "RSS article", now.Add(-time.Hour), false)
	manualID := rankerTestSeedArticle(t, ctx, d, manualFeedID, "manual-article", "Saved manual article", now.Add(-2*time.Hour), false)

	ranker := NewRanker(d, "emb-test", -0.35)
	if err := ranker.RecomputeRecent(ctx); err != nil {
		t.Fatalf("RecomputeRecent: %v", err)
	}

	if _, _, ok := rankerTestScore(t, ctx, d, rssID); !ok {
		t.Error("RSS article has no article_scores row")
	}
	if _, _, ok := rankerTestScore(t, ctx, d, manualID); ok {
		t.Error("manual article has an article_scores row, want it skipped")
	}
}
