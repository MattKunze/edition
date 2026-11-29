package db_test

import (
	"strings"
	"testing"

	"github.com/obra/edition/internal/db"
)

func TestMigrateCreatesEditionsAndPreviousCoverageTables(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()

	pool := db.NewTestPool(t)

	var editionID int64
	var cadence string
	var sourceArticleCount int
	if err := pool.QueryRow(ctx, `
		INSERT INTO editions (title, period_start, period_end, summary_md, summary_html)
		VALUES ('Morning Edition',
		        '2026-11-27T00:00:00Z', '2026-11-29T00:00:00Z',
		        'Front page blurb.', '<p>Front page blurb.</p>')
		RETURNING id, cadence, source_article_count`).
		Scan(&editionID, &cadence, &sourceArticleCount); err != nil {
		t.Fatalf("insert edition: %v", err)
	}
	if cadence != "edition" {
		t.Errorf("editions.cadence default = %q, want edition", cadence)
	}
	if sourceArticleCount != 0 {
		t.Errorf("editions.source_article_count default = %d, want 0", sourceArticleCount)
	}

	topicID := queryRow(t, ctx, pool, `
		INSERT INTO topics (slug, name, description)
		VALUES ('photography', 'Photography Gear', 'Cameras and lenses')
		RETURNING id`)

	var briefID int64
	var topicSource string
	var sortOrder, storyCount int
	var citedArticleIDs []int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO edition_topic_briefs
			(edition_id, topic_id, topic_name, topic_slug, summary_md, summary_html)
		VALUES ($1, $2, 'Photography Gear', 'photography', 'Brief md.', '<p>Brief html.</p>')
		RETURNING id, topic_source, sort_order, story_count, cited_article_ids`,
		editionID, topicID).
		Scan(&briefID, &topicSource, &sortOrder, &storyCount, &citedArticleIDs); err != nil {
		t.Fatalf("insert edition topic brief: %v", err)
	}
	if topicSource != "auto" {
		t.Errorf("edition_topic_briefs.topic_source default = %q, want auto", topicSource)
	}
	if sortOrder != 0 {
		t.Errorf("edition_topic_briefs.sort_order default = %d, want 0", sortOrder)
	}
	if storyCount != 0 {
		t.Errorf("edition_topic_briefs.story_count default = %d, want 0", storyCount)
	}
	if len(citedArticleIDs) != 0 {
		t.Errorf("edition_topic_briefs.cited_article_ids default = %v, want empty", citedArticleIDs)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM topics WHERE id = $1`, topicID); err != nil {
		t.Fatalf("delete topic: %v", err)
	}

	var briefEditionID int64
	var briefTopicID *int64
	var topicName, topicSlug string
	if err := pool.QueryRow(ctx, `
		SELECT edition_id, topic_id, topic_name, topic_slug
		FROM edition_topic_briefs WHERE id = $1`, briefID).
		Scan(&briefEditionID, &briefTopicID, &topicName, &topicSlug); err != nil {
		t.Fatalf("read edition topic brief after topic delete: %v", err)
	}
	if briefEditionID != editionID {
		t.Errorf("edition_topic_briefs.edition_id = %d, want %d", briefEditionID, editionID)
	}
	if briefTopicID != nil {
		t.Errorf("edition_topic_briefs.topic_id = %d after topic delete, want NULL", *briefTopicID)
	}
	if topicName != "Photography Gear" || topicSlug != "photography" {
		t.Errorf("brief snapshot after topic delete = (%q, %q), want (Photography Gear, photography)",
			topicName, topicSlug)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO editions (cadence, title, period_start, period_end, summary_md, summary_html)
		VALUES ('hourly', 'Bad cadence', now(), now(), 'md', 'html')`); err == nil {
		t.Error("editions accepted cadence 'hourly', want CHECK violation")
	} else if !strings.Contains(err.Error(), "editions_cadence_check") {
		t.Errorf("editions cadence error = %q, want it to name editions_cadence_check", err)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('cluster', $1, 'emb-qwen3', '[]'::jsonb)`, editionID); err != nil {
		t.Fatalf("insert previous coverage cache row: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('article', $1, 'emb-qwen3', '[]'::jsonb)`, editionID); err != nil {
		t.Fatalf("insert previous coverage cache article row: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('cluster', $1, 'emb-qwen3', '[]'::jsonb)`, editionID); err == nil {
		t.Error("previous_coverage_cache accepted duplicate (target_type, target_id), want PK violation")
	} else if !strings.Contains(err.Error(), "previous_coverage_cache_pkey") {
		t.Errorf("previous coverage duplicate error = %q, want it to name previous_coverage_cache_pkey", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('topic', 1, 'emb-qwen3', '[]'::jsonb)`); err == nil {
		t.Error("previous_coverage_cache accepted target_type 'topic', want CHECK violation")
	} else if !strings.Contains(err.Error(), "previous_coverage_target_check") {
		t.Errorf("previous coverage target_type error = %q, want it to name previous_coverage_target_check", err)
	}

	for _, name := range []string{"idx_editions_cadence_period", "idx_edition_topic_briefs_edition"} {
		var exists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_indexes
				WHERE schemaname = current_schema() AND indexname = $1
			)`, name).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", name, err)
		}
		if !exists {
			t.Errorf("index %s missing", name)
		}
	}
}
