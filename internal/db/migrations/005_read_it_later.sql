-- Read-it-later system feed, Bearer API tokens, and Saved queue index.

-- Single non-polled container feed for manually saved URLs.
-- Uses a non-HTTP scheme so it can never collide with a subscribed RSS URL.
INSERT OR IGNORE INTO feeds (kind, url, title, paused, poll_interval_sec)
VALUES ('manual', 'edition://saved-urls', 'Saved URLs', 1, 86400);

-- Hashed Bearer tokens for iOS Shortcuts, bookmarklets, and CLI clients.
CREATE TABLE api_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    token_prefix TEXT NOT NULL,
    token_hash TEXT UNIQUE NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    last_used_at TEXT
);

-- Fast unread/all saved-queue pagination ordered by saved_at DESC.
CREATE INDEX idx_articles_saved_queue
    ON articles (is_saved, is_read, saved_at DESC, id DESC)
    WHERE is_saved = 1;
