package clustering

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

var socialURLRegexp = regexp.MustCompile(`https?://\S+`)

// SocialClusterConfig configures Phase 2 linkless social post embedding, story
// matching, and topic assignment.
type SocialClusterConfig struct {
	EmbedModel      string
	DeciderModel    string
	SimThreshold    float32
	DecideThreshold float64
	WindowHours     int
}

// SocialClusterer embeds substantive linkless social posts from followed
// accounts and matches them onto story clusters, articles, and topics.
type SocialClusterer struct {
	db       *db.DB
	embedder model.Embedder
	decider  model.Decider
	prompts  model.PromptResolver
	cfg      SocialClusterConfig
}

// NewSocialClusterer returns a SocialClusterer with default thresholds applied.
func NewSocialClusterer(d *db.DB, embedder model.Embedder, decider model.Decider, prompts model.PromptResolver, cfg SocialClusterConfig) *SocialClusterer {
	if cfg.SimThreshold <= 0 {
		cfg.SimThreshold = 0.62
	}
	if cfg.DecideThreshold <= 0 {
		cfg.DecideThreshold = 0.72
	}
	if cfg.WindowHours <= 0 {
		cfg.WindowHours = 72
	}
	return &SocialClusterer{db: d, embedder: embedder, decider: decider, prompts: prompts, cfg: cfg}
}

type socialPost struct {
	id, authorID                                       int64
	platform, sourceKind, authorName, text, quotedText string
	replyRoot, mod                                     string
	isReply                                            int
	postedAt                                           time.Time
	vector                                             []float32
}

func isAdmissibleSocialSourceKind(kind string) bool {
	switch kind {
	case "following", "list", "mentions", "replies", "bookmarks", "profile":
		return true
	default:
		return false
	}
}

type socialCand struct {
	kind, title, excerpt string
	id                   int64
	sim                  float64
}

func (p socialPost) header() string {
	if strings.TrimSpace(p.quotedText) != "" {
		return fmt.Sprintf("Author: %s\nPost: %s\nQuoted: %s", p.authorName, p.text, p.quotedText)
	}
	return fmt.Sprintf("Author: %s\nPost: %s", p.authorName, p.text)
}

func (c *SocialClusterer) loadPost(ctx context.Context, socialPostID int64, needVec bool) (socialPost, bool, error) {
	post := socialPost{id: socialPostID}
	var displayName, handle string
	var isFollowed, muted int
	err := c.db.QueryRow(ctx, `SELECT sp.platform, sp.author_id, sp.text, sp.quoted_text, sp.reply_root_remote_id,
		sp.is_reply, sp.source_kind, sp.posted_at, sa.display_name, sa.handle, sa.is_followed, sa.muted
		FROM social_posts sp JOIN social_accounts sa ON sa.id = sp.author_id WHERE sp.id = ?`, socialPostID,
	).Scan(&post.platform, &post.authorID, &post.text, &post.quotedText, &post.replyRoot,
		&post.isReply, &post.sourceKind, db.ScanTime(&post.postedAt), &displayName, &handle, &isFollowed, &muted)
	if errors.Is(err, db.ErrNoRows) {
		return post, false, fmt.Errorf("social post %d not found", socialPostID)
	}
	if err != nil || muted != 0 || (isFollowed == 0 && !isAdmissibleSocialSourceKind(post.sourceKind)) {
		return post, false, err
	}
	if post.authorName = displayName; post.authorName == "" {
		post.authorName = handle
	}
	if !needVec {
		return post, true, nil
	}
	var blob []byte
	err = c.db.QueryRow(ctx, `SELECT model, vector FROM social_post_embeddings
		WHERE social_post_id = ? AND (? = '' OR model = ?) ORDER BY created_at DESC LIMIT 1`,
		socialPostID, c.cfg.EmbedModel, c.cfg.EmbedModel).Scan(&post.mod, &blob)
	if err == nil {
		post.vector, err = db.DecodeVector(blob)
	} else if errors.Is(err, db.ErrNoRows) {
		return post, false, nil
	}
	return post, err == nil && len(post.vector) > 0, err
}

