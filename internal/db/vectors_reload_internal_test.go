package db

import (
	"context"
	"testing"
	"time"
)

func TestReloadLoadedEmptiesLoadedBucketWithoutSearch(t *testing.T) {
	ctx := context.Background()
	d := NewTestDB(t)
	now := FormatTime(time.Now().UTC())

	var feedID int64
	if err := d.WriteQueryRow(ctx, `INSERT INTO feeds (url, title) VALUES (?, ?) RETURNING id`,
		"https://example.com/reload.xml", "Reload").Scan(&feedID); err != nil {
		t.Fatalf("insert feed: %v", err)
	}
	var articleID int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, published_at)
		VALUES (?, ?, ?, ?, ?) RETURNING id`,
		feedID, "reload-1", "https://example.com/reload/1", "Reload", now).Scan(&articleID); err != nil {
		t.Fatalf("insert article: %v", err)
	}
	if _, err := d.Exec(ctx, `
		INSERT INTO article_embeddings (article_id, model, dims, embedding)
		VALUES (?, ?, ?, ?)`,
		articleID, "reload-model", 2, EncodeVector([]float32{1, 0})); err != nil {
		t.Fatalf("insert embedding: %v", err)
	}
	if err := d.Vectors().Warm(ctx, "reload-model"); err != nil {
		t.Fatalf("Warm: %v", err)
	}
	if _, err := d.Exec(ctx, `DELETE FROM article_embeddings`); err != nil {
		t.Fatalf("delete embeddings: %v", err)
	}
	if err := d.Vectors().ReloadLoaded(ctx); err != nil {
		t.Fatalf("ReloadLoaded: %v", err)
	}

	v := d.Vectors()
	v.mu.RLock()
	defer v.mu.RUnlock()
	b := v.buckets[bucketKey{model: "reload-model", dims: 2}]
	if b == nil {
		t.Fatal("loaded bucket disappeared unexpectedly")
	}
	if len(b.ids) != 0 || b.loadedCount != 0 {
		t.Fatalf("bucket still holds %d ids (loadedCount %d), want empty", len(b.ids), b.loadedCount)
	}
}
