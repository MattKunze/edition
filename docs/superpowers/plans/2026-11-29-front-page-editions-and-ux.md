# Front Page Editions, Historical Previous Coverage, and Card UX Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace Edition's horizontal mobile topic bar with a dated Front Page Edition home view, backfill embeddings across the 427k-article archive to power HNSW-indexed expandable Previous Coverage on any story or article, keep already-read posts visible by default in Topic and Feed streams, and replace cryptic top-right card icons with unmistakable labeled actions and thumb-friendly mobile mark-as-read.

**Architecture:** Persist dated briefings in dedicated `editions` and `edition_topic_briefs` tables (generated every 6 hours and on demand, synced into IndexedDB via `/api/sync` for instant offline boot). Run a low-priority newest-first batched `ArticleEmbedder.EmbedArchiveBatch` backfill across `articles`, enabling on-demand cached `CoverageService` lookups over exact partial HNSW pgvector index expressions plus System One decider filtering. On the frontend, make `frontpage` the default scope, retire `TopicPills`, default `topic` and `feed` scopes to `filter="all"`, and move card triage to a clean labeled bottom action bar with inline expandable `PreviousCoveragePanel`.

**Tech Stack:** Go 1.24+, Postgres 17 + pgvector, LunaRoute (`emb-qwen3`, `pplx-decider-v1.3`, `deepseek-4.1-flash-background`), React 19, TypeScript, Tailwind CSS v4, Vitest, IndexedDB (`edition-offline-v2`).

**Spec:** `docs/superpowers/specs/2026-11-29-front-page-editions-and-ux-design.md`

## Global Constraints

- Zero Push or Notification APIs anywhere in the PWA or Service Worker.
- Real Postgres 17 + pgvector tests for Go packages (`EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable"`); no SQL mocks.
- All new HTTP routes under `auth.RequireAuth` with `Cache-Control: no-store`.
- All rendered LLM Markdown sanitized with `bluemonday` UGC policy (`target="_blank"` on fully qualified links); all frontend external links validated via `safeExternalUrl`.
- Every new UI surface follows `/home/jesse/.config/evener/skills/designing-for-iphone-duo-safari/` (all four physical safe-area insets via `--safe-top`/`--safe-right`/`--safe-bottom`/`--safe-left`, `100dvh`, `16px` coarse-pointer inputs, no horizontal overflow on 382px to 951px).
- Never drop `edition-offline-v2` IndexedDB backwards compatibility (keep `OFFLINE_DB_VERSION = 1`, store `latest_edition` and cached previous coverage in existing `meta` store).
- Keep all desktop keyboard shortcuts working (`j`, `k`, `n`, `p`, `m`, `s`, `+`, `-`, `o`, `v`, `r`, `g a`, `g s`, plus new `g h` for Front Page) and keep swipe triage working on mobile.
- Commit provenance trailer on every commit: `Co-authored-by: Evener bbec322 (vertex-arc/gemini-4-neon) <03556TUz5i3QUGdYud58n7@magic-kingdom>`.

## Review Focus

1. **AI disabled (`ai_enabled: false`) with zero editions:** `GET /api/editions/latest` must return HTTP 200 `{ edition: null, generating: false, ai_enabled: false }`, and `<FrontPage />` must render a useful topic directory with unread counts rather than an infinite loading spinner (pinned in Task 3 and Task 8).
2. **Hallucinated LLM `cited_article_ids` or malicious links:** `EditionGenerator` must filter `cited_article_ids` strictly against the exact article IDs supplied in that topic's prompt and sanitize Markdown HTML via `bluemonday` (pinned in Task 3).
3. **Cluster centroid model mismatch in Previous Coverage:** When `story_clusters.embedding_model != cfg.EmbedModel`, `CoverageService` must ignore the stale centroid and compute the normalized mean of member `article_embeddings` for `cfg.EmbedModel` (pinned in Task 4).
4. **HNSW partial index matching and 24-hour burst exclusion:** `CoverageService` must use exact partial HNSW cast expressions for 768/1024/3584 dims and exclude same-cluster articles and posts within 24 hours of `refTime` (pinned in Task 4).
5. **Backfill yielding to live jobs and never re-clustering old posts:** `EmbedArchiveBatch` must embed newest-first without enqueuing `story_cluster` or `topic_assign` jobs, and `runEmbedBackfill` must pause when live `jobs` are pending (pinned in Task 2 and Task 5).

---

### Task 1: Migration `003_editions_and_coverage.sql`, Domain Models, Config, and Job Kind

**Files:**
- Create: `internal/db/migrations/003_editions_and_coverage.sql`
- Create: `internal/db/editions_migration_test.go`
- Modify: `internal/model/model.go`
- Modify: `internal/config/config.go`
- Modify: `internal/jobs/queue.go`

**Interfaces:**
- Produces:
  - Tables: `editions`, `edition_topic_briefs`, `previous_coverage_cache`
  - `model.Edition`, `model.EditionSummary`, `model.EditionTopicBrief`, `model.LatestEditionResponse`, `model.PreviousCoverageItem`, `model.PreviousCoverage`
  - `model.HealthStatus.EmbeddedArticleCount int64` (`json:"embedded_article_count"`)
  - `model.SyncSnapshot.LatestEdition *model.Edition` (`json:"latest_edition,omitempty"`)
  - `config.Config.EmbedBackfill bool` (`EDITION_EMBED_BACKFILL`, default `true`) and `config.Config.Timezone string` (`EDITION_TIMEZONE`, default `"UTC"`)
  - `jobs.KindEditionGenerate = "edition_generate"`

- [ ] **Step 1: Write failing migration and config tests**

