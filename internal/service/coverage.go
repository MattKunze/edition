package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"github.com/obra/edition/internal/model"
)

const (
	// coverageVectorLimit bounds the HNSW neighbor scan.
	coverageVectorLimit = 40
	// coverageCandidateLimit bounds distinct prior stories after collapsing
	// duplicate clusters.
	coverageCandidateLimit = 20
	// coverageDeciderThreshold is the System One probability needed to keep a
	// candidate.
	coverageDeciderThreshold = 0.65
	// coverageResultLimit caps the expandable panel, which is a backstory
	// timeline rather than a second reading stream.
	coverageResultLimit = 8
	// coverageDeciderWorkers bounds parallel System One requests for one
	// interactive lookup.
	coverageDeciderWorkers = 6
	// coverageDeciderTimeout bounds the whole decider pass so an expanding
	// card never waits on LunaRoute indefinitely.
	coverageDeciderTimeout = 30 * time.Second
	// coverageExcerptRunes bounds article text sent to the embedder and the
	// decider.
	coverageExcerptRunes = 400
)

// CoverageService finds earlier coverage for a story cluster or standalone
// article. Results are computed on demand from the HNSW-indexed
// article_embeddings archive, filtered by a System One decider, and cached in
// Postgres for a day.
type CoverageService struct {
	pool         *pgxpool.Pool
	embedder     model.Embedder
	decider      model.Decider
	embedModel   string
	deciderModel string
}

// NewCoverageService returns a CoverageService. embedder and decider may be
// nil: a missing decider falls back to the vector similarity floor, and a
// missing embedder leaves unembedded articles with empty coverage.
func NewCoverageService(pool *pgxpool.Pool, embedder model.Embedder, decider model.Decider, embedModel, deciderModel string) *CoverageService {
	return &CoverageService{
		pool:         pool,
		embedder:     embedder,
		decider:      decider,
		embedModel:   embedModel,
		deciderModel: deciderModel,
	}
}

// coverageTarget is the reference vector and timestamp used to look backward.
type coverageTarget struct {
	refTime time.Time
	vector  []float32
	exclude []int64
	title   string
	excerpt string
}

// coverageHit is one raw neighbor row before historical clusters collapse.
type coverageHit struct {
	articleID   int64
	clusterID   int64
	title       string
	feedTitle   string
	url         string
	snippet     string
	publishedAt time.Time
	isRead      bool
	similarity  float64
}

// coverageCluster is the collapsed metadata for a historical story cluster.
type coverageCluster struct {
	headline        string
	lastPublishedAt time.Time
	sourceCount     int
	isRead          bool
}

