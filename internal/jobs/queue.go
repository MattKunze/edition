// Package jobs provides Edition's SQLite-backed durable job queue.
//
// A claim is a single UPDATE ... RETURNING statement that picks the oldest
// runnable pending job and marks it running. Claims run on the write pool,
// whose one connection serializes writers, so several workers can drain the
// queue without running the same row twice. A job whose handler fails is
// retried with exponential backoff and dead-lettered after five attempts.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/obra/edition/internal/db"
)

// Job kinds consumed by Edition's background pipeline.
const (
	KindHydrate         = "hydrate"
	KindEmbed           = "embed"
	KindStoryCluster    = "story_cluster"
	KindClusterOverview = "cluster_overview"
	KindTopicAssign     = "topic_assign"
	KindTopicDiscover   = "topic_discover"
	KindTopicBackfill   = "topic_backfill"
	KindRankRefresh     = "rank_refresh"
	KindEditionGenerate = "edition_generate"
	// KindSocialReadabilityBackfill re-judges previously collected social
	// link promotions through the readability gate, once per install.
	KindSocialReadabilityBackfill = "social_readability_backfill"
	KindRetentionPrune            = "retention_prune"
)

const (
	// maxAttempts is how many failed attempts a job gets before it is
	// dead-lettered with status 'failed'.
	maxAttempts = 5
	// retryBaseDelay is the first retry delay. It doubles after each failure.
	retryBaseDelay = time.Second
	// retryMaxDelay caps the exponential backoff.
	retryMaxDelay = time.Hour
	// idlePollInterval is how long an idle worker waits before polling again.
	idlePollInterval = 50 * time.Millisecond
	// bookkeepingTimeout bounds status writes made after a handler returns, so
	// a canceled handler context cannot leave a claimed job stuck in 'running'.
	bookkeepingTimeout = 10 * time.Second
	// queueErrorBackoff is how long a worker waits after an infrastructure
	// error before polling again, so a transient database outage does not spin.
	queueErrorBackoff = time.Second
)

// Queue is a SQLite-backed job queue. It is safe for concurrent use.
type Queue struct {
	db *db.DB

	mu       sync.RWMutex
	handlers map[string]func(ctx context.Context, payload []byte) error
}

// NewQueue returns a queue backed by d.
func NewQueue(d *db.DB) *Queue {
	return &Queue{
		db:       d,
		handlers: make(map[string]func(ctx context.Context, payload []byte) error),
	}
}

// Enqueue inserts a pending job. An empty dedupeKey is stored as SQL NULL, so
// it never collides with another job; a non-empty dedupeKey makes the insert
// idempotent through ON CONFLICT DO NOTHING.
func (q *Queue) Enqueue(ctx context.Context, kind, dedupeKey string, payload any) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s job payload: %w", kind, err)
	}
	now := db.Now()
	_, err = q.db.Exec(ctx, `
		INSERT INTO jobs (kind, dedupe_key, payload, run_after, created_at)
		VALUES (?, NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT (dedupe_key) DO NOTHING`, kind, dedupeKey, string(encoded), now, now)
	if err != nil {
		return fmt.Errorf("enqueue %s job: %w", kind, err)
	}
	return nil
}

// Register installs the handler for a job kind, replacing any existing one.
// RunOnce treats a job kind with no handler as a handled failure.
func (q *Queue) Register(kind string, fn func(ctx context.Context, payload []byte) error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.handlers[kind] = fn
}

// handle looks up the handler registered for kind.
func (q *Queue) handle(kind string) (func(ctx context.Context, payload []byte) error, bool) {
	q.mu.RLock()
	defer q.mu.RUnlock()
	fn, ok := q.handlers[kind]
	return fn, ok
}

// claimedJob is one row claimed for execution.
type claimedJob struct {
	id      int64
	kind    string
	payload []byte
}

// claim marks the oldest runnable pending job running and returns it. The
// single UPDATE ... RETURNING statement is the whole claim: it executes on the
// write pool, whose single connection serializes claims, so two workers can
// never mark the same row running.
func (q *Queue) claim(ctx context.Context) (claimedJob, bool, error) {
	var (
		job     claimedJob
		payload []byte
	)
	err := q.db.WriteQueryRow(ctx, `
		UPDATE jobs
		SET status = 'running'
		WHERE id = (
			SELECT id FROM jobs
			WHERE status = 'pending' AND run_after <= ?
			ORDER BY id
			LIMIT 1
		)
		RETURNING id, kind, payload`, db.Now()).Scan(&job.id, &job.kind, &payload)
	if errors.Is(err, db.ErrNoRows) {
		return claimedJob{}, false, nil
	}
	if err != nil {
		return claimedJob{}, false, fmt.Errorf("claim pending job: %w", err)
	}
	job.payload = payload
	return job, true, nil
}

