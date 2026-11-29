# Edition SQLite Storage Migration Plan

## Goal

Replace Edition's PostgreSQL 17 + `pgvector` backend with pure-Go SQLite (`modernc.org/sqlite`, `CGO_ENABLED=0`) plus an in-process int8-quantized vector index with exact float32 reranking, FTS5 full-text search, WAL single-writer / multi-reader pooling, and a standalone `cmd/pg2sqlite` migration tool to transfer Jesse's live 427k-article Postgres database with zero data loss.

## Core `internal/db` Contract

Every package in `internal/` and `cmd/edition` uses `*db.DB` from `github.com/obra/edition/internal/db` with zero `pgx` or `pgvector` imports.

### Connection Pool (`internal/db/db.go`)
- `Open(ctx context.Context, path string) (*DB, error)`
  - Creates parent directory of `path` if missing (skip for `:memory:`).
  - Opens `writeDB` (`SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`, `SetConnMaxLifetime(0)`) with DSN pragmas:
    `_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(10000)&_pragma=cache_size(-65536)&_pragma=temp_store(MEMORY)&_txlock=immediate`
  - Opens `readDB` (`SetMaxOpenConns(max(4, min(runtime.NumCPU(), 8)))`, `SetMaxIdleConns(4)`, `SetConnMaxLifetime(0)`) with DSN pragmas:
    `_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(10000)&_pragma=query_only(ON)&_pragma=cache_size(-65536)&_pragma=temp_store(MEMORY)`
  - Pings both pools and initializes `VectorIndex`.
- Methods on `*DB`:
  - `Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)` (routes to `readDB`)
  - `QueryRow(ctx context.Context, query string, args ...any) *sql.Row` (routes to `readDB`)
  - `Exec(ctx context.Context, query string, args ...any) (sql.Result, error)` (routes to `writeDB`)
  - `WriteQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error)` (routes to `writeDB`, for `INSERT/UPDATE/DELETE ... RETURNING`)
  - `WriteQueryRow(ctx context.Context, query string, args ...any) *sql.Row` (routes to `writeDB`, for `INSERT/UPDATE/DELETE ... RETURNING`)
  - `Begin(ctx context.Context) (*Tx, error)` (starts `BEGIN IMMEDIATE` on `writeDB`)
  - `Ping(ctx context.Context) error`
  - `Close() error`
  - `Path() string`
  - `Vectors() *VectorIndex`
- Methods on `*Tx`:
  - `Query`, `QueryRow`, `Exec`, `WriteQuery`, `WriteQueryRow`, `Prepare`, `Commit`, `Rollback` (all route to the underlying `*sql.Tx`; `Rollback(ctx context.Context) error` ignores `sql.ErrTxDone` or returns standard error matching caller expectations).
- Common interfaces: `Querier`, `Execer`, `DBTX` (implemented by both `*DB` and `*Tx`).
- Error helpers:
  - `var ErrNoRows = sql.ErrNoRows`
  - `IsUniqueViolation(err error) bool` (SQLite codes `2067` `SQLITE_CONSTRAINT_UNIQUE` or `1555` `SQLITE_CONSTRAINT_PRIMARYKEY`)
  - `IsForeignKeyViolation(err error) bool` (SQLite code `787` `SQLITE_CONSTRAINT_FOREIGNKEY`)
  - `IsCheckViolation(err error) bool` (SQLite code `275` `SQLITE_CONSTRAINT_CHECK`)

### Type & Query Helpers (`internal/db/helpers.go`)
- **Fixed-width UTC timestamps**: `const TimeFormat = "2006-01-02T15:04:05.000000000Z"` (30 ASCII chars, always UTC, lexicographic order == chronological order!).
  - `FormatTime(t time.Time) string`
  - `FormatNullTime(t *time.Time) any`
  - `Now() string`
  - `ParseTime(raw string) (time.Time, error)`
  - `ScanTime(dst *time.Time) sql.Scanner`
  - `ScanNullTime(dst **time.Time) sql.Scanner`
- **JSON slice helpers** (for `json_each(?)`, `linked_urls`, `cited_article_ids`):
  - `JSONInt64s(ids []int64) string` (`"[]"` if empty)
  - `JSONStrings(vals []string) string` (`"[]"` if empty)
  - `ScanInt64Slice(dst *[]int64) sql.Scanner` (always yields non-nil `[]int64{}`)
  - `ScanStringSlice(dst *[]string) sql.Scanner` (always yields non-nil `[]string{}`)