// GetClusterPreviousCoverage returns earlier coverage for a story cluster.
// refresh bypasses the 24-hour cache. A cluster without any member embedding
// for the configured model returns an empty, uncached result rather than an
// error, because the archive backfill may not have reached it yet.
func (s *CoverageService) GetClusterPreviousCoverage(ctx context.Context, clusterID int64, refresh bool) (*model.PreviousCoverage, error) {
	if cached, err := s.cachedCoverage(ctx, "cluster", clusterID, refresh); err != nil {
		return nil, err
	} else if cached != nil {
		return cached, nil
	}

	target, err := s.clusterTarget(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if len(target.vector) == 0 {
		return s.emptyCoverage(ctx)
	}
	return s.buildCoverage(ctx, "cluster", clusterID, target)
}

// GetArticlePreviousCoverage returns earlier coverage for a standalone
// article. refresh bypasses the 24-hour cache.
func (s *CoverageService) GetArticlePreviousCoverage(ctx context.Context, articleID int64, refresh bool) (*model.PreviousCoverage, error) {
	if cached, err := s.cachedCoverage(ctx, "article", articleID, refresh); err != nil {
		return nil, err
	} else if cached != nil {
		return cached, nil
	}

	target, err := s.articleTarget(ctx, articleID)
	if err != nil {
		return nil, err
	}
	if len(target.vector) == 0 {
		return s.emptyCoverage(ctx)
	}
	return s.buildCoverage(ctx, "article", articleID, target)
}

// cachedCoverage returns the stored result when it is fresh and was computed
// with the configured embedding model. EmbeddedCoveragePct is recomputed on
// hits so the archive progress note stays current during backfill.
func (s *CoverageService) cachedCoverage(ctx context.Context, targetType string, targetID int64, refresh bool) (*model.PreviousCoverage, error) {
	if refresh {
		return nil, nil
	}
	var raw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT items_json
		FROM previous_coverage_cache
		WHERE target_type = $1 AND target_id = $2 AND embedding_model = $3
			AND generated_at >= now() - interval '24 hours'`,
		targetType, targetID, s.embedModel).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load %s %d previous coverage cache: %w", targetType, targetID, err)
	}

	items := make([]model.PreviousCoverageItem, 0)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("decode %s %d previous coverage cache: %w", targetType, targetID, err)
		}
	}
	if items == nil {
		items = make([]model.PreviousCoverageItem, 0)
	}
	pct, err := s.embeddedCoveragePct(ctx)
	if err != nil {
		return nil, err
	}
	return &model.PreviousCoverage{Items: items, Cached: true, EmbeddedCoveragePct: pct}, nil
}

// clusterTarget resolves the cluster's reference vector. A stored centroid is
// only trusted when it came from the configured embedding model; otherwise a
// stale centroid from a retired model would point the HNSW scan at unrelated
// articles, so the member embeddings are averaged and normalized instead.
func (s *CoverageService) clusterTarget(ctx context.Context, clusterID int64) (coverageTarget, error) {
	var (
		storedModel    string
		centroidText   string
		centroidDims   int
		firstPublished time.Time
		headline       string
		overviewMD     string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(embedding_model, ''), COALESCE(centroid::text, ''),
			COALESCE(centroid_dims, 0), first_published_at, headline,
			COALESCE(overview_md, '')
		FROM story_clusters
		WHERE id = $1`, clusterID).Scan(
		&storedModel, &centroidText, &centroidDims, &firstPublished,
		&headline, &overviewMD)
	if errors.Is(err, pgx.ErrNoRows) {
		return coverageTarget{}, ErrNotFound
	}
	if err != nil {
		return coverageTarget{}, fmt.Errorf("load cluster %d for previous coverage: %w", clusterID, err)
	}

	target := coverageTarget{
		refTime: firstPublished,
		title:   headline,
		excerpt: coverageTruncate(overviewMD, coverageExcerptRunes),
	}

	rows, err := s.pool.Query(ctx, `
		SELECT sca.article_id, COALESCE(e.embedding::text, '')
		FROM story_cluster_articles sca
		LEFT JOIN article_embeddings e
			ON e.article_id = sca.article_id AND e.model = $2
		WHERE sca.cluster_id = $1
		ORDER BY sca.article_id`, clusterID, s.embedModel)
	if err != nil {
		return coverageTarget{}, fmt.Errorf("load cluster %d member embeddings: %w", clusterID, err)
	}
	defer rows.Close()

	vectors := make([][]float32, 0, 8)
	for rows.Next() {
		var (
			articleID int64
			embedding string
		)
		if err := rows.Scan(&articleID, &embedding); err != nil {
			return coverageTarget{}, fmt.Errorf("scan cluster %d member embedding: %w", clusterID, err)
		}
		target.exclude = append(target.exclude, articleID)
		if vec := coverageParseVector(embedding); len(vec) > 0 {
			vectors = append(vectors, vec)
		}
	}
	if err := rows.Err(); err != nil {
		return coverageTarget{}, fmt.Errorf("iterate cluster %d member embeddings: %w", clusterID, err)
	}

	if storedModel == s.embedModel && centroidText != "" {
		centroid := coverageParseVector(centroidText)
		if len(centroid) > 0 && (centroidDims == 0 || centroidDims == len(centroid)) {
			target.vector = centroid
			return target, nil
		}
	}
	target.vector = coverageMeanVector(vectors)
	return target, nil
}