In `internal/db/editions_migration_test.go`:
- `TestMigrateCreatesEditionsAndPreviousCoverageTables`: opens `db.NewTestPool(t)`, inserts an `editions` row with `cadence='edition'`, inserts a linked `edition_topic_briefs` row referencing an inserted `topics` row, deletes the `topics` row and verifies `edition_topic_briefs.topic_id` becomes `NULL` while `topic_name` persists; verifies invalid `cadence` fails CHECK constraint; verifies `previous_coverage_cache` PK `(target_type, target_id)` and CHECK constraint on `target_type IN ('cluster', 'article')`.
- In `internal/config/config_test.go` (append): `TestLoadEmbedBackfillAndTimezoneDefaults` verifying `EmbedBackfill == true` and `Timezone == "UTC"` by default, and `EDITION_EMBED_BACKFILL=false`, `EDITION_TIMEZONE=America/New_York` overrides.

- [ ] **Step 2: Run tests to verify they fail**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test ./internal/db ./internal/config -run 'TestMigrateCreatesEditionsAndPreviousCoverageTables|TestLoadEmbedBackfillAndTimezoneDefaults'`
Expected: FAIL (tables / config fields undefined).

- [ ] **Step 3: Implement migration, models, config fields, and job constant**

1. Create `internal/db/migrations/003_editions_and_coverage.sql` matching Spec Section 5.1 verbatim (`editions`, `idx_editions_cadence_period`, `edition_topic_briefs`, `idx_edition_topic_briefs_edition`, `previous_coverage_cache`).
2. Update `internal/model/model.go`:
   - Add `EditionTopicBrief`: `ID int64`, `EditionID int64`, `TopicID *int64`, `TopicName string`, `TopicSlug string`, `TopicSource string`, `SortOrder int`, `SummaryMD string`, `SummaryHTML string`, `CitedArticleIDs []int64`, `StoryCount int`, `UnreadCount int`, `IsDimmed bool`, `FeedbackValue int16`, `CreatedAt time.Time`.
   - Add `EditionSummary`: `ID int64`, `Cadence string`, `Title string`, `PeriodStart time.Time`, `PeriodEnd time.Time`, `SourceArticleCount int`, `CreatedAt time.Time`.
   - Add `Edition`: embeds/carries `EditionSummary` fields plus `SummaryMD string`, `SummaryHTML string`, `TopicBriefs []EditionTopicBrief`.
   - Add `LatestEditionResponse`: `Edition *Edition`, `Generating bool`, `AIEnabled bool`.
   - Add `PreviousCoverageItem`: `Kind string`, `ID int64`, `ArticleID int64`, `Headline string`, `FeedTitle string`, `SourceCount int`, `URL string`, `Snippet string`, `PublishedAt time.Time`, `IsRead bool`, `Confidence float64`.
   - Add `PreviousCoverage`: `Items []PreviousCoverageItem`, `Cached bool`, `EmbeddedCoveragePct int`.
   - Add `EmbeddedArticleCount int64` (`json:"embedded_article_count"`) to `HealthStatus` and `LatestEdition *Edition` (`json:"latest_edition,omitempty"`) to `SyncSnapshot`.
3. Update `internal/config/config.go` with `EmbedBackfill bool` (`EDITION_EMBED_BACKFILL`, default `true`) and `Timezone string` (`EDITION_TIMEZONE`, default `"UTC"`).
4. Add `KindEditionGenerate = "edition_generate"` to `internal/jobs/queue.go`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test -count=1 ./internal/db ./internal/config ./internal/model ./internal/jobs && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

Commit files with message `Add migration 003, models, config, and job kind for Editions and Previous Coverage` and required trailer.

---

### Task 2: Newest-First Historical Embedding Backfill (`EmbedArchiveBatch`), CLI, and Health Count

**Files:**
- Modify: `internal/clustering/embed.go`
- Modify: `internal/clustering/embed_test.go`
- Modify: `internal/service/feeds.go`
- Modify: `internal/service/feeds_test.go` (or existing health test)
- Modify: `cmd/edition/main.go`
- Modify: `cmd/edition/main_test.go`

**Interfaces:**
- Consumes: `model.HealthStatus.EmbeddedArticleCount`, `config.Config.EmbedModel`, `clustering.formatEmbeddingInput`
- Produces:
  - `(e *ArticleEmbedder) EmbedArchiveBatch(ctx context.Context, batchSize int) (int, error)`
  - `(s *FeedService) WithEmbedModel(modelName string) *FeedService` (so `GetHealth` counts embeddings for active model when set, or distinct `article_id`s when empty)
  - CLI subcommand `edition embed-backfill [--batch-size 64] [--limit 0]`

- [ ] **Step 1: Write failing tests**

1. In `internal/clustering/embed_test.go`: `TestArticleEmbedderEmbedArchiveBatchNewestFirstAndNoDownstreamJobs`:
   - Seeds 5 articles with distinct `published_at` timestamps; pre-embeds the 2nd newest for `e.modelName`.
   - Calls `EmbedArchiveBatch(ctx, 2)` -> returns `(2, nil)` embedding the 1st and 3rd newest articles (newest-first, skipping already embedded!).
   - Asserts `jobs` table has `0` rows enqueued (no `story_cluster` or `topic_assign` jobs created for archive backfill!).
   - Calls `EmbedArchiveBatch(ctx, 10)` -> returns `(2, nil)` for remaining 2, then next call returns `(0, nil)`.
2. In `internal/service/feeds_test.go` (or API health test): assert `GetHealth` populates `EmbeddedArticleCount` matching rows in `article_embeddings`.
3. In `cmd/edition/main_test.go`: assert `edition embed-backfill --help` exits 0 and invalid `--batch-size 0` exits 2.

- [ ] **Step 2: Run tests to verify they fail**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test ./internal/clustering ./internal/service ./cmd/edition -run 'TestArticleEmbedderEmbedArchiveBatch|Health|EmbedBackfill'`
Expected: FAIL (`EmbedArchiveBatch` undefined).

