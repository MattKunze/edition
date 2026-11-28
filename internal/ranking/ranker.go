// Package ranking computes per-article affinity and rank scores for the
// attention firewall.
package ranking

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	rankRecentWindowSQL       = "30 days"
	rankSimilarityFloor       = 0.55
	rankTopFeedbackSources    = 3
	rankFeedbackHalfLifeDays  = 90.0
	rankTopicWeight           = 0.55
	rankEmbedWeight           = 0.45
	rankAgeHalfLifeHours      = 36.0
	rankFeedCorroborationCoef = 0.35
)

// Ranker recomputes article affinity and dim state from explicit feedback,
// topic votes, and embedding similarity to previously rated articles and
// story clusters.
type Ranker struct {
	pool         *pgxpool.Pool
	embedModel   string
	dimThreshold float64
}

// NewRanker builds a Ranker. embedModel selects which article and cluster
// vectors participate in the embedding component; dimThreshold is the
// affinity at or below which an article is soft-dimmed.
func NewRanker(pool *pgxpool.Pool, embedModel string, dimThreshold float64) *Ranker {
	return &Ranker{pool: pool, embedModel: embedModel, dimThreshold: dimThreshold}
}

// ComputeRankScore implements the attention-firewall sort score. Future
// published dates produce a negative age, which clamps to zero so recency
// credit never exceeds 1.0.
func (r *Ranker) ComputeRankScore(affinity float64, ageHours float64, distinctFeedCount int) float64 {
	return 2.0*affinity +
		math.Exp(-math.Max(ageHours, 0)/rankAgeHalfLifeHours) +
		rankFeedCorroborationCoef*math.Log(math.Max(float64(distinctFeedCount), 1))
}

// rankArticleState is one unread article in the recompute window. FeedID,
// PublishedAt, and DistinctFeedCount travel with the article so callers can
// reuse the same context when they turn affinity into a rank score.
type rankArticleState struct {
	id                int64
	feedID            int64
	publishedAt       time.Time
	clusterID         int64
	distinctFeedCount int
}

type rankFeedbackSource struct {
	value     int16
	createdAt time.Time
	vector    []float32
}

type rankCandidate struct {
	sim          float64
	contribution float64
}

type rankScoreRow struct {
	articleID int64
	affinity  float64
	dimmed    bool
}

// RecomputeRecent upserts article_scores for unread articles published in the
// last 30 days (including future-dated articles). It never writes to the
// articles table, so dimming cannot mark anything read.
func (r *Ranker) RecomputeRecent(ctx context.Context) error {
	targets, err := r.loadTargets(ctx)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}

	ids := make([]int64, len(targets))
	for i, target := range targets {
		ids[i] = target.id
	}

	clusterByArticle, feedsByCluster, err := r.loadClusterContext(ctx, ids)
	if err != nil {
		return err
	}
	for i := range targets {
		if clusterID, ok := clusterByArticle[targets[i].id]; ok {
			targets[i].clusterID = clusterID
			targets[i].distinctFeedCount = feedsByCluster[clusterID]
		} else {
			targets[i].distinctFeedCount = 1
		}
	}

	clusterIDs := make([]int64, 0, len(feedsByCluster))
	for clusterID := range feedsByCluster {
		clusterIDs = append(clusterIDs, clusterID)
	}
	articleVotes, clusterVotes, err := r.loadExplicitFeedback(ctx, ids, clusterIDs)
	if err != nil {
		return err
	}
	topicScores, err := r.loadTopicScores(ctx, ids)
	if err != nil {
		return err
	}
	embeddings, err := r.loadArticleEmbeddings(ctx, ids)
	if err != nil {
		return err
	}
	sources, err := r.loadFeedbackSources(ctx)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	rows := make([]rankScoreRow, 0, len(targets))
	for _, target := range targets {
		explicit, hasExplicit := int16(0), false
		if value, ok := articleVotes[target.id]; ok {
			explicit, hasExplicit = value, true
		} else if target.clusterID != 0 {
			if value, ok := clusterVotes[target.clusterID]; ok {
				explicit, hasExplicit = value, true
			}
		}

		var affinity float64
		var dimmed bool
		if hasExplicit {
			affinity = float64(explicit)
			dimmed = explicit == -1 || affinity <= r.dimThreshold
		} else {
			topicScore := topicScores[target.id]
			embedScore := rankEmbedScore(embeddings[target.id], sources, now)
			affinity = rankClamp(rankTopicWeight*topicScore + rankEmbedWeight*embedScore)
			dimmed = affinity <= r.dimThreshold
		}
		rows = append(rows, rankScoreRow{articleID: target.id, affinity: affinity, dimmed: dimmed})
	}

	return r.upsertScores(ctx, rows)
}