// articleTarget resolves an article's reference vector. When the article has
// no embedding for the configured model and an embedder is available, it
// embeds the title and excerpt on demand and stores the result so later
// lookups and clustering can reuse it.
func (s *CoverageService) articleTarget(ctx context.Context, articleID int64) (coverageTarget, error) {
	var (
		title         string
		contentText   string
		extractedText string
		publishedAt   time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT title, COALESCE(content_text, ''), COALESCE(extracted_text, ''),
			published_at
		FROM articles
		WHERE id = $1`, articleID).Scan(
		&title, &contentText, &extractedText, &publishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return coverageTarget{}, ErrNotFound
	}
	if err != nil {
		return coverageTarget{}, fmt.Errorf("load article %d for previous coverage: %w", articleID, err)
	}

	target := coverageTarget{
		refTime: publishedAt,
		title:   title,
		excerpt: coverageTruncate(coverageBestBody(contentText, extractedText), coverageExcerptRunes),
		exclude: []int64{articleID},
	}

	var embeddingText string
	err = s.pool.QueryRow(ctx, `
		SELECT embedding::text
		FROM article_embeddings
		WHERE article_id = $1 AND model = $2`,
		articleID, s.embedModel).Scan(&embeddingText)
	switch {
	case err == nil:
		target.vector = coverageParseVector(embeddingText)
	case !errors.Is(err, pgx.ErrNoRows):
		return coverageTarget{}, fmt.Errorf("load article %d embedding: %w", articleID, err)
	case s.embedder != nil:
		inputs := []string{title + "\n" + target.excerpt}
		vectors, embedErr := s.embedder.Embed(ctx, s.embedModel, inputs)
		if embedErr != nil {
			return coverageTarget{}, fmt.Errorf("embed article %d for previous coverage: %w", articleID, embedErr)
		}
		if len(vectors) > 0 && len(vectors[0]) > 0 {
			target.vector = vectors[0]
			if _, upsertErr := s.pool.Exec(ctx, `
				INSERT INTO article_embeddings (article_id, model, dims, embedding)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (article_id, model) DO UPDATE
				SET dims = EXCLUDED.dims, embedding = EXCLUDED.embedding,
					created_at = now()`,
				articleID, s.embedModel, len(target.vector),
				pgvector.NewVector(target.vector)); upsertErr != nil {
				return coverageTarget{}, fmt.Errorf("store article %d embedding: %w", articleID, upsertErr)
			}
		}
	}

	// Exclude same-cluster siblings so a companion post cannot masquerade as
	// prior coverage.
	siblings, err := s.clusterSiblings(ctx, articleID)
	if err != nil {
		return coverageTarget{}, err
	}
	target.exclude = append(target.exclude, siblings...)
	return target, nil
}

// clusterSiblings returns every article in the same cluster as articleID,
// including articleID itself.
func (s *CoverageService) clusterSiblings(ctx context.Context, articleID int64) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT article_id
		FROM story_cluster_articles
		WHERE cluster_id = (
			SELECT cluster_id FROM story_cluster_articles WHERE article_id = $1
		)`, articleID)
	if err != nil {
		return nil, fmt.Errorf("load cluster siblings for article %d: %w", articleID, err)
	}
	defer rows.Close()

	siblings := make([]int64, 0, 4)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan cluster sibling for article %d: %w", articleID, err)
		}
		siblings = append(siblings, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cluster siblings for article %d: %w", articleID, err)
	}
	return siblings, nil
}