- [ ] **Step 3: Implement `EmbedArchiveBatch`, `GetHealth` embedded count, and `embed-backfill` CLI**

1. In `internal/clustering/embed.go`: implement `EmbedArchiveBatch(ctx context.Context, batchSize int) (int, error)`:
   - Default `batchSize = 64` when `<= 0`.
   - Query `SELECT a.id, a.title, COALESCE(a.content_text, ''), COALESCE(a.extracted_text, '') FROM articles a LEFT JOIN article_embeddings e ON e.article_id = a.id AND e.model = $1 WHERE e.article_id IS NULL ORDER BY a.published_at DESC, a.id DESC LIMIT $2`.
   - Return `(0, nil)` when 0 rows.
   - Format all inputs with `formatEmbeddingInput(e.modelName, ...)`, call `e.embedder.Embed(ctx, e.modelName, texts)` once, validate counts/non-empty vectors, and upsert all vectors inside a single Postgres transaction (`ON CONFLICT (article_id, model) DO UPDATE ...`). Enqueue NO jobs.
2. In `internal/service/feeds.go`: add optional `embedModel string` + `WithEmbedModel(model string) *FeedService`, and query `EmbeddedArticleCount` in `GetHealth` (`WHERE model = $1` when `embedModel != ""`, else `SELECT count(DISTINCT article_id) FROM article_embeddings`).
3. In `cmd/edition/main.go`: add `embed-backfill` subcommand (`--batch-size 64`, `--limit 0`) looping `EmbedArchiveBatch` until done or limit reached, honoring SIGINT/SIGTERM and printing progress.

- [ ] **Step 4: Run tests to verify they pass**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test -count=1 ./internal/clustering ./internal/service ./cmd/edition && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

Commit with message `Add newest-first archive embedding backfill, CLI subcommand, and health count` and required trailer.

---

### Task 3: Dated Edition Generator (`internal/clustering/edition.go`) and Edition Service (`internal/service/editions.go`)

**Files:**
- Create: `internal/clustering/edition.go`
- Create: `internal/clustering/edition_test.go`
- Create: `internal/service/editions.go`
- Create: `internal/service/editions_test.go`

**Interfaces:**
- Consumes: `model.Edition`, `model.EditionSummary`, `model.EditionTopicBrief`, `model.LatestEditionResponse`, `model.TextGenerator`, `model.JobEnqueuer`, `jobs.KindEditionGenerate`, `service.ErrNotFound`, `service.ErrUnavailable`
- Produces:
  - `clustering.NewEditionGenerator(pool *pgxpool.Pool, llm model.TextGenerator, modelName, timezone string, sanitizeHTML func(string) string) *EditionGenerator`
  - `(g *EditionGenerator) GenerateEdition(ctx context.Context, now time.Time) (*model.Edition, error)`
  - `(g *EditionGenerator) HasNewArticlesSinceLatest(ctx context.Context) (bool, error)`
  - `service.NewEditionService(pool *pgxpool.Pool, queue model.JobEnqueuer, aiEnabled bool) *EditionService`
  - `(s *EditionService) GetLatest(ctx context.Context) (*model.LatestEditionResponse, error)`
  - `(s *EditionService) GetLatestEditionIfNewer(ctx context.Context, since *time.Time) (*model.Edition, error)`
  - `(s *EditionService) ListEditions(ctx context.Context, limit int) ([]model.EditionSummary, error)`
  - `(s *EditionService) GetEdition(ctx context.Context, id int64) (*model.Edition, error)`
  - `(s *EditionService) RequestRefresh(ctx context.Context) (string, error)` (returns `"queued"` or `"already_running"`)

- [ ] **Step 1: Write failing tests**

1. In `internal/clustering/edition_test.go`:
   - `TestEditionGeneratorBuildsDatedEditionAndValidatesCitations`:
     - Seeds 2 active topics (1 auto, 1 manual custom) + 1 dimmed topic (`feedback value=-1`) + clustered and standalone articles in last 48h.
     - Stub LLM returns Markdown with inline source links + `cited_article_ids` containing BOTH a real input article ID and a hallucinated ID (`999999`), plus a top-level blurb.
     - Calls `GenerateEdition(ctx, now)`:
       - Verifies 1 `editions` row + 2 `edition_topic_briefs` rows persisted (dimmed topic excluded).
       - Verifies `999999` was stripped from `cited_article_ids` while the valid ID stayed.
       - Verifies `SummaryHTML` is sanitized HTML with `target="_blank"` on links.
       - Verifies second call computes `period_start` clamped cleanly from first edition's `period_end`.
   - `TestEditionGeneratorSkipsWhenNoRecentArticles`: verifies clean error or nil handling when 0 articles exist, and verifies `HasNewArticlesSinceLatest`.
2. In `internal/service/editions_test.go`:
   - `TestEditionServiceLatestEnrichmentListAndRefreshDedupe`:
     - When `aiEnabled=false` and 0 editions: `GetLatest` returns `{ Edition: nil, Generating: false, AIEnabled: false }`, and `RequestRefresh` returns `ErrUnavailable`.
     - When `aiEnabled=true`: `RequestRefresh` enqueues `KindEditionGenerate` returning `"queued"`, second immediate call returns `"already_running"` and `GetLatest` reports `Generating: true`.
     - After inserting a dated edition + topic brief, `GetLatest` enriches `TopicBriefs[0].UnreadCount` with live unread count from DB and `GetEdition(id)` returns historical edition even after the topic is deleted.

