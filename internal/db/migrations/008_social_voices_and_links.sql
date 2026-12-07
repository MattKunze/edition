-- System container feed for outbound articles discovered via social posts.
-- Non-HTTP scheme avoids colliding with subscribed RSS feeds; paused=1 keeps
-- the RSS poller away from it.
INSERT OR IGNORE INTO feeds (kind, url, title, paused, poll_interval_sec)
VALUES ('social', 'edition://social-links', 'Social Links', 1, 86400);

-- Connected social accounts / collectors (e.g. Bluesky App Password, future Mastodon/push).
CREATE TABLE social_sources (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,                 -- 'bluesky' | 'mastodon' | 'x' | 'threads' | 'custom'
    account_id TEXT NOT NULL,               -- DID for Bluesky, acct/URL for Mastodon, etc.
    handle TEXT NOT NULL,                   -- e.g. 'jesse.bsky.social' or 'masnick.com'
    service_url TEXT NOT NULL DEFAULT '',   -- resolved PDS URL (e.g. 'https://bsky.social' or custom PDS)
    auth_mode TEXT NOT NULL DEFAULT 'app_password', -- 'app_password' | 'oauth' | 'push_only'
    credentials_enc BLOB,                   -- AES-256-GCM encrypted JSON (app password + refresh JWT)
    config_json TEXT NOT NULL DEFAULT '{}', -- voice_scope, include_reposts, include_replies, show_inline_desktop
    timeline_cursor TEXT NOT NULL DEFAULT '',
    last_post_at TEXT,                      -- newest post timestamp seen in getTimeline
    follows_synced_at TEXT,
    last_synced_at TEXT,
    last_error TEXT NOT NULL DEFAULT '',
    error_count INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    UNIQUE (platform, account_id)
);

-- Normalized social authors across all platforms (both followed and network-discovered).
CREATE TABLE social_accounts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    remote_id TEXT NOT NULL,                -- ATProto DID, Mastodon account ID, etc.
    handle TEXT NOT NULL,                   -- normalized lowercase handle
    display_name TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    profile_url TEXT NOT NULL DEFAULT '',
    is_followed INTEGER NOT NULL DEFAULT 0, -- 1 when present in an enabled source's follow graph
    muted INTEGER NOT NULL DEFAULT 0,       -- user muted inside Edition without unfollowing upstream
    affinity_bias REAL NOT NULL DEFAULT 0,  -- future per-author boost/dim weight
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    UNIQUE (platform, remote_id)
);

CREATE INDEX idx_social_accounts_followed ON social_accounts (platform, is_followed, muted);

-- Follow-graph membership per connected source (supports multi-source or clean disconnect).
CREATE TABLE social_follows (
    source_id INTEGER NOT NULL REFERENCES social_sources(id) ON DELETE CASCADE,
    account_id INTEGER NOT NULL REFERENCES social_accounts(id) ON DELETE CASCADE,
    synced_at TEXT NOT NULL,
    PRIMARY KEY (source_id, account_id)
);

-- Individual social posts ingested from timelines, backlink searches, or /api/social/ingest.
CREATE TABLE social_posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    remote_id TEXT NOT NULL,                -- AT URI (at://did/app.bsky.feed.post/rkey) or platform post ID
    author_id INTEGER NOT NULL REFERENCES social_accounts(id) ON DELETE CASCADE,
    post_url TEXT NOT NULL,                 -- canonical web URL (https://bsky.app/profile/{handle}/post/{rkey})
    text TEXT NOT NULL DEFAULT '',
    quoted_text TEXT NOT NULL DEFAULT '',
    quoted_url TEXT NOT NULL DEFAULT '',
    quoted_author_handle TEXT NOT NULL DEFAULT '',
    reply_root_remote_id TEXT NOT NULL DEFAULT '',
    is_reply INTEGER NOT NULL DEFAULT 0,
    reposted_by_json TEXT NOT NULL DEFAULT '[]', -- followed handles who reposted this post
    like_count INTEGER NOT NULL DEFAULT 0,
    repost_count INTEGER NOT NULL DEFAULT 0,
    reply_count INTEGER NOT NULL DEFAULT 0,
    quote_count INTEGER NOT NULL DEFAULT 0,
    ingest_origin TEXT NOT NULL DEFAULT 'timeline', -- 'timeline' | 'backlink' | 'push'
    posted_at TEXT NOT NULL,
    fetched_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    UNIQUE (platform, remote_id)
);

CREATE INDEX idx_social_posts_posted ON social_posts (posted_at DESC, id DESC);
CREATE INDEX idx_social_posts_author ON social_posts (author_id, posted_at DESC);

-- Attaches a social post to an Edition article and/or story cluster.
-- match_kind separates deterministic link matches from Phase 2 semantic reaction matches.
-- Partial unique indexes avoid SQLite's NULL != NULL trap on nullable foreign keys.
CREATE TABLE social_post_attachments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    social_post_id INTEGER NOT NULL REFERENCES social_posts(id) ON DELETE CASCADE,
    article_id INTEGER REFERENCES articles(id) ON DELETE CASCADE,
    cluster_id INTEGER REFERENCES story_clusters(id) ON DELETE CASCADE,
    canonical_url TEXT NOT NULL DEFAULT '',
    match_kind TEXT NOT NULL
        CONSTRAINT spa_match_kind_check CHECK (match_kind IN ('link', 'quote_link', 'semantic')),
    confidence REAL NOT NULL DEFAULT 1.0,
    is_substantive INTEGER NOT NULL DEFAULT 1, -- 0 for bare link-drops or headline echoes
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    CONSTRAINT spa_target_check CHECK (article_id IS NOT NULL OR cluster_id IS NOT NULL)
);

CREATE UNIQUE INDEX idx_spa_post_article ON social_post_attachments (social_post_id, article_id) WHERE article_id IS NOT NULL;
CREATE UNIQUE INDEX idx_spa_post_cluster ON social_post_attachments (social_post_id, cluster_id) WHERE cluster_id IS NOT NULL;
CREATE INDEX idx_spa_article ON social_post_attachments (article_id, is_substantive DESC);
CREATE INDEX idx_spa_cluster ON social_post_attachments (cluster_id, is_substantive DESC);
CREATE INDEX idx_spa_url ON social_post_attachments (canonical_url);

-- Cache table for NerdTicker-style URL backlink lookups (searchPosts by URL).
CREATE TABLE social_backlink_cache (
    platform TEXT NOT NULL,
    canonical_url TEXT NOT NULL,
    hits_total INTEGER NOT NULL DEFAULT 0,
    fetched_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (platform, canonical_url)
);

CREATE INDEX idx_social_backlink_expires ON social_backlink_cache (expires_at);

-- Phase 2: embeddings and topic assignments for linkless social posts.
-- Kept separate from article_embeddings so social chatter never skews RSS k-means discovery.
CREATE TABLE social_post_embeddings (
    social_post_id INTEGER NOT NULL REFERENCES social_posts(id) ON DELETE CASCADE,
    model TEXT NOT NULL,
    dims INTEGER NOT NULL,
    vector BLOB NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    PRIMARY KEY (social_post_id, model)
);

CREATE TABLE social_post_topics (
    social_post_id INTEGER NOT NULL REFERENCES social_posts(id) ON DELETE CASCADE,
    topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    confidence REAL NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    PRIMARY KEY (social_post_id, topic_id)
);
