// Command pg2sqlite copies a live Edition PostgreSQL 17 + pgvector database
// into a new SQLite database file with the exact schema internal/db expects.
//
// The Postgres source is opened with default_transaction_read_only=on and is
// only ever queried with SELECT statements. The target SQLite file is
// migrated from the embedded schema, every table is copied with primary keys
// preserved verbatim, derived FTS/link/statistics structures are rebuilt, and
// the result is verified against Postgres before the command reports success.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"github.com/obra/edition/internal/db"
)

const (
	defaultBatchSize = 2000
	progressEvery    = 25_000
)

// ErrTargetExists reports that --sqlite names an existing non-empty database
// and --overwrite was not passed.
var ErrTargetExists = errors.New("target sqlite file already exists and is not empty; pass --overwrite to replace it")

// Options tunes one migration run.
type Options struct {
	BatchSize int       // rows per SQLite transaction; zero means defaultBatchSize
	Overwrite bool      // replace an existing target after Postgres is reached
	Progress  io.Writer // table progress; nil means os.Stderr
	Summary   io.Writer // JSON row counts; nil means os.Stdout
}

// Stats is the migration summary printed to stdout and returned to callers.
type Stats struct {
	Tables map[string]int64 `json:"tables"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run parses CLI flags and executes one migration. It returns the process
// exit code: 0 on success, 1 on migration failure, 2 on a usage error.
func run(args []string, stdout, stderr io.Writer) int {
	pgDSN, sqlitePath, opts, err := parseArgs(args, stderr)
	if err != nil {
		return 2
	}
	opts.Progress, opts.Summary = stderr, stdout
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if _, err := Migrate(ctx, pgDSN, sqlitePath, opts); err != nil {
		fmt.Fprintf(stderr, "pg2sqlite: %v\n", err)
		return 1
	}
	return 0
}

// parseArgs parses the command line. Flag syntax errors are printed by the
// flag package to stderr.
func parseArgs(args []string, stderr io.Writer) (string, string, Options, error) {
	fs := flag.NewFlagSet("pg2sqlite", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pgDSN := fs.String("pg", "", "Postgres connection string (required, read-only)")
	sqlitePath := fs.String("sqlite", "", "target SQLite database path (required)")
	batchSize := fs.Int("batch-size", defaultBatchSize, "rows per SQLite transaction batch")
	overwrite := fs.Bool("overwrite", false, "replace an existing non-empty target SQLite database")
	if err := fs.Parse(args); err != nil {
		return "", "", Options{}, err
	}
	opts := Options{BatchSize: *batchSize, Overwrite: *overwrite}
	if err := validateArgs(*pgDSN, *sqlitePath, opts); err != nil {
		fmt.Fprintf(stderr, "pg2sqlite: %v\nusage: pg2sqlite --pg <postgres-dsn> --sqlite <output.db> [--batch-size 2000] [--overwrite]\n", err)
		return "", "", Options{}, err
	}
	return *pgDSN, *sqlitePath, opts, nil
}

func validateArgs(pgDSN, sqlitePath string, opts Options) error {
	if strings.TrimSpace(pgDSN) == "" {
		return errors.New("missing required --pg connection string")
	}
	if strings.TrimSpace(sqlitePath) == "" {
		return errors.New("missing required --sqlite database path")
	}
	if opts.BatchSize <= 0 {
		return fmt.Errorf("--batch-size must be positive, got %d", opts.BatchSize)
	}
	return nil
}

// Migrate copies the Postgres database named by pgDSN into sqlitePath.
//
// The Postgres pool is strictly read-only. An existing non-empty target is
// refused unless opts.Overwrite is set, in which case the target and its
// SQLite sidecar files are removed only after Postgres has been reached.
func Migrate(ctx context.Context, pgDSN, sqlitePath string, opts Options) (*Stats, error) {
	if opts.BatchSize == 0 {
		opts.BatchSize = defaultBatchSize
	}
	if opts.Progress == nil {
		opts.Progress = os.Stderr
	}
	if opts.Summary == nil {
		opts.Summary = os.Stdout
	}
	if err := validateArgs(pgDSN, sqlitePath, opts); err != nil {
		return nil, err
	}
	if strings.HasPrefix(sqlitePath, "file:") {
		return nil, errors.New("--sqlite must be a filesystem path, not a file: URI")
	}

	present, err := targetExists(sqlitePath)
	if err != nil {
		return nil, fmt.Errorf("inspect sqlite target: %w", err)
	}
	if present && !opts.Overwrite {
		return nil, fmt.Errorf("%w: %s", ErrTargetExists, sqlitePath)
	}

	pool, err := openPostgres(ctx, pgDSN)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	if present {
		if err := removeSQLiteFiles(sqlitePath); err != nil {
			return nil, fmt.Errorf("remove existing sqlite target: %w", err)
		}
	}

	stats, err := buildTarget(ctx, sqlitePath, func(target *db.DB) (*Stats, error) {
		if err := db.Migrate(ctx, target); err != nil {
			return nil, fmt.Errorf("create sqlite schema: %w", err)
		}
		stats := &Stats{Tables: make(map[string]int64, 14)}
		if err := bulkLoad(ctx, pool, target, opts, stats); err != nil {
			return nil, err
		}
		if err := verifyMigration(ctx, pool, target); err != nil {
			return nil, err
		}
		return stats, nil
	})
	if err != nil {
		return nil, err
	}
	// The summary is written only after buildTarget has closed the verified
	// database, so a broken stdout pipe cannot delete a good migration.
	if err := writeSummary(opts.Summary, stats); err != nil {
		return nil, fmt.Errorf("write summary: %w", err)
	}
	return stats, nil
}

// buildTarget opens sqlitePath and lets fill populate it. On failure the
// partial database and its sidecars are closed and removed, so a broken
// trigger-less artifact never survives a failed migration.
func buildTarget(ctx context.Context, sqlitePath string, fill func(*db.DB) (*Stats, error)) (*Stats, error) {
	target, err := db.Open(ctx, sqlitePath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite target: %w", err)
	}
	stats, err := fill(target)
	if err != nil {
		return nil, errors.Join(err, target.Close(), removeSQLiteFiles(sqlitePath))
	}
	if err := target.Close(); err != nil {
		return nil, fmt.Errorf("close sqlite target: %w", err)
	}
	return stats, nil
}

// openPostgres connects with a read-only session default. The server rejects
// the connection if it will not accept that setting.
func openPostgres(ctx context.Context, pgDSN string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(pgDSN)
	if err != nil {
		return nil, fmt.Errorf("parse postgres connection string: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.ConnConfig.RuntimeParams["application_name"] = "pg2sqlite"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	return pool, nil
}

// targetExists reports whether path holds a non-empty SQLite database or
// non-empty WAL/shm/journal sidecars.
func targetExists(path string) (bool, error) {
	if info, err := os.Stat(path); err == nil {
		if info.Size() > 0 {
			return true, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if info, err := os.Stat(path + suffix); err == nil && info.Size() > 0 {
			return true, nil
		}
	}
	return false, nil
}

func removeSQLiteFiles(path string) error {
	for _, name := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// bulkLoad runs the fast path: save and drop triggers, disable synchronous
// flushing, copy the source tables, rebuild derived structures, restore the
// triggers, sync AUTOINCREMENT counters, and checkpoint the WAL.
func bulkLoad(ctx context.Context, pool *pgxpool.Pool, target *db.DB, opts Options, stats *Stats) error {
	triggers, err := dropTriggers(ctx, target)
	if err != nil {
		return err
	}
	if _, err := target.Exec(ctx, `PRAGMA synchronous = OFF`); err != nil {
		return fmt.Errorf("disable sqlite synchronous flushing: %w", err)
	}
	restored := false
	defer func() {
		if !restored {
			_, _ = target.Exec(context.WithoutCancel(ctx), `PRAGMA synchronous = NORMAL`)
		}
	}()

	// Clear the migration-seeded manual system feed so Postgres feed IDs (including id=1)
	// copy without colliding and row counts match Postgres; SavedService re-seeds it lazily.
	if _, err := target.Exec(ctx, `DELETE FROM feeds WHERE (kind = 'manual' AND url = 'edition://saved-urls') OR (kind = 'social' AND url = 'edition://social-links')`); err != nil {
		return fmt.Errorf("clear seeded manual feed: %w", err)
	}

	for _, spec := range copySpecs() {
		n, err := copyTable(ctx, pool, target, spec, opts)
		if err != nil {
			return err
		}
		stats.Tables[spec.table] = n
		fmt.Fprintf(opts.Progress, "pg2sqlite: copied %d rows from %s\n", n, spec.table)
	}
	if err := rebuildArticleLinks(ctx, target); err != nil {
		return err
	}
	if err := rebuildEmbeddingStats(ctx, target); err != nil {
		return err
	}
	if _, err := target.Exec(ctx, `INSERT INTO articles_fts(articles_fts) VALUES('rebuild')`); err != nil {
		return fmt.Errorf("rebuild articles_fts: %w", err)
	}
	if err := restoreTriggers(ctx, target, triggers); err != nil {
		return err
	}
	if err := syncSequences(ctx, target); err != nil {
		return err
	}
	if _, err := target.Exec(ctx, `PRAGMA synchronous = NORMAL`); err != nil {
		return fmt.Errorf("restore sqlite synchronous mode: %w", err)
	}
	restored = true
	if _, err := target.Exec(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return fmt.Errorf("checkpoint sqlite WAL: %w", err)
	}
	return nil
}

// copySpec describes one table's column list and SQLite insert.
type copySpec struct {
	table     string
	columns   []string
	selectSQL string
	insertSQL string
	dimsIndex int
	large     bool
}

// newCopySpec builds SELECT/INSERT SQL from Postgres expressions. A "::text"
// cast stays in the SELECT and is stripped from the INSERT column name.
func newCopySpec(table, orderBy string, large bool, columns ...string) copySpec {
	insertCols := make([]string, len(columns))
	dimsIndex := -1
	for i, col := range columns {
		insertCols[i] = columnName(col)
		if insertCols[i] == "dims" || insertCols[i] == "centroid_dims" {
			dimsIndex = i
		}
	}
	return copySpec{
		table:     table,
		columns:   columns,
		selectSQL: "SELECT " + strings.Join(columns, ", ") + " FROM " + table + " ORDER BY " + orderBy,
		insertSQL: "INSERT INTO " + table + " (" + strings.Join(insertCols, ", ") + ") VALUES (" + placeholders(len(columns)) + ")",
		dimsIndex: dimsIndex,
		large:     large,
	}
}

// columnName strips a SELECT-only cast such as "::text".
func columnName(expr string) string {
	if i := strings.Index(expr, "::"); i >= 0 {
		return expr[:i]
	}
	return expr
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// copyTable streams rows from Postgres and inserts them into SQLite in
// transactions of opts.BatchSize rows, using one prepared statement per
// transaction.
func copyTable(ctx context.Context, pool *pgxpool.Pool, target *db.DB, spec copySpec, opts Options) (int64, error) {
	rows, err := pool.Query(ctx, spec.selectSQL)
	if err != nil {
		return 0, fmt.Errorf("query postgres %s: %w", spec.table, err)
	}
	defer rows.Close()

	var (
		total int64
		tx    *db.Tx
		stmt  *sql.Stmt
	)
	rollback := func() {
		if tx != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			tx, stmt = nil, nil
		}
	}
	defer rollback()

	begin := func() error {
		tx, err = target.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin sqlite batch for %s: %w", spec.table, err)
		}
		stmt, err = tx.Prepare(ctx, spec.insertSQL)
		if err != nil {
			_ = tx.Rollback()
			tx = nil
			return fmt.Errorf("prepare sqlite insert for %s: %w", spec.table, err)
		}
		return nil
	}
	commit := func() error {
		if err := stmt.Close(); err != nil {
			return fmt.Errorf("close sqlite statement for %s: %w", spec.table, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit sqlite batch for %s: %w", spec.table, err)
		}
		tx, stmt = nil, nil
		return nil
	}

	if err := begin(); err != nil {
		return 0, err
	}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return 0, fmt.Errorf("read postgres %s row %d: %w", spec.table, total+1, err)
		}
		args, err := spec.convert(values)
		if err != nil {
			return 0, fmt.Errorf("convert postgres %s row %d: %w", spec.table, total+1, err)
		}
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			return 0, fmt.Errorf("insert sqlite %s row %d: %w", spec.table, total+1, err)
		}
		total++
		if total%int64(opts.BatchSize) == 0 {
			if err := commit(); err != nil {
				return 0, err
			}
			if err := begin(); err != nil {
				return 0, err
			}
		}
		if spec.large && total%progressEvery == 0 {
			fmt.Fprintf(opts.Progress, "pg2sqlite: copied %d rows from %s\n", total, spec.table)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("read postgres %s: %w", spec.table, err)
	}
	if err := commit(); err != nil {
		return 0, err
	}
	return total, nil
}

// copySpecs returns the 14 data tables in strict foreign-key dependency
// order. Every id is copied verbatim.
func copySpecs() []copySpec {
	return []copySpec{
		newCopySpec("categories", "id", false,
			"id", "name", "freshrss_id", "created_at"),
		newCopySpec("feeds", "id", false,
			"id", "kind", "url", "title", "site_url", "description", "category_id",
			"freshrss_id", "etag", "last_modified", "poll_interval_sec", "next_poll_at",
			"last_polled_at", "last_error", "error_count", "paused"),
		newCopySpec("articles", "id", true,
			"id", "feed_id", "guid", "url", "canonical_url", "linked_urls", "title",
			"author", "content_html", "content_text", "extracted_html", "extracted_text",
			"extraction_status", "source_meta::text", "published_at", "fetched_at",
			"is_read", "read_at", "is_saved", "saved_at", "state_updated_at", "freshrss_id"),
		newCopySpec("article_embeddings", "article_id, model", true,
			"article_id", "model", "dims", "embedding::text", "created_at"),
		newCopySpec("story_clusters", "id", false,
			"id", "headline", "overview_md", "overview_html", "embedding_model",
			"centroid_dims", "centroid::text", "first_published_at", "last_published_at",
			"article_count", "distinct_feed_count", "overview_article_count",
			"overview_updated_at", "created_at", "updated_at"),
		newCopySpec("story_cluster_articles", "cluster_id, article_id", false,
			"cluster_id", "article_id", "match_score", "added_at"),
		newCopySpec("topics", "id", false,
			"id", "slug", "name", "description", "embedding_model", "centroid_dims",
			"centroid::text", "status", "source", "prompt", "created_at", "updated_at"),
		newCopySpec("article_topics", "article_id, topic_id", false,
			"article_id", "topic_id", "confidence", "assigned_at"),
		newCopySpec("feedback", "id", false,
			"id", "target_type", "target_id", "value", "created_at", "updated_at"),
		newCopySpec("article_scores", "article_id", false,
			"article_id", "affinity_score", "is_dimmed", "updated_at"),
		newCopySpec("jobs", "id", false,
			"id", "kind", "dedupe_key", "payload::text", "status", "attempts",
			"run_after", "last_error", "created_at"),
		newCopySpec("editions", "id", false,
			"id", "cadence", "title", "period_start", "period_end", "summary_md",
			"summary_html", "source_article_count", "created_at"),
		newCopySpec("edition_topic_briefs", "id", false,
			"id", "edition_id", "topic_id", "topic_name", "topic_slug", "topic_source",
			"sort_order", "summary_md", "summary_html", "cited_article_ids",
			"story_count", "created_at"),
		newCopySpec("previous_coverage_cache", "target_type, target_id", false,
			"target_type", "target_id", "embedding_model", "items_json::text", "generated_at"),
	}
}

// convert turns pgx-native values into SQLite driver values. Timestamps get
// Edition's fixed-width UTC form, booleans become 0/1, arrays become JSON,
// and vectors become little-endian float32 BLOBs.
func (s copySpec) convert(values []any) ([]any, error) {
	if len(values) != len(s.columns) {
		return nil, fmt.Errorf("postgres returned %d columns, want %d", len(values), len(s.columns))
	}
	var dims sql.NullInt64
	if s.dimsIndex >= 0 {
		dims = nullInt(values[s.dimsIndex])
	}
	out := make([]any, len(values))
	for i, value := range values {
		column := columnName(s.columns[i])
		converted, err := convertColumn(s.table, column, value, dims)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", s.table, column, err)
		}
		out[i] = converted
	}
	return out, nil
}

func convertColumn(table, column string, value any, dims sql.NullInt64) (any, error) {
	if value == nil {
		return nil, nil
	}
	switch column {
	case "linked_urls":
		urls, err := toStrings(value)
		if err != nil {
			return nil, err
		}
		return db.JSONStrings(urls), nil
	case "cited_article_ids":
		ids, err := toInt64s(value)
		if err != nil {
			return nil, err
		}
		return db.JSONInt64s(ids), nil
	case "embedding":
		raw, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("embedding: got %T, want string", value)
		}
		return encodeEmbedding(raw, dims)
	case "centroid":
		raw, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("centroid: got %T, want string", value)
		}
		return encodeNullableVector(raw, dims)
	}
	if table == "jobs" && column == "status" {
		status, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("status: got %T, want string", value)
		}
		return migratedJobStatus(status), nil
	}
	if isBoolColumn(column) {
		b, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("boolean column: got %T, want bool", value)
		}
		return boolInt(b), nil
	}
	if isTimeColumn(column) {
		t, ok := value.(time.Time)
		if !ok {
			return nil, fmt.Errorf("timestamp column: got %T, want time.Time", value)
		}
		return db.FormatTime(t), nil
	}
	return value, nil
}

// isTimeColumn matches every Postgres TIMESTAMPTZ column in the Edition
// schema. last_modified is deliberately excluded: it is a TEXT ETag header.
func isTimeColumn(column string) bool {
	switch column {
	case "period_start", "period_end", "run_after":
		return true
	}
	return strings.HasSuffix(column, "_at")
}

func isBoolColumn(column string) bool {
	switch column {
	case "paused", "is_read", "is_saved", "is_dimmed":
		return true
	}
	return false
}

func toStrings(value any) ([]string, error) {
	if values, ok := value.([]string); ok {
		return values, nil
	}
	values, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("text array: got %T", value)
	}
	out := make([]string, 0, len(values))
	for i, element := range values {
		if element == nil {
			continue
		}
		s, ok := element.(string)
		if !ok {
			return nil, fmt.Errorf("text array element %d: got %T, want string", i, element)
		}
		out = append(out, s)
	}
	return out, nil
}

func toInt64s(value any) ([]int64, error) {
	if values, ok := value.([]int64); ok {
		return values, nil
	}
	values, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("bigint array: got %T", value)
	}
	out := make([]int64, 0, len(values))
	for i, element := range values {
		if element == nil {
			continue
		}
		switch n := element.(type) {
		case int64:
			out = append(out, n)
		case int32:
			out = append(out, int64(n))
		default:
			return nil, fmt.Errorf("bigint array element %d: got %T, want int64", i, element)
		}
	}
	return out, nil
}

func nullInt(value any) sql.NullInt64 {
	switch n := value.(type) {
	case int64:
		return sql.NullInt64{Int64: n, Valid: true}
	case int32:
		return sql.NullInt64{Int64: int64(n), Valid: true}
	case int16:
		return sql.NullInt64{Int64: int64(n), Valid: true}
	default:
		return sql.NullInt64{}
	}
}

// encodeEmbedding parses pgvector's text form and validates its width before
// encoding it into SQLite's float32 BLOB form.
func encodeEmbedding(raw string, dims sql.NullInt64) ([]byte, error) {
	if !dims.Valid {
		return nil, errors.New("embedding row has no dims")
	}
	values, err := parseVector(raw)
	if err != nil {
		return nil, err
	}
	if len(values) != int(dims.Int64) {
		return nil, fmt.Errorf("embedding has %d dimensions, want %d", len(values), dims.Int64)
	}
	return db.EncodeVector(values), nil
}

// encodeNullableVector encodes a nullable centroid, validating width when
// centroid_dims is present.
func encodeNullableVector(raw string, dims sql.NullInt64) (any, error) {
	values, err := parseVector(raw)
	if err != nil {
		return nil, err
	}
	if dims.Valid && len(values) != int(dims.Int64) {
		return nil, fmt.Errorf("vector has %d dimensions, want %d", len(values), dims.Int64)
	}
	return db.EncodeVector(values), nil
}

func parseVector(raw string) ([]float32, error) {
	var vec pgvector.Vector
	if err := vec.Parse(raw); err != nil {
		return nil, fmt.Errorf("parse pgvector text: %w", err)
	}
	return vec.Slice(), nil
}

// migratedJobStatus resets jobs that were running in Postgres so a migrated
// database does not strand them in a state no worker owns.
func migratedJobStatus(status string) string {
	if status == "running" {
		return "pending"
	}
	return status
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// triggerDef is one trigger's exact CREATE statement from sqlite_master.
type triggerDef struct {
	name string
	sql  string
}

func readTriggers(ctx context.Context, target *db.DB) ([]triggerDef, error) {
	rows, err := target.Query(ctx,
		`SELECT name, sql FROM sqlite_master WHERE type = 'trigger' AND sql IS NOT NULL ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("read sqlite triggers: %w", err)
	}
	defer rows.Close()
	var triggers []triggerDef
	for rows.Next() {
		var t triggerDef
		if err := rows.Scan(&t.name, &t.sql); err != nil {
			return nil, fmt.Errorf("scan sqlite trigger: %w", err)
		}
		triggers = append(triggers, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sqlite triggers: %w", err)
	}
	return triggers, nil
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func dropTriggers(ctx context.Context, target *db.DB) ([]triggerDef, error) {
	triggers, err := readTriggers(ctx, target)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	for _, t := range triggers {
		fmt.Fprintf(&b, "DROP TRIGGER IF EXISTS %s;\n", quoteIdentifier(t.name))
	}
	if b.Len() > 0 {
		if _, err := target.Exec(ctx, b.String()); err != nil {
			return nil, fmt.Errorf("drop sqlite triggers: %w", err)
		}
	}
	return triggers, nil
}

func restoreTriggers(ctx context.Context, target *db.DB, triggers []triggerDef) error {
	for _, t := range triggers {
		if _, err := target.Exec(ctx, t.sql); err != nil {
			return fmt.Errorf("restore sqlite trigger %s: %w", t.name, err)
		}
	}
	return nil
}

func rebuildArticleLinks(ctx context.Context, target *db.DB) error {
	const populate = `
		INSERT OR IGNORE INTO article_links (article_id, url)
		SELECT a.id, j.value
		FROM articles a, json_each(a.linked_urls) j
		WHERE a.linked_urls IS NOT NULL AND a.linked_urls <> '[]'
			AND typeof(j.value) = 'text' AND j.value <> ''`
	if _, err := target.Exec(ctx, populate); err != nil {
		return fmt.Errorf("populate article_links: %w", err)
	}
	return nil
}

func rebuildEmbeddingStats(ctx context.Context, target *db.DB) error {
	const rebuild = `
		DELETE FROM article_embedding_stats;
		INSERT INTO article_embedding_stats (model, dims, row_count, max_rowid, update_gen)
		SELECT model, dims, count(*), COALESCE(MAX(rowid), 0), 0
		FROM article_embeddings
		GROUP BY model, dims`
	if _, err := target.Exec(ctx, rebuild); err != nil {
		return fmt.Errorf("rebuild article_embedding_stats: %w", err)
	}
	return nil
}

// autoincrementTables are the SQLite tables declared with AUTOINCREMENT.
var autoincrementTables = []string{
	"categories", "feeds", "articles", "story_clusters", "topics",
	"feedback", "jobs", "editions", "edition_topic_briefs",
}

func syncSequences(ctx context.Context, target *db.DB) error {
	tx, err := target.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin sqlite_sequence sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, table := range autoincrementTables {
		var maxID sql.NullInt64
		if err := tx.QueryRow(ctx, `SELECT MAX(id) FROM `+table).Scan(&maxID); err != nil {
			return fmt.Errorf("read max id for %s: %w", table, err)
		}
		if !maxID.Valid {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sqlite_sequence WHERE name = ?`, table); err != nil {
			return fmt.Errorf("reset sqlite_sequence for %s: %w", table, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sqlite_sequence (name, seq) VALUES (?, ?)`, table, maxID.Int64); err != nil {
			return fmt.Errorf("set sqlite_sequence for %s: %w", table, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit sqlite_sequence sync: %w", err)
	}
	return nil
}

// verifySequences checks every AUTOINCREMENT counter is at least the largest
// stored id, so a migrated database can insert without colliding.
func verifySequences(ctx context.Context, target *db.DB) error {
	for _, table := range autoincrementTables {
		var maxID, seq int64
		if err := target.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM `+table).Scan(&maxID); err != nil {
			return fmt.Errorf("read max id for %s: %w", table, err)
		}
		if err := target.QueryRow(ctx,
			`SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name = ?), 0)`, table,
		).Scan(&seq); err != nil {
			return fmt.Errorf("read sqlite_sequence for %s: %w", table, err)
		}
		if seq < maxID {
			return fmt.Errorf("sqlite_sequence for %s is %d, want at least MAX(id) %d", table, seq, maxID)
		}
	}
	return nil
}

// verifyIDRanges compares MIN, MAX, and SUM of id for every ID-keyed table.
// Matching row counts alone cannot catch id drift or a drop hidden by a
// duplicate; matching aggregates prove the id multisets are identical.
func verifyIDRanges(ctx context.Context, pool *pgxpool.Pool, target *db.DB) error {
	for _, table := range autoincrementTables {
		query := `SELECT COALESCE(MIN(id), 0), COALESCE(MAX(id), 0), CAST(COALESCE(SUM(id), 0) AS BIGINT) FROM ` + table
		var pgMin, pgMax, pgSum int64
		if err := pool.QueryRow(ctx, query).Scan(&pgMin, &pgMax, &pgSum); err != nil {
			return fmt.Errorf("id range postgres %s: %w", table, err)
		}
		var sqMin, sqMax, sqSum int64
		if err := target.QueryRow(ctx, query).Scan(&sqMin, &sqMax, &sqSum); err != nil {
			return fmt.Errorf("id range sqlite %s: %w", table, err)
		}
		if pgMin != sqMin || pgMax != sqMax || pgSum != sqSum {
			return fmt.Errorf("id range mismatch for %s: postgres min/max/sum=%d/%d/%d sqlite=%d/%d/%d",
				table, pgMin, pgMax, pgSum, sqMin, sqMax, sqSum)
		}
	}
	return nil
}

// verifyMigration compares every source table's row count and id range and
// checks SQLite's sequences, integrity, foreign keys, FTS index, and embedding
// statistics.
func verifyMigration(ctx context.Context, pool *pgxpool.Pool, target *db.DB) error {
	for _, spec := range copySpecs() {
		var pgCount, sqliteCount int64
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+spec.table).Scan(&pgCount); err != nil {
			return fmt.Errorf("count postgres %s: %w", spec.table, err)
		}
		if err := target.QueryRow(ctx, `SELECT count(*) FROM `+spec.table).Scan(&sqliteCount); err != nil {
			return fmt.Errorf("count sqlite %s: %w", spec.table, err)
		}
		if pgCount != sqliteCount {
			return fmt.Errorf("row count mismatch for %s: postgres=%d sqlite=%d", spec.table, pgCount, sqliteCount)
		}
	}
	if err := verifySequences(ctx, target); err != nil {
		return err
	}
	if err := verifyIDRanges(ctx, pool, target); err != nil {
		return err
	}

	var integrity string
	if err := target.QueryRow(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("sqlite integrity_check: %w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("sqlite integrity_check failed: %s", integrity)
	}
	fkRows, err := target.Query(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("sqlite foreign_key_check: %w", err)
	}
	violations := 0
	for fkRows.Next() {
		violations++
	}
	fkRows.Close()
	if err := fkRows.Err(); err != nil {
		return fmt.Errorf("sqlite foreign_key_check: %w", err)
	}
	if violations != 0 {
		return fmt.Errorf("sqlite foreign_key_check reported %d violation(s)", violations)
	}
	if _, err := target.Exec(ctx, `INSERT INTO articles_fts(articles_fts) VALUES('integrity-check')`); err != nil {
		return fmt.Errorf("articles_fts integrity-check: %w", err)
	}
	return verifyEmbeddingStats(ctx, target)
}

type embeddingBucket struct {
	model string
	dims  int64
}

type embeddingCount struct {
	count    int64
	maxRowID int64
}

func verifyEmbeddingStats(ctx context.Context, target *db.DB) error {
	actual, err := loadEmbeddingCounts(ctx, target, `
		SELECT model, dims, count(*), COALESCE(MAX(rowid), 0)
		FROM article_embeddings GROUP BY model, dims`)
	if err != nil {
		return fmt.Errorf("count article_embeddings buckets: %w", err)
	}
	recorded, err := loadEmbeddingCounts(ctx, target, `
		SELECT model, dims, row_count, max_rowid FROM article_embedding_stats`)
	if err != nil {
		return fmt.Errorf("read article_embedding_stats: %w", err)
	}
	if !maps.Equal(actual, recorded) {
		return fmt.Errorf("article_embedding_stats do not match article_embeddings: embeddings=%v stats=%v", actual, recorded)
	}
	return nil
}

func loadEmbeddingCounts(ctx context.Context, target *db.DB, query string) (map[embeddingBucket]embeddingCount, error) {
	rows, err := target.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[embeddingBucket]embeddingCount)
	for rows.Next() {
		var bucket embeddingBucket
		var count embeddingCount
		if err := rows.Scan(&bucket.model, &bucket.dims, &count.count, &count.maxRowID); err != nil {
			return nil, err
		}
		out[bucket] = count
	}
	return out, rows.Err()
}

func writeSummary(w io.Writer, stats *Stats) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(stats)
}
