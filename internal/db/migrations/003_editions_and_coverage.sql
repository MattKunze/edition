-- Dated Front Page editions, immutable per-topic briefs, and the Previous
-- Coverage result cache. Cadence reserves daily/weekly/monthly for future
-- roll-ups that reuse the same tables and reader UI.

CREATE TABLE editions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	cadence TEXT NOT NULL DEFAULT 'edition'
		CONSTRAINT editions_cadence_check CHECK (cadence IN ('edition', 'daily', 'weekly', 'monthly')),
	title TEXT NOT NULL,
	period_start TEXT NOT NULL,
	period_end TEXT NOT NULL,
	summary_md TEXT NOT NULL,
	summary_html TEXT NOT NULL,
	source_article_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX idx_editions_cadence_period ON editions (cadence, period_end DESC, id DESC);

CREATE TABLE edition_topic_briefs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	edition_id INTEGER NOT NULL REFERENCES editions(id) ON DELETE CASCADE,
	topic_id INTEGER REFERENCES topics(id) ON DELETE SET NULL,
	topic_name TEXT NOT NULL,
	topic_slug TEXT NOT NULL,
	topic_source TEXT NOT NULL DEFAULT 'auto',
	sort_order INTEGER NOT NULL DEFAULT 0,
	summary_md TEXT NOT NULL,
	summary_html TEXT NOT NULL,
	cited_article_ids TEXT NOT NULL DEFAULT '[]',
	story_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX idx_edition_topic_briefs_edition ON edition_topic_briefs (edition_id, sort_order, id);

CREATE TABLE previous_coverage_cache (
	target_type TEXT NOT NULL
		CONSTRAINT previous_coverage_target_check CHECK (target_type IN ('cluster', 'article')),
	target_id INTEGER NOT NULL,
	embedding_model TEXT NOT NULL,
	items_json TEXT NOT NULL,
	generated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	PRIMARY KEY (target_type, target_id)
);