- **FTS5 safe query formatter**:
  - `FormatFTSQuery(raw string) string` — converts user search strings (plain words, `"quoted phrases"`, `-excluded`) into safe FTS5 `MATCH` syntax that never produces an FTS5 syntax error.

### Vectors & In-RAM Int8 Vector Index (`internal/db/vectors.go`)
- Binary little-endian float32 encoding:
  - `EncodeVector(vec []float32) []byte` (`nil` if empty)
  - `DecodeVector(blob []byte) ([]float32, error)`
  - `CosineSimilarity(a, b []float32) float64`
  - `NormalizeVector(vec []float32) []float32`
- `VectorIndex` (bound to `*DB` via `d.Vectors()`):
  - `Warm(ctx context.Context, model string) error`
  - `Upsert(articleID int64, model string, vec []float32, publishedAt time.Time)` (updates in-memory int8 slot if bucket is loaded)
  - `SearchArticles(ctx context.Context, q VectorSearchQuery) ([]VectorMatch, error)`
    - Automatically checks `(count(*), COALESCE(MAX(rowid), 0), COALESCE(MAX(created_at), ''))` on `article_embeddings WHERE model = ? AND dims = ?` so external CLI inserts, test raw-SQL inserts, deletes, and updates are always reflected without stale cache bugs.
    - Scans contiguous `[]int8` slab in parallel across up to 8 goroutines, keeps top `max(Limit*4, 160)` candidates, then fetches exact float32 BLOBs by primary key for exact cosine reranking.
- `UpsertArticleEmbedding(ctx context.Context, exec Execer, articleID int64, model string, vec []float32) error`

### Schema Migrations (`internal/db/migrations/`)
- `001_init.sql`: All 11 base tables with `INTEGER PRIMARY KEY AUTOINCREMENT`, `TEXT` fixed-width timestamps defaulting to `(strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))`, `INTEGER` booleans (`0`/`1`), `BLOB` embeddings/centroids, `article_links` normalized table + `idx_article_links_url` maintained by `AFTER INSERT` / `AFTER UPDATE OF linked_urls` triggers via `json_each`, external-content `articles_fts` FTS5 table (`tokenize='porter unicode61'`) maintained by `AFTER INSERT` / `AFTER DELETE` / `AFTER UPDATE OF title, content_text, extracted_text` triggers, and `idx_jobs_pending` / `idx_article_embeddings_model_dims`.
- `002_custom_topics.sql`: Adds `source` (CHECK `('auto', 'manual')`) and `prompt` columns to `topics`.
- `003_editions_and_coverage.sql`: Adds `editions`, `edition_topic_briefs` (`cited_article_ids TEXT NOT NULL DEFAULT '[]'`), and `previous_coverage_cache` (`items_json TEXT NOT NULL`).

### Test Harness (`internal/db/testutil.go`)
- `NewTestDB(t *testing.T) *DB`: creates `filepath.Join(t.TempDir(), "test.db")`, opens with `Open`, runs `Migrate`, registers `t.Cleanup(func() { _ = d.Close() })`. Zero external Postgres server required!

## Execution Waves (DeepSeek 4.1 Flash Implementers + 2-Round Reviews + Backstop)

1. **Wave 1:** `internal/db/` (1A) + `internal/config/` & `internal/model/deps_anchor.go` (1B) -> 2-round DeepSeek 4.1 flash review -> commit.
2. **Wave 2:** `internal/jobs/` (2A) + `internal/feeds/` (2B) + `internal/ranking/` (2C) + `cmd/pg2sqlite/` (2D) -> 2-round DeepSeek 4.1 flash review -> commit.
3. **Wave 3:** `internal/importer/` (3A) + `internal/clustering/` (3B) + `internal/service/` (3C) -> 2-round DeepSeek 4.1 flash review -> commit.
4. **Wave 4:** `internal/api/` tests + `internal/app/` + `cmd/edition/` (4A) + Docker/Compose/Makefile/.env.example/README (4B) -> 2-round DeepSeek 4.1 flash review -> commit.
5. **Wave 5 (Backstop + Live Migration + Deploy):** Full test/vet/race/build verification, zero `pgx`/`pgvector` in `cmd/edition` dependency graph, migrate Jesse's live Postgres DB -> SQLite with 100% row-count + integrity verification, deploy single-container SQLite Edition on `magic-kingdom:8080`, verify live UI/API/FTS5/Previous Coverage, merge to `main`, push to `obra/edition`.