- [ ] **Step 2: Run tests to verify they fail**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test ./internal/clustering ./internal/service -run 'TestEdition'`
Expected: FAIL (types undefined).

- [ ] **Step 3: Implement `internal/clustering/edition.go` and `internal/service/editions.go`**

1. `internal/clustering/edition.go`:
   - Window calculation: `periodEnd = now.UTC()`; load latest `period_end` for `cadence='edition'`; if none, `periodStart = periodEnd - 48h`; else clamp `latest.PeriodEnd` to `[periodEnd - 48h, periodEnd - 6h]`.
   - Active non-dimmed topics ordered identically to sidebar (`SortScore DESC, lower(name), id`), loading top 12 ranked clusters/standalone articles per topic in `[periodStart, periodEnd]` (widen to 7 days if 0 in primary window; skip if 0 in 7 days).
   - Run up to 4 concurrent LLM calls for per-topic briefs (`summary_md`, `cited_article_ids`). Strictly filter `cited_article_ids` to the set of article IDs passed into that topic's prompt! Render Markdown via `goldmark` + sanitize via `bluemonday` (same policy as `OverviewGenerator`).
   - Run 1 LLM synthesis call across all generated topic briefs to produce the top-level Front Page blurb (`summary_md`, rendered + sanitized to `summary_html`).
   - Format server title from `periodEnd` in `time.LoadLocation(timezone)` (fallback UTC): `<Weekday>, <Mon> <Day> · <Morning|Afternoon|Evening|Overnight> Edition`.
   - Persist `editions` and `edition_topic_briefs` in one Postgres transaction.
2. `internal/service/editions.go`:
   - `GetLatest`: checks whether a `KindEditionGenerate` job is `'pending'` or `'running'` -> sets `Generating`, loads latest `'edition'` row + briefs enriched with live `unread_count`, `is_dimmed`, `feedback_value` via LEFT JOIN on active topics.
   - `GetLatestEditionIfNewer(ctx, since)`: returns latest edition if `since == nil` or `latest.CreatedAt >= *since` (used by `StreamService.GetSync`).
   - `ListEditions(ctx, limit)` (default 30, max 100) and `GetEdition(ctx, id)` (`ErrNotFound` on missing).
   - `RequestRefresh(ctx)`: returns `ErrUnavailable` if `!s.aiEnabled || s.queue == nil`; checks for existing `'pending'`/`'running'` `KindEditionGenerate` job -> `"already_running"`, else enqueues and returns `"queued"`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test -race -count=1 ./internal/clustering ./internal/service && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

Commit with message `Add dated Edition generator and EditionService with live unread enrichment` and required trailer.

---

### Task 4: HNSW-Indexed Previous Coverage Engine (`internal/service/coverage.go`)

**Files:**
- Create: `internal/service/coverage.go`
- Create: `internal/service/coverage_test.go`

**Interfaces:**
- Consumes: `model.PreviousCoverage`, `model.PreviousCoverageItem`, `model.Embedder`, `model.Decider`, `service.ErrNotFound`
- Produces:
  - `service.NewCoverageService(pool *pgxpool.Pool, embedder model.Embedder, decider model.Decider, embedModel, deciderModel string) *CoverageService`
  - `(s *CoverageService) GetClusterPreviousCoverage(ctx context.Context, clusterID int64, refresh bool) (*model.PreviousCoverage, error)`
  - `(s *CoverageService) GetArticlePreviousCoverage(ctx context.Context, articleID int64, refresh bool) (*model.PreviousCoverage, error)`

- [ ] **Step 1: Write failing real-Postgres tests in `internal/service/coverage_test.go`**

- `TestCoverageServiceClusterAndArticlePreviousCoverage`:
  - Seeds a current cluster (with 2 member articles published today and a **stale centroid from an older model** `old-model`, while member articles have `emb-qwen3` 1024-dim vectors!) + a related historical cluster (2 articles published 20 days ago, high cosine similarity) + a related standalone post (published 60 days ago) + an unrelated post + a same-day post (only 2 hours older — MUST be excluded by the 24-hour burst cutoff!).
  - Stub decider approves the 20-day-old cluster and 60-day-old standalone post (`0.88`, `0.81`) and rejects noise (`0.15`).
  - Calls `GetClusterPreviousCoverage(ctx, clusterID, false)`:
    - Verifies stale `old-model` centroid was ignored and member embeddings averaged instead.
    - Verifies historical 2-article cluster collapsed into ONE item (`kind: "cluster"`, `source_count: 2`).
    - Verifies same-day post (< 24h older) and same-cluster members were excluded.
    - Verifies results sorted newest-first, `Cached == false`, `EmbeddedCoveragePct > 0`.
  - Calls `GetClusterPreviousCoverage(ctx, clusterID, false)` again with a counter asserting decider was NOT called again and `Cached == true`!
  - Calls with `refresh == true` -> recomputes and returns `Cached == false`.
  - Tests `GetArticlePreviousCoverage` on a standalone article and `ErrNotFound` on nonexistent ID.

- [ ] **Step 2: Run test to verify it fails**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test ./internal/service -run TestCoverageService`
Expected: FAIL (`NewCoverageService` undefined).

- [ ] **Step 3: Implement `internal/service/coverage.go`**

- Cache lookup in `previous_coverage_cache` (`target_type`, `target_id`, matching `embedding_model`, `generated_at >= now() - interval '24 hours'`) unless `refresh`.
- Target vector resolution:
  - Cluster: verify exists (`ErrNotFound` if missing); use `story_clusters.centroid` ONLY when `embedding_model == s.embedModel`, otherwise average & L2-normalize member `article_embeddings` for `s.embedModel`; `refTime = first_published_at`.
  - Article: verify exists (`ErrNotFound` if missing); load `article_embeddings` for `s.embedModel`, or if missing and `s.embedder != nil`, embed `title + "\n" + excerpt` and upsert into `article_embeddings`; `refTime = published_at`; exclude self + any same-cluster siblings.