// buildCoverage runs the vector scan, collapses historical clusters, applies
// the decider, and caches the final timeline.
func (s *CoverageService) buildCoverage(ctx context.Context, targetType string, targetID int64, target coverageTarget) (*model.PreviousCoverage, error) {
	hits, err := s.neighborHits(ctx, target)
	if err != nil {
		return nil, err
	}
	candidates, err := s.collapseHits(ctx, hits)
	if err != nil {
		return nil, err
	}
	items, err := s.keepRelevant(ctx, target, candidates)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		// An empty answer is not cached: the archive backfill may embed a
		// matching article moments later, and the UI already reports progress.
		// Drop any older cached answer so it cannot contradict this result.
		if _, err := s.pool.Exec(ctx, `
			DELETE FROM previous_coverage_cache
			WHERE target_type = $1 AND target_id = $2`,
			targetType, targetID); err != nil {
			return nil, fmt.Errorf("clear %s %d previous coverage cache: %w", targetType, targetID, err)
		}
		return s.emptyCoverage(ctx)
	}

	encoded, err := json.Marshal(items)
	if err != nil {
		return nil, fmt.Errorf("encode %s %d previous coverage: %w", targetType, targetID, err)
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO previous_coverage_cache (
			target_type, target_id, embedding_model, items_json, generated_at
		) VALUES ($1, $2, $3, $4::jsonb, now())
		ON CONFLICT (target_type, target_id) DO UPDATE
		SET embedding_model = EXCLUDED.embedding_model,
			items_json = EXCLUDED.items_json,
			generated_at = now()`,
		targetType, targetID, s.embedModel, string(encoded)); err != nil {
		return nil, fmt.Errorf("cache %s %d previous coverage: %w", targetType, targetID, err)
	}

	pct, err := s.embeddedCoveragePct(ctx)
	if err != nil {
		return nil, err
	}
	return &model.PreviousCoverage{Items: items, Cached: false, EmbeddedCoveragePct: pct}, nil
}

// neighborHits scans the top nearest earlier neighbors using the exact
// partial HNSW index expression for the vector's dimension. The 3584-dim
// model uses halfvec because pgvector's float32 HNSW index tops out at 2000
// dimensions.
func (s *CoverageService) neighborHits(ctx context.Context, target coverageTarget) ([]coverageHit, error) {
	query, args := coverageNeighborQuery(len(target.vector), s.embedModel, target.vector, target.refTime, target.exclude)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query previous coverage neighbors: %w", err)
	}
	defer rows.Close()

	hits := make([]coverageHit, 0, coverageVectorLimit)
	for rows.Next() {
		var hit coverageHit
		if err := rows.Scan(
			&hit.articleID, &hit.clusterID, &hit.title, &hit.url, &hit.feedTitle,
			&hit.snippet, &hit.publishedAt, &hit.isRead, &hit.similarity,
		); err != nil {
			return nil, fmt.Errorf("scan previous coverage neighbor: %w", err)
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate previous coverage neighbors: %w", err)
	}
	return hits, nil
}

// coverageNeighborQuery builds the HNSW-backed neighbor lookup. Each standard
// dimension uses the same cast expression as its partial index so the planner
// can walk the index in cosine order. The fallback keeps small test vectors
// working without a cast.
func coverageNeighborQuery(dims int, modelName string, vec []float32, refTime time.Time, exclude []int64) (string, []any) {
	const selectPrefix = `
SELECT a.id, COALESCE(sca.cluster_id, 0), a.title, a.url, COALESCE(f.title, ''),
	LEFT(COALESCE(NULLIF(btrim(a.content_text), ''), btrim(a.extracted_text), ''), 360),
	a.published_at, a.is_read, `
	const fromClause = `
FROM article_embeddings e
JOIN articles a ON a.id = e.article_id
JOIN feeds f ON f.id = a.feed_id
LEFT JOIN story_cluster_articles sca ON sca.article_id = a.id
WHERE e.model = $1`

	earlierFor := func(refParam, excludeParam string) string {
		return " AND a.published_at < " + refParam + "::timestamptz - interval '24 hours'" +
			" AND NOT (a.id = ANY(" + excludeParam + "::bigint[]))"
	}

	switch dims {
	case 1024:
		const expr = `(e.embedding::vector(1024)) <=> $2::vector(1024)`
		return selectPrefix + `1 - (` + expr + `)` + fromClause +
				` AND e.dims = 1024` + earlierFor("$3", "$4") +
				` AND ` + expr + ` <= 0.50` +
				` ORDER BY ` + expr + ` LIMIT 40`,
			[]any{modelName, pgvector.NewVector(vec), refTime, exclude}
	case 768:
		const expr = `(e.embedding::vector(768)) <=> $2::vector(768)`
		return selectPrefix + `1 - (` + expr + `)` + fromClause +
				` AND e.dims = 768` + earlierFor("$3", "$4") +
				` AND ` + expr + ` <= 0.50` +
				` ORDER BY ` + expr + ` LIMIT 40`,
			[]any{modelName, pgvector.NewVector(vec), refTime, exclude}
	case 3584:
		const expr = `(e.embedding::halfvec(3584)) <=> $2::halfvec(3584)`
		return selectPrefix + `1 - (` + expr + `)` + fromClause +
				` AND e.dims = 3584` + earlierFor("$3", "$4") +
				` AND ` + expr + ` <= 0.50` +
				` ORDER BY ` + expr + ` LIMIT 40`,
			[]any{modelName, pgvector.NewHalfVector(vec), refTime, exclude}
	default:
		const expr = `e.embedding <=> $3`
		return selectPrefix + `1 - (` + expr + `)` + fromClause +
				` AND e.dims = $2` + earlierFor("$4", "$5") +
				` AND ` + expr + ` <= 0.50` +
				` ORDER BY ` + expr + ` LIMIT 40`,
			[]any{modelName, dims, pgvector.NewVector(vec), refTime, exclude}
	}
}

// collapseHits keeps up to 20 distinct prior stories. Article hits from the
// same historical cluster collapse into one cluster item using the cluster's
// shared headline and read state, with the nearest hit supplying the lead URL
// and snippet.
func (s *CoverageService) collapseHits(ctx context.Context, hits []coverageHit) ([]model.PreviousCoverageItem, error) {
	clusterIDs := make([]int64, 0, len(hits))
	seenForQuery := make(map[int64]struct{}, len(hits))
	for _, hit := range hits {
		if hit.clusterID == 0 {
			continue
		}
		if _, ok := seenForQuery[hit.clusterID]; ok {
			continue
		}
		seenForQuery[hit.clusterID] = struct{}{}
		clusterIDs = append(clusterIDs, hit.clusterID)
	}

	clusters, err := s.loadCoverageClusters(ctx, clusterIDs)
	if err != nil {
		return nil, err
	}

	items := make([]model.PreviousCoverageItem, 0, coverageCandidateLimit)
	seenClusters := make(map[int64]struct{}, len(clusterIDs))
	for _, hit := range hits {
		if len(items) >= coverageCandidateLimit {
			break
		}
		if hit.clusterID != 0 {
			if _, ok := seenClusters[hit.clusterID]; ok {
				continue
			}
			seenClusters[hit.clusterID] = struct{}{}
			cluster, ok := clusters[hit.clusterID]
			if !ok {
				items = append(items, coverageArticleItem(hit))
				continue
			}
			items = append(items, model.PreviousCoverageItem{
				Kind:        "cluster",
				ID:          hit.clusterID,
				ArticleID:   hit.articleID,
				Headline:    cluster.headline,
				FeedTitle:   hit.feedTitle,
				SourceCount: cluster.sourceCount,
				URL:         hit.url,
				Snippet:     hit.snippet,
				PublishedAt: cluster.lastPublishedAt,
				IsRead:      cluster.isRead,
				Confidence:  hit.similarity,
			})
			continue
		}
		items = append(items, coverageArticleItem(hit))
	}
	return items, nil
}

func coverageArticleItem(hit coverageHit) model.PreviousCoverageItem {
	return model.PreviousCoverageItem{
		Kind:        "article",
		ID:          hit.articleID,
		ArticleID:   hit.articleID,
		Headline:    hit.title,
		FeedTitle:   hit.feedTitle,
		SourceCount: 1,
		URL:         hit.url,
		Snippet:     hit.snippet,
		PublishedAt: hit.publishedAt,
		IsRead:      hit.isRead,
		Confidence:  hit.similarity,
	}
}

// loadCoverageClusters loads the shared headline, last publication time,
// distinct source count, and aggregate read state for collapsed clusters.
func (s *CoverageService) loadCoverageClusters(ctx context.Context, clusterIDs []int64) (map[int64]coverageCluster, error) {
	clusters := make(map[int64]coverageCluster, len(clusterIDs))
	if len(clusterIDs) == 0 {
		return clusters, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT sc.id, sc.headline, sc.last_published_at,
			(SELECT count(DISTINCT a.feed_id)::int
			 FROM story_cluster_articles sca
			 JOIN articles a ON a.id = sca.article_id
			 WHERE sca.cluster_id = sc.id),
			NOT EXISTS (
				SELECT 1
				FROM story_cluster_articles sca
				JOIN articles a ON a.id = sca.article_id
				WHERE sca.cluster_id = sc.id AND NOT a.is_read
			)
		FROM story_clusters sc
		WHERE sc.id = ANY($1::bigint[])`, clusterIDs)
	if err != nil {
		return nil, fmt.Errorf("load previous coverage clusters: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id      int64
			cluster coverageCluster
		)
		if err := rows.Scan(&id, &cluster.headline, &cluster.lastPublishedAt,
			&cluster.sourceCount, &cluster.isRead); err != nil {
			return nil, fmt.Errorf("scan previous coverage cluster: %w", err)
		}
		clusters[id] = cluster
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate previous coverage clusters: %w", err)
	}
	return clusters, nil
}