// RunOnce claims and runs at most one pending job. The bool reports whether a
// job was claimed. Handler failures are recorded on the job and reported as
// (true, nil); only claim or status-write infrastructure errors are returned.
func (q *Queue) RunOnce(ctx context.Context) (bool, error) {
	job, ok, err := q.claim(ctx)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}

	if err := q.invoke(ctx, job); err != nil {
		bookkeepingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
		defer cancel()
		if err := q.recordFailure(bookkeepingCtx, job.id, err); err != nil {
			return false, err
		}
		return true, nil
	}

	bookkeepingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer cancel()
	if err := q.markDone(bookkeepingCtx, job.id); err != nil {
		return false, err
	}
	return true, nil
}

// invoke calls the registered handler for job outside the claim transaction.
func (q *Queue) invoke(ctx context.Context, job claimedJob) error {
	fn, ok := q.handle(job.kind)
	if !ok {
		return fmt.Errorf("no handler registered for job kind %q", job.kind)
	}
	return fn(ctx, job.payload)
}

// markDone records a successful job run.
func (q *Queue) markDone(ctx context.Context, id int64) error {
	if _, err := q.db.Exec(ctx, `UPDATE jobs SET status = 'done', last_error = NULL WHERE id = ?`, id); err != nil {
		return fmt.Errorf("mark job %d done: %w", id, err)
	}
	return nil
}

// recordFailure records a failed attempt. It reads, increments, and writes the
// attempt count in one write transaction: below maxAttempts the job returns to
// 'pending' with exponential backoff, and at maxAttempts it is dead-lettered
// as 'failed'.
func (q *Queue) recordFailure(ctx context.Context, id int64, cause error) error {
	tx, err := q.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin record failure for job %d: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	var attempts int64
	var runAfter time.Time
	if err := tx.QueryRow(ctx, `SELECT attempts, run_after FROM jobs WHERE id = ?`, id).
		Scan(&attempts, db.ScanTime(&runAfter)); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			// The handler deleted its own job; there is nothing left to record.
			// Postgres' queue treated the missing row as a no-op too.
			return nil
		}
		return fmt.Errorf("read job %d attempts: %w", id, err)
	}

	nextAttempts := attempts + 1
	nextStatus := "pending"
	nextRunAfter := db.FormatTime(runAfter)
	if nextAttempts >= maxAttempts {
		nextStatus = "failed"
	} else {
		nextRunAfter = db.FormatTime(time.Now().UTC().Add(retryBackoff(attempts)))
	}

	if _, err := tx.Exec(ctx, `
		UPDATE jobs
		SET attempts = ?, last_error = ?, status = ?, run_after = ?
		WHERE id = ?`, nextAttempts, cause.Error(), nextStatus, nextRunAfter, id); err != nil {
		return fmt.Errorf("record failure for job %d: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit failure for job %d: %w", id, err)
	}
	return nil
}

// retryBackoff returns the delay before re-running a job that has already
// failed attempts times. The delay doubles from retryBaseDelay per failure and
// stops growing at retryMaxDelay. The loop avoids shifting, so no overflow is
// possible.
func retryBackoff(attempts int64) time.Duration {
	delay := retryBaseDelay
	for i := int64(0); i < attempts && delay < retryMaxDelay; i++ {
		delay *= 2
	}
	if delay > retryMaxDelay {
		delay = retryMaxDelay
	}
	return delay
}

// Run drains the queue with workers concurrent goroutines. Jobs stranded in
// 'running' by a previous process are released first. A transient
// infrastructure error backs off that worker instead of stopping the queue,
// and Run returns nil when ctx is canceled.
func (q *Queue) Run(ctx context.Context, workers int) error {
	if workers < 1 {
		workers = 1
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if stale, err := q.RecoverStaleRunning(ctx); err != nil {
		slog.Warn("job queue: recover stale running jobs", "error", err)
	} else if stale > 0 {
		slog.Info("job queue: recovered stale running jobs", "count", stale)
	}

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for {
				ran, err := q.RunOnce(ctx)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					slog.Warn("job queue: infrastructure error", "error", err)
					select {
					case <-ctx.Done():
						return
					case <-time.After(queueErrorBackoff):
					}
					continue
				}
				if ran {
					continue
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(idlePollInterval):
				}
			}
		}()
	}
	wg.Wait()
	return nil
}

// PendingCount reports how many jobs are waiting to run.
func (q *Queue) PendingCount(ctx context.Context) (int64, error) {
	var count int64
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE status = 'pending'`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count pending jobs: %w", err)
	}
	return count, nil
}

// RecoverStaleRunning resets jobs stranded in 'running' by a crash or kill, so
// a fresh queue process runs them again. It returns how many rows were reset.
func (q *Queue) RecoverStaleRunning(ctx context.Context) (int64, error) {
	res, err := q.db.Exec(ctx, `
		UPDATE jobs
		SET status = 'pending', run_after = ?
		WHERE status = 'running'`, db.Now())
	if err != nil {
		return 0, fmt.Errorf("recover stale running jobs: %w", err)
	}
	recovered, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("recover stale running jobs: %w", err)
	}
	return recovered, nil
}