- Vector query over `article_embeddings` using exact partial HNSW expressions:
  - `dims == 1024`: `WHERE e.model = $1 AND e.dims = 1024 ... ORDER BY (e.embedding::vector(1024)) <=> $2::vector(1024)`
  - `dims == 768`: `WHERE e.model = $1 AND e.dims = 768 ... ORDER BY (e.embedding::vector(768)) <=> $2::vector(768)`
  - `dims == 3584`: `WHERE e.model = $1 AND e.dims = 3584 ... ORDER BY (e.embedding::halfvec(3584)) <=> $2::halfvec(3584)`
  - Fallback for non-standard test dimensions: `WHERE e.model = $1 AND e.dims = $2 ORDER BY e.embedding <=> $3`.
  - Filter `a.published_at < refTime - interval '24 hours'`, `NOT (a.id = ANY($excludeIDs))`, `similarity >= 0.50`, `LIMIT 40`.
- Collapse hits belonging to the same historical `story_cluster` into one representative item (`kind: "cluster"`, cluster headline, source count, cluster `is_read`, `last_published_at`, lead article URL/snippet), keeping up to 20 distinct candidates.
- When `s.decider != nil`, run bounded parallel decider checks (up to 6 workers, 30s timeout) asking whether the earlier item provides relevant prior context on the same company, product, person, or ongoing issue, keeping scores `>= 0.65` (when `s.decider == nil`, keep vector similarity `>= 0.65` directly).
- Sort passing items by `PublishedAt DESC, Confidence DESC`, cap at 8, upsert into `previous_coverage_cache`, compute `embedded_coverage_pct` (`round(100 * embedded / total)`), and return.

- [ ] **Step 4: Run tests to verify they pass**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test -race -count=1 ./internal/service && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

Commit with message `Add HNSW-indexed on-demand cached Previous Coverage service` and required trailer.

---

### Task 5: HTTP API Routes, `/api/sync` LatestEdition Integration, and `App` Scheduler + Backfill Wiring

**Files:**
- Create: `internal/api/handlers_editions.go`
- Create: `internal/api/handlers_coverage.go`
- Create: `internal/api/handlers_editions_coverage_test.go`
- Modify: `internal/api/router.go`
- Modify: `internal/service/sync.go`
- Modify: `internal/service/sync_test.go`
- Modify: `internal/app/app.go`

**Interfaces:**
- Consumes: `service.EditionService`, `service.CoverageService`, `clustering.EditionGenerator`, `clustering.ArticleEmbedder.EmbedArchiveBatch`, `jobs.KindEditionGenerate`
- Produces:
  - `GET /api/editions`, `GET /api/editions/latest`, `GET /api/editions/{id}`, `POST /api/editions/refresh`
  - `GET /api/clusters/{id}/previous-coverage`, `GET /api/articles/{id}/previous-coverage`
  - `StreamService.WithEditions(editions *EditionService) *StreamService` so `GET /api/sync` carries `LatestEdition` on full sync and on deltas when newer than `effectiveSince`
  - Background 6-hour edition scheduler + startup gate and low-priority `runEmbedBackfill` loop in `App.RunServer`

- [ ] **Step 1: Write failing API and sync tests**

1. In `internal/api/handlers_editions_coverage_test.go`:
   - `TestAPIEditionsAndPreviousCoverageRoutes`:
     - Verifies `GET /api/editions/latest` returns 200 `{ edition: null, generating: false, ai_enabled: false }` with `Cache-Control: no-store`.
     - Verifies `POST /api/editions/refresh` returns 503 when AI disabled and 202 `{ status: "queued" }` when AI enabled + dedupes to `"already_running"`.
     - Verifies `GET /api/editions` lists seeded editions and `GET /api/editions/{id}` returns 200 (404 on unknown ID).
     - Verifies `GET /api/clusters/{id}/previous-coverage` and `GET /api/articles/{id}/previous-coverage` return 200 with `Cache-Control: no-store` and 404 on missing IDs.
     - Verifies `RequireAuth` rejects unauthenticated calls to all 6 endpoints with 401 when auth is enabled.
