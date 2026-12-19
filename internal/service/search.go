package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

const (
	searchDefaultLimit = 20
	searchMaxLimit     = 100
	searchMinSim       = 0.25
	searchRRFK         = 60.0
)

// SearchService searches the article archive with SQLite FTS5, live vector
// similarity, or Reciprocal Rank Fusion of both.
type SearchService struct {
	db         *db.DB
	embedder   model.Embedder
	embedModel string
	stream     *StreamService
}

// NewSearchService returns a SearchService backed by d. embedder may be nil,
// which disables semantic search and makes hybrid requests fall back to FTS.
func NewSearchService(d *db.DB, embedder model.Embedder, embedModel string, stream *StreamService) *SearchService {
	if stream == nil {
		stream = NewStreamService(d)
	}
	return &SearchService{db: d, embedder: embedder, embedModel: embedModel, stream: stream}
}

// Search runs one validated search request and hydrates the ranked articles.
func (s *SearchService) Search(ctx context.Context, q model.SearchQuery) (*model.SearchResponse, error) {
	query := strings.TrimSpace(q.Query)
	if query == "" {
		return nil, ErrInvalidInput
	}

	mode := strings.ToLower(strings.TrimSpace(q.Mode))
	switch mode {
	case "":
		mode = "hybrid"
	case "hybrid", "fts", "semantic":
	default:
		return nil, ErrInvalidInput
	}

	scope := strings.ToLower(strings.TrimSpace(q.Scope))
	switch scope {
	case "":
		scope = "all"
	case "all", "topic", "feed", "saved", "social":
	default:
		return nil, ErrInvalidInput
	}
	if (scope == "topic" || scope == "feed") && q.ScopeID <= 0 {
		return nil, ErrInvalidInput
	}

	filter := strings.ToLower(strings.TrimSpace(q.Filter))
	switch filter {
	case "":
		filter = "all"
	case "all", "unread":
	default:
		return nil, ErrInvalidInput
	}

	if q.Limit < 0 {
		return nil, ErrInvalidInput
	}
	limit := q.Limit
	if limit == 0 {
		limit = searchDefaultLimit
	} else if limit > searchMaxLimit {
		limit = searchMaxLimit
	}

	available := s.embedder != nil && s.embedModel != ""
	if mode == "semantic" && !available {
		return nil, ErrUnavailable
	}
	effective := mode
	if mode == "hybrid" && !available {
		effective = "fts"
	}

	q = model.SearchQuery{Query: query, Mode: mode, Scope: scope, ScopeID: q.ScopeID, Filter: filter, Limit: limit}
	resp := &model.SearchResponse{
		Query:             query,
		Mode:              mode,
		EffectiveMode:     effective,
		Scope:             scope,
		ScopeID:           q.ScopeID,
		Filter:            filter,
		SemanticAvailable: available,
		Items:             []model.SearchHit{},
	}

	var ftsHits, semHits []searchRanked
	var err error
	switch effective {
	case "fts":
		ftsHits, err = s.searchFTS(ctx, q, limit)
	case "semantic":
		semHits, err = s.searchSemantic(ctx, q, limit)
	case "hybrid":
		ftsHits, err = s.searchFTS(ctx, q, limit)
		if err == nil {
			semHits, err = s.searchSemantic(ctx, q, limit)
		}
	}
	if err != nil {
		return nil, err
	}

	type fusedHit struct {
		id         int64
		score      float64
		similarity *float64
		matchType  string
	}
	byID := make(map[int64]*fusedHit)
	ensure := func(id int64) *fusedHit {
		hit, ok := byID[id]
		if !ok {
			hit = &fusedHit{id: id}
			byID[id] = hit
		}
		return hit
	}

	switch effective {
	case "fts":
		for _, leg := range ftsHits {
			hit := ensure(leg.articleID)
			hit.score = leg.score
			hit.matchType = "fts"
		}
	case "semantic":
		for _, leg := range semHits {
			hit := ensure(leg.articleID)
			hit.score = leg.score
			similarity := leg.similarity
			hit.similarity = &similarity
			hit.matchType = "semantic"
		}
	case "hybrid":
		for i, leg := range ftsHits {
			hit := ensure(leg.articleID)
			hit.score += 1.0 / (searchRRFK + float64(i+1))
			switch hit.matchType {
			case "semantic":
				hit.matchType = "both"
			case "":
				hit.matchType = "fts"
			}
		}
		for i, leg := range semHits {
			hit := ensure(leg.articleID)
			hit.score += 1.0 / (searchRRFK + float64(i+1))
			similarity := leg.similarity
			hit.similarity = &similarity
			switch hit.matchType {
			case "fts":
				hit.matchType = "both"
			case "":
				hit.matchType = "semantic"
			}
		}
	}

	if len(byID) == 0 {
		return resp, nil
	}

	ids := make([]int64, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	articles, err := s.hydrateSearchArticles(ctx, ids)
	if err != nil {
		return nil, err
	}

	type hydratedHit struct {
		fused   *fusedHit
		article model.Article
	}
	items := make([]hydratedHit, 0, len(byID))
	for _, hit := range byID {
		article, ok := articles[hit.id]
		if !ok {
			continue
		}
		items = append(items, hydratedHit{fused: hit, article: article})
	}
	sort.Slice(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if left.fused.score != right.fused.score {
			return left.fused.score > right.fused.score
		}
		if !left.article.PublishedAt.Equal(right.article.PublishedAt) {
			return left.article.PublishedAt.After(right.article.PublishedAt)
		}
		return left.article.ID > right.article.ID
	})
	if len(items) > limit {
		items = items[:limit]
	}
	for _, item := range items {
		resp.Items = append(resp.Items, model.SearchHit{
			Article:    item.article,
			Score:      item.fused.score,
			Similarity: item.fused.similarity,
			MatchType:  item.fused.matchType,
		})
	}
	return resp, nil
}