func (r *Ranker) loadTargets(ctx context.Context) ([]rankArticleState, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, feed_id, published_at
		FROM articles
		WHERE NOT is_read
		  AND published_at >= now() - interval '`+rankRecentWindowSQL+`'`)
	if err != nil {
		return nil, fmt.Errorf("rank: load targets: %w", err)
	}
	defer rows.Close()

	var targets []rankArticleState
	for rows.Next() {
		var target rankArticleState
		if err := rows.Scan(&target.id, &target.feedID, &target.publishedAt); err != nil {
			return nil, fmt.Errorf("rank: scan target: %w", err)
		}
		targets = append(targets, target)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rank: read targets: %w", err)
	}
	return targets, nil
}

func (r *Ranker) loadClusterContext(ctx context.Context, articleIDs []int64) (map[int64]int64, map[int64]int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT sca.article_id, sca.cluster_id, sc.distinct_feed_count
		FROM story_cluster_articles sca
		JOIN story_clusters sc ON sc.id = sca.cluster_id
		WHERE sca.article_id = ANY($1::bigint[])`, articleIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("rank: load cluster membership: %w", err)
	}
	defer rows.Close()

	clusterByArticle := make(map[int64]int64, len(articleIDs))
	feedsByCluster := make(map[int64]int, len(articleIDs))
	for rows.Next() {
		var articleID, clusterID int64
		var distinctFeeds int
		if err := rows.Scan(&articleID, &clusterID, &distinctFeeds); err != nil {
			return nil, nil, fmt.Errorf("rank: scan cluster membership: %w", err)
		}
		clusterByArticle[articleID] = clusterID
		feedsByCluster[clusterID] = distinctFeeds
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("rank: read cluster membership: %w", err)
	}
	return clusterByArticle, feedsByCluster, nil
}

func (r *Ranker) loadExplicitFeedback(ctx context.Context, articleIDs, clusterIDs []int64) (map[int64]int16, map[int64]int16, error) {
	articleVotes, err := r.loadVotes(ctx, "article", articleIDs)
	if err != nil {
		return nil, nil, err
	}
	clusterVotes, err := r.loadVotes(ctx, "cluster", clusterIDs)
	if err != nil {
		return nil, nil, err
	}
	return articleVotes, clusterVotes, nil
}

func (r *Ranker) loadVotes(ctx context.Context, targetType string, targetIDs []int64) (map[int64]int16, error) {
	votes := make(map[int64]int16, len(targetIDs))
	if len(targetIDs) == 0 {
		return votes, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT target_id, value
		FROM feedback
		WHERE target_type = $1 AND target_id = ANY($2::bigint[])`, targetType, targetIDs)
	if err != nil {
		return nil, fmt.Errorf("rank: load %s feedback: %w", targetType, err)
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		var value int16
		if err := rows.Scan(&id, &value); err != nil {
			return nil, fmt.Errorf("rank: scan %s feedback: %w", targetType, err)
		}
		votes[id] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rank: read %s feedback: %w", targetType, err)
	}
	return votes, nil
}

func (r *Ranker) loadTopicScores(ctx context.Context, articleIDs []int64) (map[int64]float64, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT at.article_id,
		       COALESCE(
		           SUM(f.value::float8 * at.confidence::float8) /
		           NULLIF(SUM(at.confidence::float8), 0),
		           0)
		FROM article_topics at
		JOIN feedback f ON f.target_type = 'topic' AND f.target_id = at.topic_id
		WHERE at.article_id = ANY($1::bigint[])
		GROUP BY at.article_id`, articleIDs)
	if err != nil {
		return nil, fmt.Errorf("rank: load topic scores: %w", err)
	}
	defer rows.Close()

	scores := make(map[int64]float64)
	for rows.Next() {
		var articleID int64
		var score float64
		if err := rows.Scan(&articleID, &score); err != nil {
			return nil, fmt.Errorf("rank: scan topic score: %w", err)
		}
		scores[articleID] = score
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rank: read topic scores: %w", err)
	}
	return scores, nil
}

