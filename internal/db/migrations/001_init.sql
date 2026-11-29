-- Edition initial schema (SQLite, modernc.org/sqlite).
--
-- Migrate runs this file inside a transaction. Timestamps are stored as
-- fixed-width UTC TEXT so lexicographic ordering equals chronological
-- ordering. Booleans are INTEGER 0/1. Vectors are little-endian float32 BLOB
-- arrays; the in-process VectorIndex quantizes them to int8 at load time.
-- Full-text search uses an external-content FTS5 table over articles.

CREATE TABLE categories (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT UNIQUE NOT NULL,
	freshrss_id INTEGER UNIQUE,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE feeds (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL DEFAULT 'rss'
		CONSTRAINT feeds_kind_check CHECK (kind IN ('rss', 'atom', 'jsonfeed', 'social', 'whatsapp', 'manual')),
	url TEXT UNIQUE NOT NULL,
	title TEXT NOT NULL,
	site_url TEXT,
	description TEXT,
	category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
	freshrss_id INTEGER UNIQUE,
	etag TEXT,
	last_modified TEXT,
	poll_interval_sec INTEGER NOT NULL DEFAULT 900,
	next_poll_at TEXT,
	last_polled_at TEXT,
	last_error TEXT,
	error_count INTEGER NOT NULL DEFAULT 0,
	paused INTEGER NOT NULL DEFAULT 0 CONSTRAINT feeds_paused_check CHECK (paused IN (0, 1))
);

CREATE TABLE articles (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	feed_id INTEGER NOT NULL REFERENCES feeds(id) ON DELETE CASCADE,
	guid TEXT NOT NULL,
	url TEXT NOT NULL,
	canonical_url TEXT,
	linked_urls TEXT NOT NULL DEFAULT '[]',
	title TEXT NOT NULL,
	author TEXT,
	content_html TEXT,
	content_text TEXT,
	extracted_html TEXT,
	extracted_text TEXT,
	extraction_status TEXT NOT NULL DEFAULT 'none'
		CONSTRAINT articles_extraction_status_check CHECK (extraction_status IN ('none', 'ok', 'failed', 'skipped')),
	source_meta TEXT,
	published_at TEXT NOT NULL,
	fetched_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	is_read INTEGER NOT NULL DEFAULT 0 CONSTRAINT articles_is_read_check CHECK (is_read IN (0, 1)),
	read_at TEXT,
	is_saved INTEGER NOT NULL DEFAULT 0 CONSTRAINT articles_is_saved_check CHECK (is_saved IN (0, 1)),
	saved_at TEXT,
	state_updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	freshrss_id INTEGER,
	UNIQUE (feed_id, guid)
);

CREATE INDEX idx_articles_unread_published ON articles (is_read, published_at DESC);
CREATE INDEX idx_articles_unread_fetched ON articles (is_read, fetched_at DESC);
CREATE INDEX idx_articles_state_updated ON articles (state_updated_at DESC);
CREATE INDEX idx_articles_feed_unread_published ON articles (feed_id, is_read, published_at DESC);
CREATE INDEX idx_articles_saved ON articles (is_saved, saved_at DESC) WHERE is_saved = 1;
CREATE INDEX idx_articles_canonical_url ON articles (canonical_url);

-- Normalized article links replace the Postgres TEXT[]/GIN index. The
-- triggers below keep article_links in sync with articles.linked_urls JSON.
CREATE TABLE article_links (
	article_id INTEGER NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
	url TEXT NOT NULL,
	PRIMARY KEY (article_id, url)
);

CREATE INDEX idx_article_links_url ON article_links (url);

CREATE TRIGGER articles_links_after_insert
AFTER INSERT ON articles
BEGIN
	INSERT OR IGNORE INTO article_links (article_id, url)
	SELECT new.id, je.value FROM json_each(new.linked_urls) AS je;
END;

CREATE TRIGGER articles_links_after_update
AFTER UPDATE OF linked_urls ON articles
BEGIN
	DELETE FROM article_links WHERE article_id = new.id;
	INSERT OR IGNORE INTO article_links (article_id, url)
	SELECT new.id, je.value FROM json_each(new.linked_urls) AS je;
END;

CREATE VIRTUAL TABLE articles_fts USING fts5(
	title,
	content_text,
	extracted_text,
	content='articles',
	content_rowid='id',
	tokenize='porter unicode61'
);

CREATE TRIGGER articles_fts_after_insert
AFTER INSERT ON articles
BEGIN
	INSERT INTO articles_fts (rowid, title, content_text, extracted_text)
	VALUES (
		new.id,
		coalesce(new.title, ''),
		coalesce(new.content_text, ''),
		coalesce(new.extracted_text, '')
	);
END;

CREATE TRIGGER articles_fts_after_delete
AFTER DELETE ON articles
BEGIN
	INSERT INTO articles_fts (articles_fts, rowid, title, content_text, extracted_text)
	VALUES (
		'delete',
		old.id,
		coalesce(old.title, ''),
		coalesce(old.content_text, ''),
		coalesce(old.extracted_text, '')
	);
END;

CREATE TRIGGER articles_fts_after_update
AFTER UPDATE OF title, content_text, extracted_text ON articles
BEGIN
	INSERT INTO articles_fts (articles_fts, rowid, title, content_text, extracted_text)
	VALUES (
		'delete',
		old.id,
		coalesce(old.title, ''),
		coalesce(old.content_text, ''),
		coalesce(old.extracted_text, '')
	);
	INSERT INTO articles_fts (rowid, title, content_text, extracted_text)
	VALUES (
		new.id,
		coalesce(new.title, ''),
		coalesce(new.content_text, ''),
		coalesce(new.extracted_text, '')
	);
END;

CREATE TABLE article_embeddings (
	article_id INTEGER NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
	model TEXT NOT NULL,
	dims INTEGER NOT NULL,
	embedding BLOB NOT NULL,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	PRIMARY KEY (article_id, model)
);

CREATE INDEX idx_article_embeddings_model_dims ON article_embeddings (model, dims);

-- Trigger-maintained per-(model, dims) counters. The vector index reads this
-- table with one primary-key lookup instead of scanning article_embeddings.
-- update_gen increments on every UPDATE or DELETE so an in-place embedding
-- change is detected even when MAX(rowid) and MAX(created_at) stay put.
CREATE TABLE article_embedding_stats (
	model TEXT NOT NULL,
	dims INTEGER NOT NULL,
	row_count INTEGER NOT NULL DEFAULT 0,
	max_rowid INTEGER NOT NULL DEFAULT 0,
	update_gen INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (model, dims)
);

CREATE TRIGGER article_embeddings_stats_ai AFTER INSERT ON article_embeddings
BEGIN
	INSERT INTO article_embedding_stats (model, dims, row_count, max_rowid, update_gen)
	VALUES (new.model, new.dims, 1, new.rowid, 0)
	ON CONFLICT (model, dims) DO UPDATE SET
		row_count = row_count + 1,
		max_rowid = CASE WHEN new.rowid > max_rowid THEN new.rowid ELSE max_rowid END;
END;

-- An UPDATE that leaves (model, dims) alone is the in-place case: the row
-- count and the rowid are stable, so only update_gen records the change.
CREATE TRIGGER article_embeddings_stats_au_same AFTER UPDATE ON article_embeddings
WHEN old.model = new.model AND old.dims = new.dims
BEGIN
	INSERT INTO article_embedding_stats (model, dims, row_count, max_rowid, update_gen)
	VALUES (new.model, new.dims, 1, new.rowid, 1)
	ON CONFLICT (model, dims) DO UPDATE SET
		max_rowid = CASE WHEN new.rowid > max_rowid THEN new.rowid ELSE max_rowid END,
		update_gen = update_gen + 1;
END;

-- Changing model or dims moves the row between buckets: decrement the old
-- bucket, increment the new one, and bump both update generations.
CREATE TRIGGER article_embeddings_stats_au_move AFTER UPDATE ON article_embeddings
WHEN old.model <> new.model OR old.dims <> new.dims
BEGIN
	UPDATE article_embedding_stats
	SET row_count = MAX(row_count - 1, 0),
		update_gen = update_gen + 1
	WHERE model = old.model AND dims = old.dims;

	INSERT INTO article_embedding_stats (model, dims, row_count, max_rowid, update_gen)
	VALUES (new.model, new.dims, 1, new.rowid, 1)
	ON CONFLICT (model, dims) DO UPDATE SET
		row_count = row_count + 1,
		max_rowid = CASE WHEN new.rowid > max_rowid THEN new.rowid ELSE max_rowid END,
		update_gen = update_gen + 1;
END;

CREATE TRIGGER article_embeddings_stats_ad AFTER DELETE ON article_embeddings
BEGIN
	UPDATE article_embedding_stats
	SET row_count = MAX(row_count - 1, 0),
		update_gen = update_gen + 1
	WHERE model = old.model AND dims = old.dims;
END;

CREATE TABLE story_clusters (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	headline TEXT NOT NULL,
	overview_md TEXT,
	overview_html TEXT,
	embedding_model TEXT,
	centroid_dims INTEGER,
	centroid BLOB,
	first_published_at TEXT NOT NULL,
	last_published_at TEXT NOT NULL,
	article_count INTEGER NOT NULL DEFAULT 0,
	distinct_feed_count INTEGER NOT NULL DEFAULT 0,
	overview_article_count INTEGER NOT NULL DEFAULT 0,
	overview_updated_at TEXT,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX idx_story_clusters_last_published ON story_clusters (last_published_at DESC);

CREATE TABLE story_cluster_articles (
	cluster_id INTEGER NOT NULL REFERENCES story_clusters(id) ON DELETE CASCADE,
	article_id INTEGER UNIQUE NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
	match_score REAL,
	added_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	PRIMARY KEY (cluster_id, article_id)
);

CREATE TABLE topics (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	slug TEXT UNIQUE NOT NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL,
	embedding_model TEXT,
	centroid_dims INTEGER,
	centroid BLOB,
	status TEXT NOT NULL DEFAULT 'active'
		CONSTRAINT topics_status_check CHECK (status IN ('active', 'archived')),
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE article_topics (
	article_id INTEGER NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
	topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
	confidence REAL NOT NULL,
	assigned_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	PRIMARY KEY (article_id, topic_id)
);

CREATE INDEX idx_article_topics_topic ON article_topics (topic_id, article_id);

CREATE TABLE feedback (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	target_type TEXT NOT NULL
		CONSTRAINT feedback_target_type_check CHECK (target_type IN ('article', 'cluster', 'topic')),
	target_id INTEGER NOT NULL,
	value INTEGER NOT NULL CONSTRAINT feedback_value_check CHECK (value IN (-1, 1)),
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	UNIQUE (target_type, target_id)
);

CREATE TABLE article_scores (
	article_id INTEGER PRIMARY KEY REFERENCES articles(id) ON DELETE CASCADE,
	affinity_score REAL NOT NULL DEFAULT 0,
	is_dimmed INTEGER NOT NULL DEFAULT 0 CONSTRAINT article_scores_is_dimmed_check CHECK (is_dimmed IN (0, 1)),
	updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL,
	dedupe_key TEXT UNIQUE,
	payload TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending',
	attempts INTEGER NOT NULL DEFAULT 0,
	run_after TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
	last_error TEXT,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX idx_jobs_pending ON jobs (status, run_after, id);
