package db_test

import (
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
)

func TestMigrateCreatesEditionsAndPreviousCoverageTables(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()

	d := db.NewTestDB(t)

	var editionID int64
	var cadence string
	var sourceArticleCount int
	var editionCreatedAt string
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO editions (title, period_start, period_end, summary_md, summary_html)
		VALUES ('Morning Edition', ?, ?, 'Front page blurb.', '<p>Front page blurb.</p>')
		RETURNING id, cadence, source_article_count, created_at`,
		db.FormatTime(time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)),
		db.FormatTime(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))).
		Scan(&editionID, &cadence, &sourceArticleCount, &editionCreatedAt); err != nil {
		t.Fatalf("insert edition: %v", err)
	}
	if cadence != "edition" {
		t.Errorf("editions.cadence default = %q, want edition", cadence)
	}
	if sourceArticleCount != 0 {
		t.Errorf("editions.source_article_count default = %d, want 0", sourceArticleCount)
	}
	if len(editionCreatedAt) != 30 {
		t.Errorf("editions.created_at length = %d, want 30", len(editionCreatedAt))
	}

	var topicID int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO topics (slug, name, description)
		VALUES ('photography', 'Photography Gear', 'Cameras and lenses')
		RETURNING id`).Scan(&topicID); err != nil {
		t.Fatalf("insert topic: %v", err)
	}

	var briefID int64
	var topicSource, topicName, topicSlug string
	var sortOrder, storyCount int
	var citedArticleIDs []int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO edition_topic_briefs
			(edition_id, topic_id, topic_name, topic_slug, summary_md, summary_html)
		VALUES (?, ?, 'Photography Gear', 'photography', 'Brief md.', '<p>Brief html.</p>')
		RETURNING id, topic_source, sort_order, story_count, cited_article_ids`,
		editionID, topicID).
		Scan(&briefID, &topicSource, &sortOrder, &storyCount, db.ScanInt64Slice(&citedArticleIDs)); err != nil {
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
	if citedArticleIDs == nil {
		t.Fatal("edition_topic_briefs.cited_article_ids scanned as nil, want non-nil empty slice")
	}
	if len(citedArticleIDs) != 0 {
		t.Errorf("edition_topic_briefs.cited_article_ids default = %v, want empty", citedArticleIDs)
	}

	// JSON-encoded cited IDs round-trip through the scanner.
	cited := []int64{3, 1, 2}
	if _, err := d.Exec(ctx,
		`UPDATE edition_topic_briefs SET cited_article_ids = ? WHERE id = ?`,
		db.JSONInt64s(cited), briefID); err != nil {
		t.Fatalf("update cited_article_ids: %v", err)
	}
	citedArticleIDs = nil
	if err := d.QueryRow(ctx,
		`SELECT cited_article_ids FROM edition_topic_briefs WHERE id = ?`, briefID).
		Scan(db.ScanInt64Slice(&citedArticleIDs)); err != nil {
		t.Fatalf("scan cited_article_ids: %v", err)
	}
	if len(citedArticleIDs) != 3 || citedArticleIDs[0] != 3 || citedArticleIDs[1] != 1 || citedArticleIDs[2] != 2 {
		t.Errorf("cited_article_ids = %v, want [3 1 2]", citedArticleIDs)
	}

	// Deleting the topic nulls topic_id but preserves the snapshot text.
	if _, err := d.Exec(ctx, `DELETE FROM topics WHERE id = ?`, topicID); err != nil {
		t.Fatalf("delete topic: %v", err)
	}

	var briefEditionID int64
	var briefTopicID *int64
	if err := d.QueryRow(ctx, `
		SELECT edition_id, topic_id, topic_name, topic_slug
		FROM edition_topic_briefs WHERE id = ?`, briefID).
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

	// CHECK constraint on cadence.
	_, err := d.Exec(ctx, `
		INSERT INTO editions (cadence, title, period_start, period_end, summary_md, summary_html)
		VALUES ('hourly', 'Bad cadence', ?, ?, 'md', 'html')`, db.Now(), db.Now())
	if err == nil {
		t.Fatal("editions accepted cadence 'hourly'")
	}
	if !db.IsCheckViolation(err) {
		t.Errorf("editions cadence error = %v, want check violation", err)
	}

	// Previous coverage cache: valid inserts, composite primary key, enum check.
	if _, err := d.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('cluster', ?, 'emb-qwen3', '[]')`, editionID); err != nil {
		t.Fatalf("insert previous coverage cluster row: %v", err)
	}
	if _, err := d.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('article', ?, 'emb-qwen3', '[]')`, editionID); err != nil {
		t.Fatalf("insert previous coverage article row: %v", err)
	}
	_, err = d.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('cluster', ?, 'emb-qwen3', '[]')`, editionID)
	if err == nil {
		t.Fatal("previous_coverage_cache accepted a duplicate primary key")
	}
	if !db.IsUniqueViolation(err) {
		t.Errorf("previous coverage duplicate error = %v, want unique violation", err)
	}
	_, err = d.Exec(ctx, `
		INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('topic', 1, 'emb-qwen3', '[]')`)
	if err == nil {
		t.Fatal("previous_coverage_cache accepted target_type 'topic'")
	}
	if !db.IsCheckViolation(err) {
		t.Errorf("previous coverage target_type error = %v, want check violation", err)
	}

	// Deleting an edition cascades to its briefs.
	if _, err := d.Exec(ctx, `DELETE FROM editions WHERE id = ?`, editionID); err != nil {
		t.Fatalf("delete edition: %v", err)
	}
	if got := queryInt64(t, ctx, d,
		`SELECT count(*) FROM edition_topic_briefs WHERE edition_id = ?`, editionID); got != 0 {
		t.Errorf("edition_topic_briefs after edition delete = %d, want 0", got)
	}

	for _, name := range []string{"idx_editions_cadence_period", "idx_edition_topic_briefs_edition"} {
		if got := queryInt64(t, ctx, d,
			`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, name); got != 1 {
			t.Errorf("index %s missing", name)
		}
	}
}