// EmbedPost filters out noisy or non-followed social posts, embeds surviving
// posts, and stores vectors strictly in social_post_embeddings.
func (c *SocialClusterer) EmbedPost(ctx context.Context, socialPostID int64) error {
	post, ok, err := c.loadPost(ctx, socialPostID, false)
	if err != nil || !ok {
		return err
	}
	cleanLen := func(s string) int {
		return utf8.RuneCountInString(strings.TrimSpace(socialURLRegexp.ReplaceAllString(s, "")))
	}
	if cleanLen(post.text)+cleanLen(post.quotedText) < 50 {
		return nil
	}
	bypassReplyRoot := post.sourceKind == "mentions" || post.sourceKind == "replies"
	if post.isReply != 0 && !bypassReplyRoot {
		var rootAuthorID, rootFollowed, rootMuted int64
		if strings.TrimSpace(post.replyRoot) == "" || c.db.QueryRow(ctx, `SELECT root.author_id, ra.is_followed, ra.muted
			FROM social_posts root JOIN social_accounts ra ON ra.id = root.author_id
			WHERE root.platform = ? AND root.remote_id = ? LIMIT 1`, post.platform, post.replyRoot,
		).Scan(&rootAuthorID, &rootFollowed, &rootMuted) != nil || (rootAuthorID != post.authorID && (rootFollowed == 0 || rootMuted != 0)) {
			return nil
		}
	}
	if c.embedder == nil {
		return errors.New("social embedder is nil")
	}
	vectors, err := c.embedder.Embed(ctx, c.cfg.EmbedModel, []string{
		fmt.Sprintf("Author: %s\nPost: %s\nQuoted: %s", post.authorName, post.text, post.quotedText),
	})
	if err != nil {
		return fmt.Errorf("embed social post %d: %w", socialPostID, err)
	} else if len(vectors) != 1 || len(vectors[0]) == 0 {
		return fmt.Errorf("embedder returned invalid vector for social post %d", socialPostID)
	}
	_, err = c.db.Exec(ctx, `INSERT INTO social_post_embeddings (social_post_id, model, dims, vector, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (social_post_id, model) DO UPDATE SET dims = excluded.dims, vector = excluded.vector, created_at = excluded.created_at`,
		socialPostID, c.cfg.EmbedModel, len(vectors[0]), db.EncodeVector(vectors[0]), db.Now())
	return err
}

// ClusterPost matches an embedded social post onto the best active story
// cluster or standalone article within the time window.
func (c *SocialClusterer) ClusterPost(ctx context.Context, socialPostID int64) error {
	post, ok, err := c.loadPost(ctx, socialPostID, true)
	if err != nil || !ok {
		return err
	}
	win := time.Duration(c.cfg.WindowHours) * time.Hour
	winStart, winEnd := post.postedAt.Add(-win), post.postedAt.Add(win)
	cands, err := c.clusterCandidates(ctx, post, winStart, winEnd)
	artCands, artErr := c.articleCandidates(ctx, post, winStart, winEnd)
	cands, err = append(cands, artCands...), errors.Join(err, artErr)
	if err != nil || len(cands) == 0 {
		return err
	}
	sort.Slice(cands, func(i, j int) bool {
		return cands[i].sim > cands[j].sim || (cands[i].sim == cands[j].sim &&
			(cands[i].kind < cands[j].kind || (cands[i].kind == cands[j].kind && cands[i].id < cands[j].id)))
	})
	if len(cands) > 5 {
		cands = cands[:5]
	}
	instruction := defaultPromptInstructions(model.PromptSocialStoryMatch)
	if c.prompts != nil {
		if instruction, err = c.prompts.ResolvePrompt(ctx, model.PromptSocialStoryMatch); err != nil {
			return fmt.Errorf("resolve social story match prompt: %w", err)
		}
	}
	state, prompts := "Social post\n"+post.header()+"\n\nCandidates\n", make(map[string]string, len(cands))
	for i, cand := range cands {
		state += fmt.Sprintf("Candidate %d (%s)\nTitle: %s\nExcerpt: %s\n\n", i+1, cand.kind, cand.title, cand.excerpt)
		prompts[fmt.Sprintf("cand_%d", i+1)] = fmt.Sprintf("%s\n\nEvaluate Candidate %d.", instruction, i+1)
	}
	scores, err := c.decide(ctx, state, prompts)
	if err != nil {
		return fmt.Errorf("decide story match for social post %d: %w", socialPostID, err)
	}
	bestIdx, bestScore := -1, 0.0
	for i := range cands {
		if s := scores[fmt.Sprintf("cand_%d", i+1)]; s >= c.cfg.DecideThreshold && s > bestScore {
			bestIdx, bestScore = i, s
		}
	}
	if bestIdx == -1 {
		return nil
	}
	best, col, vals := cands[bestIdx], "article_id", "?, ?, NULL"
	if best.kind == "cluster" {
		col, vals = "cluster_id", "?, NULL, ?"
	}
	_, err = c.db.Exec(ctx, fmt.Sprintf(`INSERT INTO social_post_attachments (social_post_id, article_id, cluster_id, canonical_url, match_kind, confidence, is_substantive)
		VALUES (%s, '', 'semantic', ?, 1) ON CONFLICT (social_post_id, %s) WHERE %s IS NOT NULL
		DO UPDATE SET confidence = MAX(social_post_attachments.confidence, excluded.confidence), is_substantive = 1`, vals, col, col),
		socialPostID, best.id, bestScore)
	return err
}