// searchRanked is one leg's ordered result.
type searchRanked struct {
	articleID  int64
	score      float64
	similarity float64
}

// searchScopeConditions builds the WHERE predicates shared by the FTS and
// semantic legs. Unlike StreamService (which fetches story clusters separately
// and excludes cluster members from its standalone query), archive search
// returns articles directly and includes clustered articles and saved bookmarks.
func (s *SearchService) searchScopeConditions(ctx context.Context, builder *statementBuilder, q model.SearchQuery) ([]string, error) {
	conditions := make([]string, 0, 4)
	switch q.Scope {
	case "all":
		// Search the entire archive: standalone, clustered, and saved articles.
	case "topic":
		conditions = append(conditions,
			"f.kind != 'manual'",
			"EXISTS (SELECT 1 FROM article_topics at WHERE at.article_id = a.id AND at.topic_id = "+builder.arg(q.ScopeID)+")")
	case "social":
		conditions = append(conditions, "f.kind != 'manual'", socialArticleMatchSQL)
	case "feed":
		socialLinkPlat, err := s.stream.feedSocialLinkPlatform(ctx, q.ScopeID)
		if err != nil {
			return nil, err
		}
		if socialLinkPlat != "" {
			conditions = append(conditions, "f.kind != 'manual'", platformLinkFeedPredicateSQL("a"))
			builder.arg(q.ScopeID)
			builder.arg(socialLinkPlat)
		} else {
			conditions = append(conditions, "f.kind != 'manual'", "a.feed_id = "+builder.arg(q.ScopeID))
		}
	case "saved":
		conditions = append(conditions, "a.is_saved = true")
	}
	if q.Filter == "unread" {
		conditions = append(conditions, "NOT a.is_read")
	}
	return conditions, nil
}

// searchFTS runs the SQLite FTS5 leg ordered by bm25 relevance.
func (s *SearchService) searchFTS(ctx context.Context, q model.SearchQuery, limit int) ([]searchRanked, error) {
	fts := db.FormatFTSQuery(q.Query)
	if fts == "" {
		return nil, nil
	}
	builder := &statementBuilder{}
	conditions, err := s.searchScopeConditions(ctx, builder, q)
	if err != nil {
		return nil, err
	}
	whereExtra := ""
	if len(conditions) > 0 {
		whereExtra = "\n  AND " + strings.Join(conditions, "\n  AND ")
	}
	sql := `SELECT a.id, bm25(articles_fts)
FROM articles_fts
JOIN articles a ON a.id = articles_fts.rowid
JOIN feeds f ON f.id = a.feed_id
WHERE articles_fts MATCH ?` + whereExtra + `
ORDER BY bm25(articles_fts) ASC, a.published_at DESC, a.id DESC
LIMIT ?`
	args := make([]any, 0, len(builder.args)+2)
	args = append(args, fts)
	args = append(args, builder.args...)
	args = append(args, limit)

	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("search fts: %w", err)
	}
	defer rows.Close()

	hits := make([]searchRanked, 0, limit)
	for rows.Next() {
		var id int64
		var bm25 float64
		if err := rows.Scan(&id, &bm25); err != nil {
			return nil, fmt.Errorf("scan search fts: %w", err)
		}
		hits = append(hits, searchRanked{articleID: id, score: -bm25})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate search fts: %w", err)
	}
	return hits, nil
}