func (r *Ranker) loadArticleEmbeddings(ctx context.Context, articleIDs []int64) (map[int64][]float32, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT article_id, embedding::text
		FROM article_embeddings
		WHERE model = $1 AND article_id = ANY($2::bigint[])`, r.embedModel, articleIDs)
	if err != nil {
		return nil, fmt.Errorf("rank: load article embeddings: %w", err)
	}
	defer rows.Close()

	vectors := make(map[int64][]float32, len(articleIDs))
	for rows.Next() {
		var articleID int64
		var encoded string
		if err := rows.Scan(&articleID, &encoded); err != nil {
			return nil, fmt.Errorf("rank: scan article embedding: %w", err)
		}
		vector, err := rankParseVector(encoded)
		if err != nil {
			return nil, fmt.Errorf("rank: parse article embedding %d: %w", articleID, err)
		}
		vectors[articleID] = vector
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rank: read article embeddings: %w", err)
	}
	return vectors, nil
}

func (r *Ranker) loadFeedbackSources(ctx context.Context) ([]rankFeedbackSource, error) {
	sources := make([]rankFeedbackSource, 0)

	rows, err := r.pool.Query(ctx, `
		SELECT f.value, f.created_at, ae.embedding::text
		FROM feedback f
		JOIN article_embeddings ae
		  ON ae.article_id = f.target_id AND ae.model = $1
		WHERE f.target_type = 'article'`, r.embedModel)
	if err != nil {
		return nil, fmt.Errorf("rank: load article feedback vectors: %w", err)
	}
	for rows.Next() {
		var source rankFeedbackSource
		var encoded string
		if err := rows.Scan(&source.value, &source.createdAt, &encoded); err != nil {
			rows.Close()
			return nil, fmt.Errorf("rank: scan article feedback vector: %w", err)
		}
		source.vector, err = rankParseVector(encoded)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("rank: parse article feedback vector: %w", err)
		}
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("rank: read article feedback vectors: %w", err)
	}
	rows.Close()

	rows, err = r.pool.Query(ctx, `
		SELECT f.value, f.created_at, sc.centroid::text
		FROM feedback f
		JOIN story_clusters sc ON sc.id = f.target_id
		WHERE f.target_type = 'cluster'
		  AND sc.embedding_model = $1
		  AND sc.centroid IS NOT NULL`, r.embedModel)
	if err != nil {
		return nil, fmt.Errorf("rank: load cluster feedback vectors: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var source rankFeedbackSource
		var encoded string
		if err := rows.Scan(&source.value, &source.createdAt, &encoded); err != nil {
			return nil, fmt.Errorf("rank: scan cluster feedback vector: %w", err)
		}
		source.vector, err = rankParseVector(encoded)
		if err != nil {
			return nil, fmt.Errorf("rank: parse cluster feedback vector: %w", err)
		}
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rank: read cluster feedback vectors: %w", err)
	}
	return sources, nil
}

func (r *Ranker) upsertScores(ctx context.Context, rows []rankScoreRow) error {
	batch := &pgx.Batch{}
	for _, row := range rows {
		batch.Queue(`
			INSERT INTO article_scores (article_id, affinity_score, is_dimmed, updated_at)
			VALUES ($1, $2, $3, now())
			ON CONFLICT (article_id) DO UPDATE
			SET affinity_score = EXCLUDED.affinity_score,
			    is_dimmed = EXCLUDED.is_dimmed,
			    updated_at = EXCLUDED.updated_at`,
			row.articleID, row.affinity, row.dimmed)
	}
	results := r.pool.SendBatch(ctx, batch)
	for range rows {
		if _, err := results.Exec(); err != nil {
			_ = results.Close()
			return fmt.Errorf("rank: upsert article_scores: %w", err)
		}
	}
	if err := results.Close(); err != nil {
		return fmt.Errorf("rank: close article_scores batch: %w", err)
	}
	return nil
}

func rankEmbedScore(target []float32, sources []rankFeedbackSource, now time.Time) float64 {
	if len(target) == 0 {
		return 0
	}

	var positive, negative []rankCandidate
	for _, source := range sources {
		if len(source.vector) != len(target) {
			continue
		}
		sim := rankCosineSimilarity(target, source.vector)
		if sim < rankSimilarityFloor {
			continue
		}
		ageDays := now.Sub(source.createdAt).Hours() / 24
		if ageDays < 0 {
			ageDays = 0
		}
		candidate := rankCandidate{
			sim:          sim,
			contribution: sim * math.Exp(-ageDays/rankFeedbackHalfLifeDays),
		}
		if source.value > 0 {
			positive = append(positive, candidate)
		} else {
			negative = append(negative, candidate)
		}
	}

	sort.Slice(positive, func(i, j int) bool { return positive[i].sim > positive[j].sim })
	sort.Slice(negative, func(i, j int) bool { return negative[i].sim > negative[j].sim })

	return rankMeanTop(positive) - rankMeanTop(negative)
}

func rankMeanTop(candidates []rankCandidate) float64 {
	n := len(candidates)
	if n > rankTopFeedbackSources {
		n = rankTopFeedbackSources
	}
	if n == 0 {
		return 0
	}
	sum := 0.0
	for i := 0; i < n; i++ {
		sum += candidates[i].contribution
	}
	return sum / float64(n)
}

func rankClamp(value float64) float64 {
	if value > 1 {
		return 1
	}
	if value < -1 {
		return -1
	}
	return value
}

func rankCosineSimilarity(a, b []float32) float64 {
	var dot, normA, normB float64
	for i := range a {
		av := float64(a[i])
		bv := float64(b[i])
		dot += av * bv
		normA += av * av
		normB += bv * bv
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func rankParseVector(encoded string) ([]float32, error) {
	encoded = strings.TrimSpace(encoded)
	encoded = strings.TrimPrefix(encoded, "[")
	encoded = strings.TrimSuffix(encoded, "]")
	if encoded == "" {
		return nil, nil
	}
	parts := strings.Split(encoded, ",")
	vector := make([]float32, len(parts))
	for i, part := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(part), 32)
		if err != nil {
			return nil, fmt.Errorf("parse component %d: %w", i, err)
		}
		vector[i] = float32(value)
	}
	return vector, nil
}