2. In `internal/service/sync_test.go`:
   - Extend `TestStreamServiceGetSyncFullAndIncrementalDelta` to assert `LatestEdition` is returned on full sync, omitted on unchanged delta sync, and returned on delta sync when a new edition is created after `since`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test ./internal/api ./internal/service -run 'TestAPIEditionsAndPreviousCoverageRoutes|TestStreamServiceGetSync'`
Expected: FAIL (routes / `WithEditions` undefined).

- [ ] **Step 3: Implement handlers, router registration, `/api/sync` edition hook, and `App` wiring**

1. Create `internal/api/handlers_editions.go` and `internal/api/handlers_coverage.go` setting `Cache-Control: no-store` on every response.
2. Add `Editions *service.EditionService` and `Coverage *service.CoverageService` to `api.RouterDeps` and `handlers`, registering all 6 routes under `auth.RequireAuth` in `internal/api/router.go`.
3. Update `internal/service/stream.go` / `internal/service/sync.go` to add `editions *EditionService` + `WithEditions(*EditionService) *StreamService`, calling `s.editions.GetLatestEditionIfNewer(ctx, effectiveSincePtr)` during `GetSync`.
4. Update `internal/app/app.go`:
   - Wire `feedService.WithEmbedModel(cfg.EmbedModel)`, `EditionGenerator`, `EditionService`, `CoverageService`, `stream.WithEditions(editionService)`, and pass `Editions`/`Coverage` to `api.NewRouter`.
   - Register `KindEditionGenerate` handler in `registerHandlers()`.
   - Start `runEditionScheduler(ctx)` (startup check if 0 editions + 6-hour ticker calling `HasNewArticlesSinceLatest` before enqueuing `KindEditionGenerate` with 6h bucket dedupe key).
   - Start `runEmbedBackfill(ctx)` when `a.aiReady && a.Cfg.EmbedBackfill`: checks pending/running live `jobs` count first (sleeps 5s if > 0), runs `a.Embedder.EmbedArchiveBatch(ctx, 64)`, sleeps 500ms between batches, backs off exponentially up to 5m on error, and sleeps 30m when `0` unembedded articles remain.

- [ ] **Step 4: Run tests to verify they pass**

Run: `EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test -race -count=1 ./internal/api ./internal/service ./internal/clustering && go test -count=1 ./... && go vet ./...`
Expected: PASS across all Go packages.

- [ ] **Step 5: Commit**

Commit with message `Wire Editions and Previous Coverage HTTP API, /api/sync, scheduler, and backfill worker` and required trailer.

---

### Task 6: Frontend API Types/Client, Offline IndexedDB Edition & Coverage Cache, and `readerStore`

**Files:**
- Modify: `web/src/api/types.ts`
- Modify: `web/src/api/client.ts`
- Modify: `web/src/lib/offlineStore.ts`
- Modify: `web/src/lib/offlineStore.test.ts`
- Modify: `web/public/sw.js`
- Modify: `web/src/state/readerStore.ts`
- Modify: `web/src/state/readerStore.test.ts`

**Interfaces:**
- Consumes: Task 5 API contracts (`/api/editions*`, `/api/clusters/{id}/previous-coverage`, `/api/articles/{id}/previous-coverage`, `SyncSnapshot.latest_edition`)
- Produces:
  - `StreamScope = 'frontpage' | 'all' | 'topic' | 'feed' | 'saved'`
  - `Edition`, `EditionSummary`, `EditionTopicBrief`, `LatestEditionResponse`, `PreviousCoverage`, `PreviousCoverageItem` in `web/src/api/types.ts`
  - `apiClient.getLatestEdition`, `listEditions`, `getEdition`, `refreshEdition`, `getClusterPreviousCoverage`, `getArticlePreviousCoverage`
  - `OfflineStore.saveLatestEdition`, `loadLatestEdition`, `savePreviousCoverage`, `loadPreviousCoverage` (stored inside `meta` store keeping `OFFLINE_DB_VERSION = 1`)
  - `ReaderStore`: defaults to `scope = 'frontpage'`, switches default `filter` per scope (`'all'` -> `'unread'`, `'topic'`/`'feed'` -> `'all'`, `'saved'` -> `'all'`), exposes `edition`, `editionList`, `editionLoading`, `editionGenerating`, `aiEnabled`, `selectEdition(id: number | null)`, `refreshEdition()`, `loadPreviousCoverage(kind, id, refresh?)`, `previousCoverageByKey`

- [ ] **Step 1: Write failing frontend tests**

1. In `web/src/lib/offlineStore.test.ts`: test `applySyncSnapshot` persists `latest_edition` in `meta`, `loadLatestEdition` returns it, `savePreviousCoverage` / `loadPreviousCoverage` caches and caps entries (max 50), and `clearAll` wipes both.
2. In `web/src/state/readerStore.test.ts`:
   - Update existing stream tests to explicitly call `selectScope('all')` where they assume starting on `'all'`, OR keep helper `renderLoadedStore()` selecting `'all'` so all 14 existing tests stay intact!
   - Add `TestDefaultScopeIsFrontPageAndTopicFeedScopesDefaultToAllFilter`: verifies initial `scope === 'frontpage'`, `selectScope('topic', 7)` sets `filter === 'all'`, `selectScope('feed', 1)` sets `filter === 'all'`, `selectScope('all')` sets `filter === 'unread'`.
   - Add `TestEditionRefreshPollsUntilCompleteAndHydratesOffline`: verifies `refreshEdition()` sets `editionGenerating=true`, polls `/api/editions/latest` until new edition arrives, and cold offline boot loads `latestEdition` from `offlineStore`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `npm --prefix web test -- --run src/lib/offlineStore.test.ts src/state/readerStore.test.ts`
Expected: FAIL.

- [ ] **Step 3: Implement types, API client, offline store, `sw.js` snapshot mirror, and `readerStore`**

1. Update `web/src/api/types.ts` and `web/src/api/client.ts`.
2. Update `web/src/lib/offlineStore.ts` (`saveLatestEdition`, `loadLatestEdition`, `savePreviousCoverage`, `loadPreviousCoverage` capped to 50 entries inside `meta` store; `applySyncSnapshot` persists `snapshot.latest_edition` when present) and mirror `snapshot.latest_edition` persistence inside `applySnapshotInSW` in `web/public/sw.js`.
3. Update `web/src/state/readerStore.ts`:
   - Default `scope` = `'frontpage'`.
   - `selectScope(nextScope, nextScopeId)`: automatically sets `filter` to `'unread'` for `'all'` and `'all'` for `'topic'`, `'feed'`, `'saved'` (while `setFilter` / `toggleFilter` lets the user override inside the current scope!).
   - Load latest edition + edition list on boot (hydrating from `offlineStore.loadLatestEdition()` immediately for zero-spinner offline boot), poll every 4s while `editionGenerating` is true (cleaning up timer on unmount/logout), and expose `loadPreviousCoverage(kind, id, refresh)` with memory + `offlineStore` cache.
   - Skip `/api/stream` fetch when `scope === 'frontpage'` (refreshing sidebar + latest edition instead).

- [ ] **Step 4: Run tests to verify they pass**

Run: `node --check web/public/sw.js && npm --prefix web run typecheck && npm --prefix web test -- --run src/lib/offlineStore.test.ts src/state/readerStore.test.ts src/api/client.test.ts`
Expected: PASS.

- [ ] **Step 5: Commit**

Commit with message `Add frontend Edition and Previous Coverage API, offline store, and readerStore state` and required trailer.

---

### Task 7: Best-of-Breed `StoryCard` Labeled Action Footer and Expandable `PreviousCoveragePanel`

**Files:**
- Modify: `web/src/components/Icons.tsx`
- Create: `web/src/components/PreviousCoveragePanel.tsx`
- Create: `web/src/components/PreviousCoveragePanel.test.tsx`
- Modify: `web/src/components/StoryCard.tsx`
- Modify: `web/src/components/StreamList.tsx`
- Modify: `web/src/components/StreamList.test.tsx`

**Interfaces:**
- Consumes: `PreviousCoverage`, `PreviousCoverageItem`, `safeExternalUrl`, `formatAge`
- Produces:
  - `IconThumbUp`, `IconThumbDown`, `IconHistory`, `IconSliders`, `IconNewspaper`, `IconArrowLeft` in `Icons.tsx`
  - `PreviousCoveragePanel` component (`coverage`, `loading`, `error`, `onRetry`)
  - Updated `StoryCard` & `StreamList` accepting `previousCoverageByKey`, `loadingCoverageKeys`, `coverageErrorsByKey`, `onLoadPreviousCoverage(kind, id, refresh?)`
  - Calm top metadata row (zero bare top-right icons) + bottom Card Action Footer with explicit labeled `Mark read` / `Read`, `Save` / `Saved`, `Previous coverage`, and `More` / `Less` (compact `Tune` toggle on `< 640px`)

- [ ] **Step 1: Write failing tests**

1. Create `web/src/components/PreviousCoveragePanel.test.tsx`: tests loading state, empty state (`No earlier coverage found`), rendering historical clusters (`3 sources`) and standalone articles with sanitized external links, date labels, snippet, and `"Archive index 42% complete"` note when `< 100`.
2. Update `web/src/components/StreamList.test.tsx`:
   - Verify cards render visible labeled `Mark read` (flipping to `Read` when read), `Save` / `Saved`, `Previous coverage`, and `More` / `Less` (preserving accessible button names / aria-pressed states!).
   - Verify clicking `Previous coverage` invokes `onLoadPreviousCoverage('cluster', id)` and expands the inline panel.

- [ ] **Step 2: Run tests to verify they fail**

Run: `npm --prefix web test -- --run src/components/PreviousCoveragePanel.test.tsx src/components/StreamList.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement icons, `PreviousCoveragePanel`, and updated `StoryCard` + `StreamList`**

