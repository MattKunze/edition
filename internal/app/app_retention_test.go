package app

import (
	"context"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/jobs"
)

func newRetentionTestApp(t *testing.T, d *db.DB, cfg config.Config) *App {
	t.Helper()
	ctx := context.Background()
	cfg.Password = "hunter2"
	cfg.SessionSecret = "app-retention-test-session-secret"
	cfg.Timezone = "UTC"
	application, err := New(ctx, cfg, WithDB(d))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	if application.Retention == nil {
		t.Fatal("application.Retention is nil")
	}
	return application
}

func seedRetentionAppArticle(t *testing.T, d *db.DB, old bool) (feedID, articleID int64) {
	t.Helper()
	ctx := context.Background()
	suffix := "recent"
	published := time.Now().UTC().Add(-24 * time.Hour)
	if old {
		suffix = "old"
		published = time.Now().UTC().Add(-40 * 24 * time.Hour)
	}
	if err := d.WriteQueryRow(ctx, `INSERT INTO feeds (url, title) VALUES (?, ?) RETURNING id`,
		"https://example.com/app-retention-"+suffix+".xml", "App Retention "+suffix).Scan(&feedID); err != nil {
		t.Fatalf("insert feed: %v", err)
	}
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, published_at, is_read)
		VALUES (?, ?, ?, ?, ?, 1) RETURNING id`,
		feedID, "app-retention-"+suffix, "https://example.com/app-retention/"+suffix, "Article "+suffix,
		db.FormatTime(published)).Scan(&articleID); err != nil {
		t.Fatalf("insert article: %v", err)
	}
	return feedID, articleID
}

func TestRetentionPruneJobHandlerPrunesWithConfig(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	_, oldArticle := seedRetentionAppArticle(t, d, true)
	_, recentArticle := seedRetentionAppArticle(t, d, false)

	application := newRetentionTestApp(t, d, config.Config{
		RetentionDays:       30,
		SocialRetentionDays: 30,
	})
	if err := application.enqueueRetentionPrune(ctx, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("enqueueRetentionPrune: %v", err)
	}
	drainAppQueue(t, ctx, application)

	var oldExists, recentExists int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, oldArticle).Scan(&oldExists); err != nil {
		t.Fatalf("count old article: %v", err)
	}
	if oldExists != 0 {
		t.Error("old article still exists after retention_prune job")
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, recentArticle).Scan(&recentExists); err != nil {
		t.Fatalf("count recent article: %v", err)
	}
	if recentExists != 1 {
		t.Error("recent article was deleted by retention_prune job")
	}
	var done int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = ? AND status = 'done'`,
		jobs.KindRetentionPrune).Scan(&done); err != nil {
		t.Fatalf("count done retention jobs: %v", err)
	}
	if done != 1 {
		t.Errorf("done retention jobs = %d, want 1", done)
	}
}

func TestEnqueueRetentionPruneDedupesPerDay(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	application := newRetentionTestApp(t, d, config.Config{
		RetentionDays:       30,
		SocialRetentionDays: 30,
	})

	day1 := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	day1Later := day1.Add(6 * time.Hour)
	day2 := day1.Add(24 * time.Hour)

	for _, now := range []time.Time{day1, day1Later} {
		if err := application.enqueueRetentionPrune(ctx, now); err != nil {
			t.Fatalf("enqueueRetentionPrune(%s): %v", now, err)
		}
	}
	var pending int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = ? AND dedupe_key = 'retention_prune:2026-12-19'`,
		jobs.KindRetentionPrune).Scan(&pending); err != nil {
		t.Fatalf("count day1 jobs: %v", err)
	}
	if pending != 1 {
		t.Fatalf("same-day retention jobs = %d, want 1", pending)
	}

	if err := application.enqueueRetentionPrune(ctx, day2); err != nil {
		t.Fatalf("enqueueRetentionPrune(day2): %v", err)
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = ?`,
		jobs.KindRetentionPrune).Scan(&pending); err != nil {
		t.Fatalf("count all retention jobs: %v", err)
	}
	if pending != 2 {
		t.Fatalf("retention jobs after next day = %d, want 2", pending)
	}
}

func TestRunRetentionSchedulerEnqueuesAtStartup(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	application := newRetentionTestApp(t, d, config.Config{
		RetentionDays:       30,
		SocialRetentionDays: 30,
	})

	schedCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		application.runRetentionScheduler(schedCtx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	var pending int
	for {
		if err := d.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = ? AND status = 'pending'`,
			jobs.KindRetentionPrune).Scan(&pending); err != nil {
			t.Fatalf("count pending retention jobs: %v", err)
		}
		if pending == 1 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatalf("scheduler did not enqueue at startup; pending = %d", pending)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runRetentionScheduler did not stop after context cancel")
	}
}