// AssignTopics evaluates an embedded social post against active auto topics
// (>= 0.35 cosine similarity) and active manual topics, updating social_post_topics.
func (c *SocialClusterer) AssignTopics(ctx context.Context, socialPostID int64) error {
	post, ok, err := c.loadPost(ctx, socialPostID, true)
	if err != nil || !ok {
		return err
	}
	cands, err := c.loadTopicCandidates(ctx, post.mod, post.vector)
	if err != nil {
		return err
	}
	if len(cands) == 0 {
		return c.replaceTopicAssignments(ctx, socialPostID, nil)
	}
	state, prompts := post.header()+"\n\nCandidate topics:\n", make(map[string]string, len(cands))
	for _, cand := range cands {
		desc, q := cand.Description, fmt.Sprintf("Does this social post belong in topic %s (%s)?", cand.Name, cand.Description)
		if cand.Source == "manual" {
			desc = "(custom topic): " + cand.criteria()
			q = fmt.Sprintf("Does this social post match the custom topic %q defined as: %s", cand.Name, cand.criteria())
		}
		state, prompts[cand.Slug] = state+fmt.Sprintf("- %s %s\n", cand.Name, desc), q
	}
	scores, err := c.decide(ctx, state, prompts)
	if err != nil {
		return fmt.Errorf("decide topics for social post %d: %w", socialPostID, err)
	}
	return c.replaceTopicAssignments(ctx, socialPostID, topicSelectAssignments(cands, scores, 0.65, 3))
}

func (c *SocialClusterer) decide(ctx context.Context, state string, prompts map[string]string) (map[string]float64, error) {
	if c.decider == nil {
		return nil, errors.New("social decider is nil")
	}
	return c.decider.Decide(ctx, c.cfg.DeciderModel, state, prompts)
}

func (c *SocialClusterer) clusterCandidates(ctx context.Context, post socialPost, winStart, winEnd time.Time) ([]socialCand, error) {
	rows, err := c.db.Query(ctx, `SELECT sc.id, sc.headline, sc.centroid, COALESCE(a.content_text, ''), COALESCE(a.extracted_text, '')
		FROM story_clusters sc
		LEFT JOIN articles a ON a.id = (SELECT sca.article_id FROM story_cluster_articles sca JOIN articles m ON m.id = sca.article_id
			WHERE sca.cluster_id = sc.id ORDER BY m.published_at DESC, m.id DESC LIMIT 1)
		LEFT JOIN feeds f ON f.id = a.feed_id
		WHERE sc.embedding_model = ? AND sc.centroid_dims = ? AND sc.centroid IS NOT NULL
			AND sc.last_published_at >= ? AND sc.last_published_at <= ? AND COALESCE(f.kind, '') != 'manual'`,
		post.mod, len(post.vector), db.FormatTime(winStart), db.FormatTime(winEnd))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cands []socialCand
	for rows.Next() {
		var id int64
		var headline, ct, et string
		var blob []byte
		if err := rows.Scan(&id, &headline, &blob, &ct, &et); err != nil {
			return nil, err
		}
		if centroid, err := db.DecodeVector(blob); err != nil {
			return nil, err
		} else if sim := db.CosineSimilarity(post.vector, centroid); sim >= float64(c.cfg.SimThreshold) {
			cands = append(cands, socialCand{kind: "cluster", id: id, title: headline, sim: sim, excerpt: storyTruncateRunes(storyBestBody(ct, et), 400)})
		}
	}
	return cands, rows.Err()
}