1. Add clean stroke-matched SVG icons (`IconThumbUp`, `IconThumbDown`, `IconHistory`, `IconSliders`, `IconNewspaper`, `IconArrowLeft`) to `web/src/components/Icons.tsx`.
2. Implement `web/src/components/PreviousCoveragePanel.tsx` (editorial indented timeline, `min-w-0 break-words`, safe external links via `safeExternalUrl`, relative/month date formatting, read indicator dot, archive progress subtitle when `< 100`, Retry button on error).
3. Update `web/src/components/StoryCard.tsx`:
   - Remove the 4 bare icon buttons from the top-right metadata bar so the metadata bar holds only the unread dot, source/cluster label, age, and topic chip.
   - Add a clean hairline-separated **Card Action Footer** (`mt-4 flex flex-wrap items-center gap-2 border-t border-border-subtle pt-3`) at the bottom of the card:
     - Primary button (`min-h-[38px]` on touch, `sm:min-h-[32px]`): `IconCheck` + **`Mark read`** (when unread, clear bordered pill) / **`Read`** (when read, quiet cobalt-tinted state), keeping accessible `aria-label` / `aria-pressed`.
     - Standalone `Save` / `Saved` button: `IconBookmark` + **`Save`** / **`Saved`** (amber accent when saved).
     - `Previous coverage` button (`aria-expanded`): `IconHistory` + **`Previous coverage`** + chevron; toggles inline `<PreviousCoveragePanel />` and triggers `onLoadPreviousCoverage(item.kind, item.id)` on first expand!
     - Relevance tuning on right (`ml-auto`): on `sm:flex` (`>= 640px`), clean labeled **`More`** (`IconThumbUp`) and **`Less`** (`IconThumbDown`); on `< 640px`, a compact **`Tune`** button (`IconSliders`) that toggles a clean 2-button inline strip (`More like this` / `Less like this`) so 382px–466px mobile cards never crowd!
   - Keep `SwipeRowFrame` and `MutedStrip` working cleanly.

- [ ] **Step 4: Run tests to verify they pass**

