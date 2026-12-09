ALTER TABLE social_posts ADD COLUMN source_kind TEXT NOT NULL DEFAULT '';

CREATE TABLE social_follows_new (
    source_id INTEGER NOT NULL REFERENCES social_sources(id) ON DELETE CASCADE,
    source_key TEXT NOT NULL DEFAULT '',
    account_id INTEGER NOT NULL REFERENCES social_accounts(id) ON DELETE CASCADE,
    synced_at TEXT NOT NULL,
    PRIMARY KEY (source_id, source_key, account_id)
);

INSERT INTO social_follows_new (source_id, source_key, account_id, synced_at)
SELECT source_id, '', account_id, synced_at FROM social_follows;

DROP TABLE social_follows;
ALTER TABLE social_follows_new RENAME TO social_follows;