func (c *SocialClusterer) articleCandidates(ctx context.Context, post socialPost, winStart, winEnd time.Time) ([]socialCand, error) {
	excludeIDs := make(map[int64]struct{})
	cRows, err := c.db.Query(ctx, `SELECT sca.article_id FROM story_cluster_articles sca JOIN articles a ON a.id = sca.article_id
		WHERE a.published_at >= ? AND a.published_at <= ?`, db.FormatTime(winStart), db.FormatTime(winEnd))
	if err == nil {
		for cRows.Next() && err == nil {
			var id int64
			if err = cRows.Scan(&id); err == nil {
				excludeIDs[id] = struct{}{}
			}
		}
		err = errors.Join(err, cRows.Err(), cRows.Close())
	}
	if err != nil {
		return nil, err
	}
	matches, err := c.db.Vectors().SearchArticles(ctx, db.VectorSearchQuery{
		Model: post.mod, Query: post.vector, Limit: 10, HasMinSimilarity: true, MinSimilarity: float64(c.cfg.SimThreshold),
		PublishedAfter: &winStart, PublishedBefore: &winEnd, ExcludeIDs: excludeIDs,
	})
	if err != nil || len(matches) == 0 {
		return nil, err
	}
	simByID, matchIDs := make(map[int64]float64, len(matches)), make([]int64, len(matches))
	for i, m := range matches {
		matchIDs[i], simByID[m.ArticleID] = m.ArticleID, m.Similarity
	}
	rows, err := c.db.Query(ctx, `SELECT a.id, a.title, COALESCE(a.content_text, ''), COALESCE(a.extracted_text, '')
		FROM articles a JOIN feeds f ON f.id = a.feed_id WHERE a.id IN (SELECT value FROM json_each(?)) AND f.kind != 'manual'
			AND NOT EXISTS (SELECT 1 FROM story_cluster_articles sca WHERE sca.article_id = a.id)`, db.JSONInt64s(matchIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cands []socialCand
	for rows.Next() {
		var id int64
		var title, ct, et string
		if err := rows.Scan(&id, &title, &ct, &et); err != nil {
			return nil, err
		}
		cands = append(cands, socialCand{kind: "article", id: id, title: title, sim: simByID[id], excerpt: storyTruncateRunes(storyBestBody(ct, et), 400)})
	}
	return cands, rows.Err()
}

func (c *SocialClusterer) loadTopicCandidates(ctx context.Context, modelName string, vector []float32) ([]topicCandidate, error) {
	rows, err := c.db.Query(ctx, `SELECT id, slug, name, description, source, COALESCE(prompt, ''), centroid FROM topics
		WHERE status = 'active' AND ((source = 'auto' AND embedding_model = ? AND centroid_dims = ? AND centroid IS NOT NULL) OR source = 'manual')
		ORDER BY CASE source WHEN 'auto' THEN 0 ELSE 1 END, slug, id`, modelName, len(vector))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var auto, manual []topicCandidate
	for rows.Next() {
		var cand topicCandidate
		var blob []byte
		if err := rows.Scan(&cand.ID, &cand.Slug, &cand.Name, &cand.Description, &cand.Source, &cand.Prompt, &blob); err != nil {
			return nil, err
		}
		if cand.Source == "manual" {
			manual = append(manual, cand)
		} else if centroid, err := db.DecodeVector(blob); err != nil {
			return nil, err
		} else if sim := db.CosineSimilarity(vector, centroid); sim >= 0.35 {
			cand.Similarity, auto = sim, append(auto, cand)
		}
	}
	sort.Slice(auto, func(i, j int) bool { return topicCandidateLess(auto[i], auto[j]) })
	return append(auto, manual...), rows.Err()
}

func (c *SocialClusterer) replaceTopicAssignments(ctx context.Context, socialPostID int64, selected []topicAssignment) error {
	tx, err := c.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(ctx, `DELETE FROM social_post_topics WHERE social_post_id = ?`, socialPostID)
	for i, now := 0, db.Now(); err == nil && i < len(selected); i++ {
		_, err = tx.Exec(ctx, `INSERT INTO social_post_topics (social_post_id, topic_id, confidence, created_at) VALUES (?, ?, ?, ?)`,
			socialPostID, selected[i].TopicID, selected[i].Confidence, now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