Run: `npm --prefix web run typecheck && npm --prefix web test -- --run src/components/PreviousCoveragePanel.test.tsx src/components/StreamList.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

Commit with message `Redesign StoryCard with labeled action footer and expandable Previous Coverage panel` and required trailer.

---

### Task 8: `FrontPage` Home View, Navigation Overhaul (Retiring `TopicPills`), and Full Integration

**Files:**
- Create: `web/src/components/FrontPage.tsx`
- Create: `web/src/components/FrontPage.test.tsx`
- Delete: `web/src/components/TopicPills.tsx`
- Modify: `web/src/components/Sidebar.tsx`
- Modify: `web/src/components/Sidebar.test.tsx`
- Modify: `web/src/components/MobileTabBar.tsx`
- Modify: `web/src/components/MobileTabBar.test.tsx`
- Modify: `web/src/hooks/useKeyboardNav.ts`
- Modify: `web/src/hooks/useKeyboardNav.test.ts`
- Modify: `web/src/components/ShortcutsModal.tsx`
- Modify: `web/src/App.tsx`
- Modify: `web/src/App.test.tsx`

**Interfaces:**
- Consumes: Task 6 `ReaderStore` (`scope='frontpage'`, `edition`, `editionList`, `editionGenerating`, `aiEnabled`, `refreshEdition`, `selectEdition`, `loadPreviousCoverage`), Task 7 `StoryCard`/`StreamList`
- Produces:
  - `<FrontPage />` home view formatted in browser local timezone, with past-edition selector, overarching blurb, vertical topic cards with sourced overviews, live unread badges, `Open topic`, `Mark topic read`, collapsible muted topics, and graceful AI-disabled fallback
  - Updated `Sidebar` (`Front Page`, `All Unread`, `Saved`), `MobileTabBar` (`Edition`, `Unread`, `Saved`, `Library`), mobile stream header (`← Edition` back button, visible `All | Unread` switch, Search toggle), `g h` shortcut, zero `TopicPills` anywhere

- [ ] **Step 1: Write failing tests**

1. Create `web/src/components/FrontPage.test.tsx`:
   - Renders dated edition masthead formatted from `period_end`, overarching blurb HTML (sanitized), and vertical topic cards with sourced overviews and live unread counts.
   - Clicking a topic card / `Open topic` calls `onSelectTopic(topicId)`.
   - Clicking `Refresh` calls `onRefreshEdition()`; shows generating status while `generating=true`.
   - Selecting a past edition from the edition picker calls `onSelectEdition(id)`.
   - When `aiEnabled=false` and `edition=null`, renders the topic directory with descriptions and unread counts (no endless spinner).
2. Update `web/src/components/MobileTabBar.test.tsx` for the 4 tabs (`Edition`, `Unread`, `Saved`, `Library`).
3. Update `web/src/components/Sidebar.test.tsx` (add `Front Page` scope test; remove deleted `TopicPills` test block).
4. Update `web/src/hooks/useKeyboardNav.test.ts` for `g h` (`onJumpFrontPage`).
5. Update `web/src/App.test.tsx`: verify app lands on Front Page (`data-testid="front-page"`), has zero `topic-pills` horizontal strip, tapping a topic card opens that topic stream showing read + unread posts (`All` selected by default) with a visible `← Edition` back button on mobile, and existing stream keyboard/triage tests work cleanly when switching to `All Unread`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `npm --prefix web test -- --run src/components/FrontPage.test.tsx src/components/MobileTabBar.test.tsx src/components/Sidebar.test.tsx src/App.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement `FrontPage.tsx`, update `Sidebar`, `MobileTabBar`, `useKeyboardNav`, `ShortcutsModal`, `App.tsx`, and delete `TopicPills.tsx`**

1. Build `web/src/components/FrontPage.tsx`:
   - Full 4-edge safe-area support (`safe-px-stream`), max-width `780px` centered editorial column.
   - Masthead: browser-local formatted date & edition period (`Sunday, Nov 29 · Morning Edition`), relative `Updated Xm ago`, past-edition `<select>` (when `editionList.length > 1`, `16px` safe on touch!), and quiet `Refresh` button (disabled while `generating` or `isOffline`).
   - Top-level **Overarching Blurb** rendered via `sanitizeHtml(edition.summary_html)` in calm editorial `Newsreader` / `edition-prose` typography.
   - Vertical stack of **Topic Briefing Cards** (`activeTopics` ordered by sidebar/edition order; custom topics get subtle cobalt dot):
     - Header: Topic name button (`Newsreader` 21px, opens topic), live unread count badge (`N unread` or `Caught up`), and chevron.
     - Body: Sourced editorial overview (`sanitizeHtml(brief.summary_html)`) with clickable inline source links.
     - Footer: Clear **`Open topic →`** button, **`Mark topic read`** button (when `unread > 0`), and compact `More` / `Less` topic tuning buttons.
   - Collapsible **`Muted topics (N)`** section at the bottom.
   - Graceful fallbacks: if `edition === null && generating`, show calm `"Building your first Edition..."` card with `"Open All Unread"` button + clickable topic list; if `edition === null && !aiEnabled`, show clean topic directory with topic descriptions and unread counts.
2. Delete `web/src/components/TopicPills.tsx` and remove its import/render from `web/src/App.tsx`.
3. Update `web/src/components/Sidebar.tsx` to put **Front Page** (`data-testid="scope-frontpage"`, `IconNewspaper`) as the top scope above `All Unread` and `Saved`.
4. Update `web/src/components/MobileTabBar.tsx` to 4 tabs: **Edition** (Front Page), **Unread** (`All Unread` with unread dot), **Saved**, **Library** (drawer).
5. Update `web/src/hooks/useKeyboardNav.ts` and `web/src/components/ShortcutsModal.tsx` to add `g h` -> Front Page Home.
6. Update `web/src/App.tsx`:
   - When `scope === 'frontpage'`: render `<FrontPage />` inside `<main>` (keeping desktop/mobile masthead clean and uncluttered).
   - When inside a stream (`all`, `topic`, `feed`, `saved`):
     - On mobile header: show `← Edition` back button when in `topic` or `feed` scope; add a crisp `Search` icon button in the mobile header (so Search is always 1 tap away!); and show a compact visible `All | Unread` filter switch right below/inside the mobile stream sub-header whenever in `topic`, `feed`, or `all` scope so toggling read visibility is effortless on every screen size!
     - Wire `previousCoverageByKey`, `loadingCoverageKeys`, `coverageErrorsByKey`, and `onLoadPreviousCoverage` into `<StreamList />`.

- [ ] **Step 4: Run full frontend and backend test suites + production builds**

Run:
```bash
node --check web/public/sw.js && \
npm --prefix web run typecheck && \
npm --prefix web test -- --run && \
npm --prefix web run build && \
EDITION_TEST_DATABASE_URL="postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable" go test -count=1 ./... && \
go vet ./... && \
CGO_ENABLED=0 go build -tags embed -o "$EVENER_SCRATCH_DIR/edition-frontpage-bin" ./cmd/edition
```
Expected: ALL PASS with zero errors.

- [ ] **Step 5: Commit**

Commit with message `Add Front Page home view, retire horizontal topic strip, and wire mobile navigation` and required trailer.
