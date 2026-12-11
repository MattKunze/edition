package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/social"
)

// linkReadabilityStateChars bounds the extracted text sent to the decider.
const linkReadabilityStateChars = 1200

// LinkReadabilityGate confirms that articles promoted from social links
// point at readable written content. Hydration already fetched the page, so
// the gate assesses one article per cheap decider call and deletes
// below-threshold promotions before embedding and topic assignment run.
// It never assesses saved articles or non-social feeds, and it fails open
// (keep) on decider infrastructure errors.
type LinkReadabilityGate struct {
	db        *db.DB
	decider   model.Decider
	prompts   model.PromptResolver
	model     string
	threshold float64
}

// NewLinkReadabilityGate builds a gate using deciderModel for the System One
// call and threshold as the keep cutoff (defaulting to 0.65 when unset,
// mirroring the topic decider).
func NewLinkReadabilityGate(d *db.DB, decider model.Decider, prompts model.PromptResolver, deciderModel string, threshold float64) *LinkReadabilityGate {
	if threshold <= 0 {
		threshold = 0.65
	}
	return &LinkReadabilityGate{db: d, decider: decider, prompts: prompts, model: deciderModel, threshold: threshold}
}

// AssessArticle reports whether the promoted article should stay collected.
// Missing articles, saved articles, and non-social feed articles are always
// kept. A confident negative verdict deletes the article; ON DELETE CASCADE
// removes its attachments, topics, cluster members, embeddings, scores, and
// feedback. Decider errors return keep=true alongside the error so callers
// can log and fail open.
func (g *LinkReadabilityGate) AssessArticle(ctx context.Context, articleID int64) (bool, error) {
	var feedKind, articleURL, title, description, extracted, status string
	var isSaved bool
	err := g.db.QueryRow(ctx, `
		SELECT f.kind, a.is_saved, a.url, a.title,
			CASE WHEN json_valid(COALESCE(a.source_meta, 'null'))
				THEN COALESCE(json_extract(a.source_meta, '$.description'), '')
				ELSE '' END,
			COALESCE(a.extracted_text, ''), a.extraction_status
		FROM articles a JOIN feeds f ON f.id = a.feed_id
		WHERE a.id = ?`, articleID).
		Scan(&feedKind, &isSaved, &articleURL, &title, &description, &extracted, &status)
	if errors.Is(err, db.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return true, fmt.Errorf("load article %d for readability gate: %w", articleID, err)
	}
	if feedKind != "social" || isSaved {
		return true, nil
	}

	state := buildLinkReadabilityState(articleURL, title, description, extracted, status)
	instruction := ""
	if prompt, ok := model.DefaultPrompt(model.PromptSocialLinkReadability); ok {
		instruction = prompt
	}
	if g.prompts != nil {
		if resolved, rerr := g.prompts.ResolvePrompt(ctx, model.PromptSocialLinkReadability); rerr == nil && strings.TrimSpace(resolved) != "" {
			instruction = resolved
		}
	}
	scores, derr := g.decider.Decide(ctx, g.model, state, map[string]string{"readable": instruction})
	if derr != nil {
		return true, fmt.Errorf("readability decider for article %d: %w", articleID, derr)
	}
	if scores["readable"] >= g.threshold {
		return true, nil
	}
	if _, err := g.db.Exec(ctx, `DELETE FROM articles WHERE id = ?`, articleID); err != nil {
		return true, fmt.Errorf("delete non-readable article %d: %w", articleID, err)
	}
	return false, nil
}

// ReassessUnreadBatch runs the gate over up to limit unread social articles
// with id greater than cursor and returns the next cursor plus how many
// articles were assessed and removed. The backfill job chains this until
// assessed reaches zero.
func (g *LinkReadabilityGate) ReassessUnreadBatch(ctx context.Context, cursor int64, limit int) (next int64, assessed, removed int, err error) {
	rows, err := g.db.Query(ctx, `
		SELECT a.id FROM articles a JOIN feeds f ON f.id = a.feed_id
		WHERE f.kind = 'social' AND a.is_read = 0 AND a.is_saved = 0 AND a.id > ?
		ORDER BY a.id LIMIT ?`, cursor, limit)
	if err != nil {
		return cursor, 0, 0, fmt.Errorf("load unread social articles: %w", err)
	}
	ids := make([]int64, 0, limit)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return cursor, 0, 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return cursor, 0, 0, err
	}
	rows.Close()
	for _, id := range ids {
		keep, aerr := g.AssessArticle(ctx, id)
		assessed++
		next = id
		if aerr != nil {
			// Fail open on this article but keep draining the batch.
			continue
		}
		if !keep {
			removed++
		}
	}
	return next, assessed, removed, nil
}

// RemoveNonContentSocialArticles deletes every unsaved social-feed article
// whose URL matches the static non-content deny rules. It is the one-time
// backfill's deterministic pass and shares IsNonContentLinkURL with ingest so
// the rules never drift. It runs with or without AI configured.
func RemoveNonContentSocialArticles(ctx context.Context, d *db.DB) (int64, error) {
	rows, err := d.Query(ctx, `
		SELECT a.id, a.url FROM articles a JOIN feeds f ON f.id = a.feed_id
		WHERE f.kind = 'social' AND a.is_saved = 0`)
	if err != nil {
		return 0, fmt.Errorf("load social articles for backfill: %w", err)
	}
	type target struct {
		id  int64
		url string
	}
	targets := make([]target, 0, 128)
	for rows.Next() {
		var tgt target
		if err := rows.Scan(&tgt.id, &tgt.url); err != nil {
			rows.Close()
			return 0, err
		}
		if social.IsNonContentLinkURL(tgt.url) {
			targets = append(targets, tgt)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	var removed int64
	for _, tgt := range targets {
		if _, err := d.Exec(ctx, `DELETE FROM articles WHERE id = ?`, tgt.id); err != nil {
			return removed, fmt.Errorf("delete non-content article %d: %w", tgt.id, err)
		}
		removed++
	}
	return removed, nil
}

// buildLinkReadabilityState renders the decider state for one promoted link.
func buildLinkReadabilityState(articleURL, title, description, extracted, status string) string {
	domain := ""
	if u, err := url.Parse(strings.TrimSpace(articleURL)); err == nil {
		domain = strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	}
	var b strings.Builder
	b.WriteString("Shared link\n")
	fmt.Fprintf(&b, "URL: %s\n", strings.TrimSpace(articleURL))
	fmt.Fprintf(&b, "Domain: %s\n", domain)
	fmt.Fprintf(&b, "Title: %s\n", strings.TrimSpace(title))
	if d := strings.TrimSpace(description); d != "" {
		fmt.Fprintf(&b, "Description: %s\n", d)
	}
	fmt.Fprintf(&b, "Extraction: %s\n", strings.TrimSpace(status))
	if text := strings.TrimSpace(extracted); text != "" {
		runes := []rune(text)
		if len(runes) > linkReadabilityStateChars {
			runes = runes[:linkReadabilityStateChars]
		}
		fmt.Fprintf(&b, "Extracted text (first %d chars): %s\n", linkReadabilityStateChars, string(runes))
	}
	return b.String()
}
