-- Soft-unsubscribe feeds so unsubscribing is instant and preserves old posts,
-- full-text search, embeddings, Previous Coverage, and Saved items.

ALTER TABLE feeds ADD COLUMN unsubscribed_at TEXT;

CREATE INDEX idx_feeds_active ON feeds (kind, unsubscribed_at, id);