// keepRelevant applies the System One filter and returns the newest-first
// capped backstory timeline. Without a decider, the vector similarity itself
// must clear the threshold.
func (s *CoverageService) keepRelevant(ctx context.Context, target coverageTarget, candidates []model.PreviousCoverageItem) ([]model.PreviousCoverageItem, error) {
	if len(candidates) == 0 {
		return []model.PreviousCoverageItem{}, nil
	}

	kept := make([]model.PreviousCoverageItem, 0, len(candidates))
	if s.decider == nil {
		for _, candidate := range candidates {
			if candidate.Confidence >= coverageDeciderThreshold {
				kept = append(kept, candidate)
			}
		}
	} else {
		var err error
		kept, err = s.decideCandidates(ctx, target, candidates)
		if err != nil {
			return nil, err
		}
	}

	sort.SliceStable(kept, func(i, j int) bool {
		if !kept[i].PublishedAt.Equal(kept[j].PublishedAt) {
			return kept[i].PublishedAt.After(kept[j].PublishedAt)
		}
		return kept[i].Confidence > kept[j].Confidence
	})
	if len(kept) > coverageResultLimit {
		kept = kept[:coverageResultLimit]
	}
	return kept, nil
}

const coverageDecisionPrompt = "Does this earlier article provide relevant background or previous coverage " +
	"about the same company, product, person, or ongoing issue as the current story?"