// searchSemantic embeds the query, scans the live vector index, and filters
// the matches to the requested scope and read filter.
func (s *SearchService) searchSemantic(ctx context.Context, q model.SearchQuery, limit int) ([]searchRanked, error) {
	vectors, err := s.embedder.Embed(ctx, s.embedModel, []string{q.Query})
	if err != nil {
		return nil, fmt.Errorf("embed search query: %w", err)
	}
	if len(vectors) == 0 || len(vectors[0]) == 0 {
		return nil, nil
	}

	candidateLimit := limit * 4
	if candidateLimit < 80 {
		candidateLimit = 80
	}
	matches, err := s.db.Vectors().SearchArticles(ctx, db.VectorSearchQuery{
		Model:            s.embedModel,
		Query:            vectors[0],
		Limit:            candidateLimit,
		MinSimilarity:    searchMinSim,
		HasMinSimilarity: true,
	})
	if err != nil {
		return nil, fmt.Errorf("search semantic vectors: %w", err)
	}
	if len(matches) == 0 {
		return nil, nil
	}

	ids := make([]int64, len(matches))
	for i, match := range matches {
		ids[i] = match.ArticleID
	}
	builder := &statementBuilder{}
	conditions, err := s.searchScopeConditions(ctx, builder, q)
	if err != nil {
		return nil, err
	}
	whereExtra := ""
	if len(conditions) > 0 {
		whereExtra = "\n  AND " + strings.Join(conditions, "\n  AND ")
	}
	sql := `SELECT a.id
FROM articles a
JOIN feeds f ON f.id = a.feed_id
WHERE a.id IN (SELECT value FROM json_each(?))` + whereExtra
	args := make([]any, 0, len(builder.args)+1)
	args = append(args, db.JSONInt64s(ids))
	args = append(args, builder.args...)

	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("filter semantic search scope: %w", err)
	}
	defer rows.Close()

	allowed := make(map[int64]struct{}, len(matches))
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan semantic search scope: %w", err)
		}
		allowed[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate semantic search scope: %w", err)
	}

	hits := make([]searchRanked, 0, limit)
	for _, match := range matches {
		if _, ok := allowed[match.ArticleID]; !ok {
			continue
		}
		hits = append(hits, searchRanked{
			articleID:  match.ArticleID,
			score:      match.Similarity,
			similarity: match.Similarity,
		})
		if len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

// hydrateSearchArticles loads full articles plus the stream snippet/preview
// and topic badges for the matched article IDs.
func (s *SearchService) hydrateSearchArticles(ctx context.Context, ids []int64) (map[int64]model.Article, error) {
	articles := make(map[int64]model.Article, len(ids))
	if len(ids) == 0 {
		return articles, nil
	}
	rows, err := s.db.Query(ctx, articleSelectSQL+`
WHERE a.id IN (SELECT value FROM json_each(?))`, db.JSONInt64s(ids))
	if err != nil {
		return nil, fmt.Errorf("hydrate search articles: %w", err)
	}
	for rows.Next() {
		article, err := scanArticle(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan search article: %w", err)
		}
		article.Snippet = searchSnippet(article)
		article.PreviewHTML = searchPreviewHTML(article)
		articles[article.ID] = article
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate search articles: %w", err)
	}
	rows.Close()

	topics, err := s.stream.loadArticleTopics(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, article := range articles {
		article.Topics = topics[id]
		articles[id] = article
	}
	return articles, nil
}

// searchSnippet matches the stream projection's bounded text excerpt.
func searchSnippet(article model.Article) string {
	body := strings.TrimSpace(article.ContentText)
	if body == "" {
		body = strings.TrimSpace(article.ExtractedText)
	}
	runes := []rune(body)
	if len(runes) > 360 {
		return string(runes[:360])
	}
	return body
}

// searchPreviewHTML matches the stream projection's size-bounded preview.
func searchPreviewHTML(article model.Article) string {
	if len([]rune(strings.TrimSpace(article.ContentText))) <= 500 && len(article.ContentHTML) <= 4096 {
		return article.ContentHTML
	}
	return ""
}
