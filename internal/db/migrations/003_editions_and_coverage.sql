-- Dated Front Page editions, immutable per-topic briefs, and the Previous
-- Coverage result cache. Cadence reserves daily/weekly/monthly for future
-- roll-ups that reuse the same tables and reader UI.

CREATE TABLE editions (
    id BIGSERIAL PRIMARY KEY,
    cadence TEXT NOT NULL DEFAULT 'edition'
        CONSTRAINT editions_cadence_check CHECK (cadence IN ('edition', 'daily', 'weekly', 'monthly')),
    title TEXT NOT NULL,
    period_start TIMESTAMPTZ NOT NULL,
    period_end TIMESTAMPTZ NOT NULL,
    summary_md TEXT NOT NULL,
    summary_html TEXT NOT NULL,
    source_article_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_editions_cadence_period ON editions (cadence, period_end DESC, id DESC);

CREATE TABLE edition_topic_briefs (
    id BIGSERIAL PRIMARY KEY,
    edition_id BIGINT NOT NULL REFERENCES editions(id) ON DELETE CASCADE,
    topic_id BIGINT REFERENCES topics(id) ON DELETE SET NULL,
    topic_name TEXT NOT NULL,
    topic_slug TEXT NOT NULL,
    topic_source TEXT NOT NULL DEFAULT 'auto',
    sort_order INT NOT NULL DEFAULT 0,
    summary_md TEXT NOT NULL,
    summary_html TEXT NOT NULL,
    cited_article_ids BIGINT[] NOT NULL DEFAULT '{}',
    story_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_edition_topic_briefs_edition ON edition_topic_briefs (edition_id, sort_order, id);

CREATE TABLE previous_coverage_cache (
    target_type TEXT NOT NULL
        CONSTRAINT previous_coverage_target_check CHECK (target_type IN ('cluster', 'article')),
    target_id BIGINT NOT NULL,
    embedding_model TEXT NOT NULL,
    items_json JSONB NOT NULL,
    generated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (target_type, target_id)
);