// decideCandidates runs the bounded parallel decider pass. A failed individual
// call is treated as a rejection so one flaky request cannot blank the panel;
// if every call fails, the error is reported instead of silently returning an
// empty timeline.
func (s *CoverageService) decideCandidates(ctx context.Context, target coverageTarget, candidates []model.PreviousCoverageItem) ([]model.PreviousCoverageItem, error) {
	decideCtx, cancel := context.WithTimeout(ctx, coverageDeciderTimeout)
	defer cancel()

	scores := make([]float64, len(candidates))
	errs := make([]error, len(candidates))
	workers := coverageDeciderWorkers
	if len(candidates) < workers {
		workers = len(candidates)
	}
	semaphore := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range candidates {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
			case <-decideCtx.Done():
				errs[index] = decideCtx.Err()
				return
			}
			defer func() { <-semaphore }()
			if err := decideCtx.Err(); err != nil {
				errs[index] = err
				return
			}
			scores[index], errs[index] = s.decideCandidate(decideCtx, target, candidates[index])
		}(i)
	}
	wg.Wait()

	kept := make([]model.PreviousCoverageItem, 0, len(candidates))
	var firstErr error
	failures := 0
	for i, candidate := range candidates {
		if errs[i] != nil {
			failures++
			if firstErr == nil {
				firstErr = errs[i]
			}
			continue
		}
		if scores[i] >= coverageDeciderThreshold {
			candidate.Confidence = scores[i]
			kept = append(kept, candidate)
		}
	}
	if failures == len(candidates) && firstErr != nil {
		return nil, fmt.Errorf("decide previous coverage: %w", firstErr)
	}
	return kept, nil
}

func (s *CoverageService) decideCandidate(ctx context.Context, target coverageTarget, candidate model.PreviousCoverageItem) (float64, error) {
	state := coverageDecisionState(target, candidate)
	scores, err := s.decider.Decide(ctx, s.deciderModel, state, map[string]string{
		"candidate": coverageDecisionPrompt,
	})
	if err != nil {
		return 0, err
	}
	return scores["candidate"], nil
}

func coverageDecisionState(target coverageTarget, candidate model.PreviousCoverageItem) string {
	var state strings.Builder
	state.WriteString("Current story\n")
	fmt.Fprintf(&state, "Title: %s\n", target.title)
	if target.excerpt != "" {
		fmt.Fprintf(&state, "Excerpt: %s\n", target.excerpt)
	}
	state.WriteString("\nEarlier item\n")
	fmt.Fprintf(&state, "Type: %s\n", candidate.Kind)
	fmt.Fprintf(&state, "Title: %s\n", candidate.Headline)
	if candidate.FeedTitle != "" {
		fmt.Fprintf(&state, "Feed: %s\n", candidate.FeedTitle)
	}
	if candidate.Snippet != "" {
		fmt.Fprintf(&state, "Excerpt: %s\n", candidate.Snippet)
	}
	return state.String()
}

// embeddedCoveragePct reports how much of the archive has an embedding for the
// configured model, rounded to a whole percent.
func (s *CoverageService) embeddedCoveragePct(ctx context.Context) (int, error) {
	var total, embedded int64
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM articles),
			(SELECT count(DISTINCT article_id) FROM article_embeddings WHERE model = $1)`,
		s.embedModel).Scan(&total, &embedded)
	if err != nil {
		return 0, fmt.Errorf("count embedded archive coverage: %w", err)
	}
	if total == 0 {
		return 0, nil
	}
	pct := int(math.Round(100 * float64(embedded) / float64(total)))
	if pct > 100 {
		pct = 100
	}
	if pct < 0 {
		pct = 0
	}
	return pct, nil
}

func (s *CoverageService) emptyCoverage(ctx context.Context) (*model.PreviousCoverage, error) {
	pct, err := s.embeddedCoveragePct(ctx)
	if err != nil {
		return nil, err
	}
	return &model.PreviousCoverage{
		Items:               []model.PreviousCoverageItem{},
		Cached:              false,
		EmbeddedCoveragePct: pct,
	}, nil
}

// coverageParseVector parses pgvector's text representation. An empty or
// malformed value yields nil so callers can fall back safely.
func coverageParseVector(text string) []float32 {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var vec pgvector.Vector
	if err := vec.Parse(text); err != nil {
		return nil
	}
	return vec.Slice()
}

// coverageMeanVector averages same-dimension vectors and L2-normalizes the
// result, matching how story centroids are built.
func coverageMeanVector(vectors [][]float32) []float32 {
	if len(vectors) == 0 {
		return nil
	}
	dims := len(vectors[0])
	if dims == 0 {
		return nil
	}
	mean := make([]float64, dims)
	count := 0
	for _, vec := range vectors {
		if len(vec) != dims {
			continue
		}
		for i, value := range vec {
			mean[i] += float64(value)
		}
		count++
	}
	if count == 0 {
		return nil
	}

	var sumSquares float64
	for i := range mean {
		mean[i] /= float64(count)
		sumSquares += mean[i] * mean[i]
	}
	if sumSquares == 0 {
		return nil
	}
	norm := math.Sqrt(sumSquares)
	normalized := make([]float32, dims)
	for i, value := range mean {
		normalized[i] = float32(value / norm)
	}
	return normalized
}

func coverageBestBody(contentText, extractedText string) string {
	if body := strings.TrimSpace(contentText); body != "" {
		return body
	}
	return strings.TrimSpace(extractedText)
}

func coverageTruncate(text string, limit int) string {
	text = strings.TrimSpace(text)
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
