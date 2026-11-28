# Edition Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development orchestrated as a 2-level fan-out tree (Top-level Orchestrator -> Subsystem Leads -> up to 5 parallel `lunaroute/deepseek-4.1-flash` leaf subagents per subsystem in isolated git worktrees). Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build **Edition** (`github.com/obra/edition`), a single-user web RSS/Atom feed reader and attention firewall with two-layer LunaRoute clustering (story clusters with neutral-POV overview articles + auto-discovered multi-label topic feeds), soft-dimmed interest ranking, Google Reader Layout A desktop/mobile UX, FreshRSS SQLite back-import, and a 7-day clustering model evaluation harness.

**Architecture:** A single Go binary (`edition`) embeds the Vite/React/TypeScript SPA (`go:embed`) and connects to Postgres 17 with `pgvector` via `docker compose`. Phase 0 establishes the Go module, Postgres migrations, canonical domain interfaces, and frontend scaffold; Wave 1 fans out 4 independent Subsystem Leads in parallel (each fanning out 5 parallel `lunaroute/deepseek-4.1-flash` leaf subagents over disjoint files/worktrees); Wave 2 wires the unified binary, runs Milestone 1 live import + 7-day `cluster-eval` against Jesse's FreshRSS snapshot, and verifies the Docker Compose deployment end to end.

**Tech Stack:** Go 1.24+, Postgres 17 (`pgvector/pgvector:pg17`), `jackc/pgx/v5`, `modernc.org/sqlite`, `mmcdole/gofeed`, `microcosm-cc/bluemonday`, `codeberg.org/readeck/go-readability/v2`, `yuin/goldmark`, React 19, TypeScript, Vite, Tailwind CSS, TanStack Query, Vitest + Testing Library, Playwright, Docker Compose.

**Spec:** `docs/superpowers/specs/2026-11-27-edition-design.md`

## Global Constraints

- Single user, open source under `github.com/obra/edition`: zero hardcoded personal hostnames, credentials, API keys, or local paths in committed code.
- Binds `0.0.0.0:8080` (`EDITION_ADDR`, default `:8080`) in Docker Compose for remote Tailscale access (`magic-kingdom`).
- Pure Go build (`CGO_ENABLED=0`) in multi-stage Docker image; use `modernc.org/sqlite` for FreshRSS import and permissively licensed Go dependencies only (no AGPL code from FreshRSS).
- LunaRoute API endpoints (all configurable via env vars, default base `https://gw.lunaroute.com/v1`):
  - `POST /v1/embeddings`: `emb-qwen3` (1024d default), `emb-nomic-moe` (768d), `emb-granite` (768d), `emb-nomic-code` (3584d).
  - `POST /v1/systemone`: `pplx-decider-v1.3` (default) and `djev` use `questions` (`type: "noul"|"choice"|"score"`, `instructions`) returning `answers.<k>.noul`; `clairic-flash` uses `fields` (`type: "boolean"|...`, `description`) returning `answers.<k>.value` and `confidence`.
  - `POST /v1/responses`: `deepseek-4.1-flash-background` for neutral-POV cluster overview articles and periodic topic discovery/naming.
- Cross-dimension embeddings: `article_embeddings` keys on `(article_id, model)` with untyped `vector` + partial expression HNSW indexes for `dims IN (768, 1024, 3584)` so models can be compared and switched without schema surgery.
- Canonical read/save state lives once on `articles.is_read` and `articles.is_saved` (with `state_updated_at` bumped on change). Reading/marking read in any view updates every Topic, Cluster, All Unread, and raw Feed immediately.
- Downvoting ("Not into this") soft-dims and sinks items in Ranked mode while keeping `is_read` unchanged; dimmed items remain visibly dimmed in-place in Chronological mode. Every stream has a Ranked / Chronological toggle.
- Future protocol readiness: business logic lives in `internal/service` (not HTTP handlers); auth middleware is scoped to Edition web/JSON routes; `articles` and `story_clusters` have monotonic `BIGSERIAL` IDs, `fetched_at`, and `state_updated_at`; raw `categories` remain preserved alongside `topics`.
- TDD discipline on every task; no mocked SQL or mocked E2E APIs (use real Postgres `pgvector` for backend/integration tests and real HTTP server for E2E). All test output must be clean.
- Implementation subagents run on `lunaroute/deepseek-4.1-flash` (never `-background` variants). Each subagent brief names exact owned paths, interfaces, acceptance checks, and size budget.

## Review Focus

1. **Hostile or malformed feed inputs (SSRF redirects, XSS HTML, missing/future `pubDate`, missing GUID):** Feed poller and readability hydrator must block loopback/private/link-local IPs even across HTTP 3xx redirects, strip `<script>`/`<iframe>`/`onerror` attributes via `bluemonday`, fall back to `fetched_at` on missing/invalid timestamps, clamp negative ages to `0` in ranking, and never panic on malformed XML. *(Pinned in Tasks A1, A2, A4, B5.)*
2. **Real FreshRSS SQLite edge cases (NULL columns, `date=0`, HTML-escaped entities like `Q&amp;A`, idempotent re-runs):** `edition import-freshrss` must handle NULL author/content/website, decode HTML entities in titles cleanly, preserve `is_read`/`is_favorite`, and produce zero duplicate rows when re-run against the same snapshot. *(Pinned in Task A5.)*
3. **LunaRoute rate limits (HTTP 429), markdown-fenced or malformed LLM JSON, and paywall hydration failures:** LunaRoute client must honor `Retry-After`/exponential backoff on 429/5xx, overview/topic parsers must strip code fences and surface retryable errors without corrupting existing clusters, and HTTP 403/timeout readability fetches must mark `extraction_status = 'failed'` and proceed to embed with feed text. *(Pinned in Tasks A2, B1, B3.)*
4. **Multi-topic cluster partial-read, full-read, and Mark-All-Read Undo semantics:** A 3-article cluster in two Topics must count as 1 unread unit in each Topic while >= 1 member is unread, clear from both Topics + All Unread + source feeds when all members are read, and Mark-All-Read Undo must only restore articles that were unread before the batch action. *(Pinned in Tasks C1, C2, C5.)*
5. **Keyboard focus trapping and rapid optimistic triage races:** Pressing `j`/`k`/`m`/`s`/`+`/`-`/`r` while typing in search or Add Feed modal must do nothing to stream items; rapid `j`/`m`/`-` sequences must keep optimistic read/dimmed state consistent and revert cleanly if an API call fails. *(Pinned in Tasks D1, D4, D5.)*

## Parallel Fan-Out Topology

```mermaid
flowchart TD
  O[Top-Level Orchestrator] --> P0[Phase 0: Foundation, Schema, Contracts, Web Scaffold]
  P0 --> LA[Lead A: Ingestion & FreshRSS]
  P0 --> LB[Lead B: LunaRoute, Clustering & Ranking]
  P0 --> LC[Lead C: Domain Service & HTTP API]
  P0 --> LD[Lead D: React Layout A SPA]

  LA --> A1[A1: URL Clean & SSRF]
  LA --> A2[A2: Sanitize & Hydrate]
  LA --> A3[A3: Discover & OPML]
  LA --> A4[A4: Feed Poller]
  LA --> A5[A5: FreshRSS Importer]

  LB --> B1[B1: LunaRoute Client]
  LB --> B2[B2: Postgres Job Queue]
  LB --> B3[B3: Story Cluster & Overview]
  LB --> B4[B4: Topic Discovery & Assign]
  LB --> B5[B5: Ranker & Cluster Eval]

  LC --> C1[C1: Stream & Sidebar Service]
  LC --> C2[C2: Read/Save/Feedback Service]
  LC --> C3[C3: Feed Management Service]
  LC --> C4[C4: Auth, Router & SPA Host]
  LC --> C5[C5: REST Handlers & Integration]

  LD --> D1[D1: API Client & Optimistic Store]
  LD --> D2[D2: Sidebar, Topic Pills & Feed Modal]
  LD --> D3[D3: Stream Rows & Cluster Overview Tabs]
  LD --> D4[D4: Keyboard Nav, Swipes & Modals]
  LD --> D5[D5: App Shell, PWA & UI Tests]

  LA --> W2[Wave 2: CLI Wiring, Live Milestone 1 Eval, Docker & E2E]
  LB --> W2
  LC --> W2
  LD --> W2
```

**Fan-out coordination rules:**
- **Phase 0** runs first on branch `feat/edition-mvp` so `go.mod`, `internal/model`, `internal/db`, migrations, and `web/package.json` exist before any Wave 1 worktree branches off.
- **Wave 1** dispatches 4 Subsystem Lead delegates (`agent_type="subagent"`, `model="lunaroute/deepseek-4.1-flash"`, `isolation="worktree"`, `delegation_allowance=1`) concurrently. Each Lead owns strictly disjoint directories and fans out up to 5 leaf subagents (`model="lunaroute/deepseek-4.1-flash"`, `isolation="worktree"`, `delegation_allowance=0`).
- Each Subsystem Lead merges its leaf branches into its subsystem worktree, verifies `go test` / `npm test` green with zero warnings/failures, runs a fresh reviewer pass on its subsystem diff, and reports back to the Orchestrator.
- **Wave 2** merges all 4 subsystem branches cleanly (disjoint file trees mean zero overlap), wires `cmd/edition`, runs Milestone 1 live import + 7-day `cluster-eval` on Jesse's FreshRSS snapshot, builds Docker Compose, and runs full backend + frontend + Playwright E2E verification.

---

## File Structure Map

- **Root & Infra:** `go.mod`, `go.sum`, `.gitignore`, `.env.example`, `compose.yaml`, `Dockerfile`, `Makefile`
- **Phase 0 Shared Core:**
  - `internal/config/config.go` (env config loading and validation)
  - `internal/model/model.go` (canonical structs & cross-subsystem interfaces)
  - `internal/db/db.go`, `internal/db/migrate.go`, `internal/db/migrations/001_init.sql`, `internal/db/testutil.go`
  - `web/package.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`, `web/embed.go`
- **Subsystem A (`internal/feeds`, `internal/importer`):**
  - `internal/feeds/urlclean.go`, `internal/feeds/ssrf.go`
  - `internal/feeds/sanitize.go`, `internal/feeds/hydrate.go`
  - `internal/feeds/discover.go`, `internal/feeds/opml.go`
  - `internal/feeds/poller.go`
  - `internal/importer/freshrss.go`
- **Subsystem B (`internal/lunaroute`, `internal/jobs`, `internal/clustering`, `internal/ranking`):**
  - `internal/lunaroute/client.go`, `embeddings.go`, `systemone.go`, `responses.go`
  - `internal/jobs/queue.go`
  - `internal/clustering/embed.go`, `story.go`, `overview.go`, `topics.go`, `kmeans.go`, `eval.go`
  - `internal/ranking/ranker.go`
- **Subsystem C (`internal/service`, `internal/api`):**
  - `internal/service/stream.go`, `mutations.go`, `feeds.go`
  - `internal/api/auth.go`, `router.go`, `handlers_stream.go`, `handlers_mutations.go`, `handlers_feeds.go`
- **Subsystem D (`web/src`, `web/public`):**
  - `web/src/api/types.ts`, `client.ts`; `web/src/state/readerStore.ts`
  - `web/src/components/Sidebar.tsx`, `TopicPills.tsx`, `FeedManagerModal.tsx`, `StreamList.tsx`, `StreamRow.tsx`, `ExpandedArticle.tsx`, `ExpandedCluster.tsx`, `ShortcutsModal.tsx`, `QuickSwitcher.tsx`, `LoginScreen.tsx`
  - `web/src/hooks/useKeyboardNav.ts`, `useSwipeTriage.ts`
  - `web/src/App.tsx`, `web/src/main.tsx`, `web/src/styles.css`, `web/public/manifest.webmanifest`
- **Wave 2 Integration & E2E:**
  - `internal/app/app.go`, `cmd/edition/main.go`, `e2e/reader.spec.ts`

---

## Phase 0: Foundation, Schema, Contracts, and Frontend Scaffold

### Task 0.1: Go Module, Config, Canonical Models, and Postgres `pgvector` Migrations

**Files:**
- Create: `go.mod`, `.gitignore`, `.env.example`, `compose.yaml`
- Create: `internal/config/config.go`, `internal/config/config_test.go`
- Create: `internal/model/model.go`
- Create: `internal/db/db.go`, `internal/db/migrate.go`, `internal/db/migrations/001_init.sql`, `internal/db/testutil.go`, `internal/db/migrate_test.go`

**Interfaces:**
- Consumes: Postgres 17 with `pgvector` extension (`compose.yaml` service `postgres` using `pgvector/pgvector:pg17`).
- Produces:
  - `config.Config` and `config.Load() (config.Config, error)` with fields: `DatabaseURL`, `Addr` (default `:8080`), `Password`, `PasswordHash`, `SessionSecret`, `LunaRouteBaseURL` (default `https://gw.lunaroute.com/v1`), `LunaRouteAPIKey`, `EmbedModel` (default `emb-qwen3`), `DeciderModel` (default `pplx-decider-v1.3`), `LLMModel` (default `deepseek-4.1-flash-background`), `AllowPrivateFeeds bool`, `PollerWorkers int` (default 8), `ClusterWindowDays int` (default 30), `StorySimThreshold float32` (default 0.72), `StoryDecideThreshold float64` (default 0.70), `TopicDecideThreshold float64` (default 0.65), `DimThreshold float64` (default -0.35).
  - `internal/model` canonical structs (`Category`, `Feed`, `Article`, `StoryCluster`, `Topic`, `Feedback`, `StreamItem`, `StreamQuery`, `StreamPage`, `SidebarData`, `SidebarTopic`, `SidebarFeed`, `DiscoveredFeed`, `HealthStatus`, `Job`) and cross-subsystem interfaces:
    - `Embedder`: `Embed(ctx context.Context, model string, texts []string) ([][]float32, error)`
    - `Decider`: `Decide(ctx context.Context, model string, state string, prompts map[string]string) (map[string]float64, error)`
    - `TextGenerator`: `GenerateJSON(ctx context.Context, model string, instructions string, input string, out any) error`
    - `JobEnqueuer`: `Enqueue(ctx context.Context, kind string, dedupeKey string, payload any) error`
    - `ScoreRecomputer`: `RecomputeRecent(ctx context.Context) error`
    - `FeedPollerTrigger`: `PollFeedNow(ctx context.Context, feedID int64) error`
    - `FeedDiscoverer`: `Discover(ctx context.Context, rawURL string) ([]model.DiscoveredFeed, error)`
    - `OPMLCodec`: `ImportOPML(ctx context.Context, r io.Reader) (int, error)` and `ExportOPML(ctx context.Context, w io.Writer) error`
  - `db.Open(ctx context.Context, dsn string) (*pgxpool.Pool, error)`, `db.Migrate(ctx context.Context, pool *pgxpool.Pool) error`, and `db.NewTestPool(t *testing.T) *pgxpool.Pool` (creates a unique per-test Postgres schema `test_<rand>` with `search_path=test_<rand>,public` so `pgvector` stays available in `public` while parallel subagents running `go test` across worktrees never collide; runs migrations; drops the schema on `t.Cleanup`).

- [ ] **Step 1: Initialize Go module and scaffold infra files**

Create `go.mod` (`module github.com/obra/edition`), `.gitignore` (ignoring `.env`, `edition`, `web/dist/`, `web/node_modules/`, `*.sqlite`, `*.db`, `.superpowers/`), `.env.example` (matching Section 10 of spec), and `compose.yaml` (`postgres` using `pgvector/pgvector:pg17` with `pg_isready` healthcheck and `edition` service mapping `0.0.0.0:${EDITION_PORT:-8080}:8080`). Install required Go modules via `go get`: `github.com/jackc/pgx/v5`, `github.com/pgvector/pgvector-go`, `github.com/mmcdole/gofeed`, `github.com/microcosm-cc/bluemonday`, `codeberg.org/readeck/go-readability/v2`, `github.com/yuin/goldmark`, `modernc.org/sqlite`, `golang.org/x/crypto`.

- [ ] **Step 2: Write failing config and migration tests**

In `internal/config/config_test.go`, write `TestLoadDefaultsAndOverrides` asserting default `Addr=":8080"`, `LunaRouteBaseURL="https://gw.lunaroute.com/v1"`, `EmbedModel="emb-qwen3"`, `DeciderModel="pplx-decider-v1.3"`, `LLMModel="deepseek-4.1-flash-background"`, `DimThreshold=-0.35`, and env overrides.
In `internal/db/migrate_test.go`, write `TestMigrateSchemaAndVariableDimVectors`:
- Calls `db.NewTestPool(t)` (verifying idempotent double-run of `db.Migrate`).
- Inserts an article + two rows into `article_embeddings` for the same article: one `emb-qwen3` (1024d) and one `emb-nomic-moe` (768d).
- Verifies cosine distance queries against `embedding::vector(1024)` and `embedding::vector(768)` both succeed, `articles.search_tsv` indexes `title`/`content_text`/`extracted_text`, and `feedback` enforces `value IN (-1, 1)`.

- [ ] **Step 3: Run tests to verify failure**

Run: `go test ./internal/config/... ./internal/db/...`
Expected: FAIL (packages/functions not yet implemented).

- [ ] **Step 4: Implement `internal/config/config.go`, `internal/model/model.go`, and `internal/db/` + `001_init.sql`**

Implement all tables and indexes from Section 7 of the spec in `internal/db/migrations/001_init.sql`, including `CREATE EXTENSION IF NOT EXISTS vector`, `feeds.kind`, `articles.canonical_url`, `articles.linked_urls`, `articles.extracted_html/extracted_text/extraction_status`, `articles.state_updated_at`, `articles.search_tsv`, `article_embeddings(article_id, model, dims, embedding vector)` with partial expression HNSW indexes for `dims IN (768, 1024, 3584)`, `story_clusters` with `overview_md`/`overview_html`/`distinct_feed_count`/`centroid`, `topics`, `article_topics`, `feedback`, `article_scores`, `jobs`, and `schema_migrations`.

- [ ] **Step 5: Run tests against real Postgres to verify pass and commit**

Start local `postgres` via `docker compose up -d postgres` (or test Postgres container), run `EDITION_TEST_DATABASE_URL=... go test -v ./internal/config/... ./internal/db/...`.
Expected: PASS with clean output.
Commit `feat: initialize Go module, domain contracts, and pgvector schema`.

---

### Task 0.2: Frontend Scaffold, Embedded Assets, and Multi-Stage Dockerfile

**Files:**
- Create: `web/package.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/index.html`, `web/src/main.tsx`, `web/src/App.tsx`, `web/src/styles.css`, `web/src/App.test.tsx`
- Create: `web/embed.go`
- Create: `Dockerfile`

**Interfaces:**
- Produces:
  - `web.DistFS() (fs.FS, error)` returning the embedded `web/dist` filesystem for `internal/api` to serve.
  - Working `npm --prefix web test` (Vitest + jsdom + `@testing-library/react`) and `npm --prefix web run build` producing `web/dist/index.html`.
  - Multi-stage `Dockerfile` (Node builds `web/dist`, Go compiles `CGO_ENABLED=0` static `edition` binary, alpine runtime image exposing `8080`).

- [ ] **Step 1: Write failing test in `web/src/App.test.tsx`**

Test that rendering `<App />` displays `"Edition"` heading without console errors.

- [ ] **Step 2: Create `web/` Vite + React 19 + TypeScript + Tailwind CSS + TanStack Query + Vitest config and install `node_modules`**

Run `npm --prefix web install` and run `npm --prefix web test -- --run` to verify the initial test fails before implementing `App.tsx`.

- [ ] **Step 3: Implement minimal `web/src/App.tsx`, `web/src/main.tsx`, `web/embed.go`, and `Dockerfile`**

Ensure `npm --prefix web run build` outputs `web/dist` and `go test ./web/...` compiles cleanly with `go:embed`.

- [ ] **Step 4: Run tests and commit**

Run: `npm --prefix web test -- --run && npm --prefix web run build && go test ./web/...`
Expected: PASS.
Commit `chore: scaffold React/Vite frontend, go:embed loader, and Dockerfile`.

---

## Wave 1: Parallel Subsystem Fan-Out (4 Subsystem Leads Concurrent)

> Each Subsystem Lead branches a worktree from the Phase 0 commit, spawns its 5 leaf subagents in parallel worktrees on `lunaroute/deepseek-4.1-flash`, merges their work into its subsystem branch, runs full subsystem tests + fresh reviewer check, and reports back.

### Subsystem A: Ingestion & FreshRSS Migration Lead
**Owned paths:** `internal/feeds/**`, `internal/importer/**`

#### Task A1: URL Canonicalization, Link Extraction, and SSRF-Safe HTTP Client

**Files:**
- Create: `internal/feeds/urlclean.go`, `internal/feeds/urlclean_test.go`
- Create: `internal/feeds/ssrf.go`, `internal/feeds/ssrf_test.go`

**Interfaces:**
- Consumes: `internal/config` (`AllowPrivateFeeds`).
- Produces:
  - `feeds.CanonicalizeURL(raw string) string`
  - `feeds.ExtractLinkedURLs(articleURL string, htmlBody string) []string`
  - `feeds.NewSafeHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client`

- [ ] **Step 1: Write failing tests**
  - `TestCanonicalizeURL`: strips `utm_*`, `fbclid`, `gclid`, `mc_cid`, `mc_eid`, `ref`, fragments, normalizes host casing and trailing slash, preserves meaningful query params (e.g. `?v=...`, `?p=123`).
  - `TestExtractLinkedURLs`: extracts external HTTP(S) anchor hrefs, resolves relative links, excludes same-host self-links, share buttons (`twitter.com/intent`, `facebook.com/sharer`), and image file extensions; deduplicates canonical URLs.
  - `TestSafeHTTPClientBlocksSSRFAndRedirects` *(Review Focus #1)*: starts a local `httptest.Server` on `127.0.0.1` and verifies `NewSafeHTTPClient(5*time.Second, false)` blocks direct requests to `127.0.0.1`, `[::1]`, and `169.254.169.254`, AND blocks a public-looking URL that HTTP 302 redirects to `127.0.0.1` (using a mock resolver/redirect test); verifies `allowPrivate=true` permits `127.0.0.1` for local tests.
- [ ] **Step 2: Run `go test ./internal/feeds/...` -> verify FAIL**
- [ ] **Step 3: Implement `urlclean.go` and `ssrf.go`**
  Use custom `net.Dialer.Control` / IP check (`ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()`) plus `CheckRedirect` re-validating every redirect hop. Strip tracking params following Miniflux Apache-2.0 conventions.
- [ ] **Step 4: Run `go test -v ./internal/feeds/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(feeds): add URL canonicalizer, link extractor, and SSRF-safe HTTP client`**

#### Task A2: HTML Sanitizer and Readability Hydrator

**Files:**
- Create: `internal/feeds/sanitize.go`, `internal/feeds/sanitize_test.go`
- Create: `internal/feeds/hydrate.go`, `internal/feeds/hydrate_test.go`

**Interfaces:**
- Consumes: `feeds.NewSafeHTTPClient`, `feeds.CanonicalizeURL`, `feeds.ExtractLinkedURLs`, `internal/db`, `internal/model`.
- Produces:
  - `feeds.SanitizeHTML(raw string) (cleanHTML string, plainText string)`
  - `feeds.Hydrator` struct with `NewHydrator(pool *pgxpool.Pool, httpClient *http.Client) *Hydrator`
  - `(*Hydrator).ShouldHydrate(contentText string) bool` (`len(strings.TrimSpace(contentText)) < 400`)
  - `(*Hydrator).TargetURL(articleURL string, linkedURLs []string) string` (picks primary external linked URL when `articleURL` is a linkblog/aggregator post whose text is short and `linkedURLs` has an external target; otherwise `articleURL`)
  - `(*Hydrator).HydrateArticle(ctx context.Context, articleID int64) error`

- [ ] **Step 1: Write failing tests**
  - `TestSanitizeHTMLStripsXSSAndPreservesReadingMarkup` *(Review Focus #1)*: asserts `<script>`, `<iframe src="evil">`, `onerror="..."`, `javascript:` links are stripped; paragraphs, headings, links (receiving `rel="noopener noreferrer"`), blockquotes, code blocks, and images survive; `plainText` collapses whitespace cleanly.
  - `TestHydrateArticleExtractsReadableContent`: uses local `httptest.Server` (`allowPrivate=true`) serving realistic HTML article with nav/ads + main prose; asserts `extracted_text`, sanitized `extracted_html`, and `extraction_status='ok'` are stored in Postgres.
  - `TestHydrateArticleLinkblogFollowsLinkedURL`: short Techmeme-style entry with `url="http://127.0.0.1/.../techmeme"` and `linked_urls=["http://127.0.0.1/.../story"]` hydrates the linked story URL.
  - `TestHydrateArticlePaywallOr403GracefulFallback` *(Review Focus #3)*: server returns HTTP 403 or non-HTML PDF; asserts `HydrateArticle` returns `nil`, marks `extraction_status='failed'`, and leaves original `content_text` untouched.
- [ ] **Step 2: Run `go test ./internal/feeds/...` -> verify FAIL**
- [ ] **Step 3: Implement `sanitize.go` and `hydrate.go`**
  Use `bluemonday.UGCPolicy()` with `AddTargetBlankToFullyQualifiedLinks(true)` and `codeberg.org/readeck/go-readability/v2` with a 5 MB response body `io.LimitReader` and 10s request timeout.
- [ ] **Step 4: Run `go test -v ./internal/feeds/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(feeds): add bluemonday HTML sanitizer and readability hydrator`**

#### Task A3: Web Feed Auto-Discovery and OPML 2.0 Import/Export

**Files:**
- Create: `internal/feeds/discover.go`, `internal/feeds/discover_test.go`
- Create: `internal/feeds/opml.go`, `internal/feeds/opml_test.go`

**Interfaces:**
- Consumes: `internal/model` (`DiscoveredFeed`), `internal/db`, `feeds.NewSafeHTTPClient`.
- Produces:
  - `feeds.Discoverer` implementing `model.FeedDiscoverer`: `NewDiscoverer(httpClient *http.Client) *Discoverer`, `Discover(ctx context.Context, rawURL string) ([]model.DiscoveredFeed, error)`.
  - `feeds.OPMLService` implementing `model.OPMLCodec`: `NewOPMLService(pool *pgxpool.Pool) *OPMLService`, `ImportOPML(ctx context.Context, r io.Reader) (int, error)`, `ExportOPML(ctx context.Context, w io.Writer) error`.

- [ ] **Step 1: Write failing tests**
  - `TestDiscoverDirectFeedAndHTMLAlternate`: tests (a) direct RSS/Atom URL returns 1 `DiscoveredFeed` with feed title, (b) HTML homepage with two `<link rel="alternate" type="application/rss+xml|application/atom+xml">` tags resolves relative hrefs and returns both candidates, (c) bare domain without scheme prepends `https://`.
  - `TestOPMLRoundTripWithCategories`: imports nested OPML 2.0 XML with categories and flat feeds into real test Postgres, asserts idempotent re-import creates 0 duplicates, then exports OPML and verifies all feeds and categories survive round-trip.
- [ ] **Step 2: Run `go test ./internal/feeds/...` -> verify FAIL**
- [ ] **Step 3: Implement `discover.go` and `opml.go`**
  Use `gofeed.NewParser()` for feed validation and `golang.org/x/net/html` for `<link rel="alternate">` discovery; standard `encoding/xml` for OPML 2.0.
- [ ] **Step 4: Run `go test -v ./internal/feeds/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(feeds): add web feed discovery and OPML import/export`**

#### Task A4: Concurrent RSS/Atom Feed Poller

**Files:**
- Create: `internal/feeds/poller.go`, `internal/feeds/poller_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`JobEnqueuer`), `feeds.SanitizeHTML`, `feeds.CanonicalizeURL`, `feeds.ExtractLinkedURLs`, `feeds.NewSafeHTTPClient`.
- Produces:
  - `feeds.Poller` implementing `model.FeedPollerTrigger`: `NewPoller(pool *pgxpool.Pool, httpClient *http.Client, enqueuer model.JobEnqueuer, workers int) *Poller`, `PollFeedNow(ctx context.Context, feedID int64) error`, `Run(ctx context.Context) error`.

- [ ] **Step 1: Write failing tests**
  - `TestPollerConditionalGETAndUpsert`: serves an Atom feed with `ETag` and `Last-Modified`; first `PollFeedNow` inserts articles, extracts `canonical_url` and `linked_urls`, sanitizes HTML, and enqueues `hydrate` (for short `< 400` char posts) or `embed` (for substantive posts); second `PollFeedNow` sends `If-None-Match` and receives `304 Not Modified` without inserting duplicates.
  - `TestPollerMalformedDatesAndBackoff` *(Review Focus #1)*: serves an RSS feed with missing `pubDate`, missing `guid` (falls back to `link` or hash), and XSS content -> inserts cleanly with `published_at` defaulting to `fetched_at` and clean HTML. Serves HTTP 500 -> increments `error_count`, records `last_error`, and increases `next_poll_at` with exponential backoff up to 24h.
- [ ] **Step 2: Run `go test ./internal/feeds/...` -> verify FAIL**
- [ ] **Step 3: Implement `poller.go`**
  Adaptive intervals: 15m default, up to 2h for quiet feeds, exponential backoff up to 24h on errors. Concurrent worker pool ticking every 30s for `next_poll_at <= now() AND NOT paused`.
- [ ] **Step 4: Run `go test -v ./internal/feeds/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(feeds): add concurrent conditional-GET feed poller`**

#### Task A5: FreshRSS SQLite Snapshot Importer

**Files:**
- Create: `internal/importer/freshrss.go`, `internal/importer/freshrss_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`JobEnqueuer`), `feeds.SanitizeHTML`, `feeds.CanonicalizeURL`, `feeds.ExtractLinkedURLs`.
- Produces:
  - `importer.FreshRSSOptions{DBPath string, ClusterDays int, BatchSize int}`
  - `importer.FreshRSSStats{Categories, Feeds, EntriesRead, EntriesInserted, JobsEnqueued int}`
  - `importer.ImportFreshRSS(ctx context.Context, pool *pgxpool.Pool, enqueuer model.JobEnqueuer, opts FreshRSSOptions) (FreshRSSStats, error)`

- [ ] **Step 1: Write failing tests**
  - `TestImportFreshRSSSchemaMappingAndIdempotency` *(Review Focus #2)*: creates a real temporary SQLite DB with the exact verified FreshRSS schema (`category`, `feed`, `entry` from Section 3 of spec) containing: normal read/unread/favorite entries, an entry with `NULL` author & content & `date = 0`, an entry with HTML entities in title (`Q&amp;A &amp; deals`), an old 2015 entry outside `--cluster-days 30`, and a recent entry inside `--cluster-days 30`. Asserts:
    - All categories, feeds, and entries import into real test Postgres; `is_favorite=1` becomes `is_saved=true`; HTML entities in titles decode cleanly (`Q&A & deals`); `date=0` falls back cleanly.
    - Only entries within `ClusterDays` enqueue `hydrate`/`embed` jobs.
    - Running `ImportFreshRSS` a second time inserts 0 duplicates and preserves existing state.
- [ ] **Step 2: Run `go test ./internal/importer/...` -> verify FAIL**
- [ ] **Step 3: Implement `internal/importer/freshrss.go`**
  Open SQLite read-only (`?mode=ro`) via `modernc.org/sqlite`, decode HTML entities in `entry.title` via `html.UnescapeString`, stream entries in batches of `BatchSize` (default 2,000) using chunked `INSERT ... ON CONFLICT (feed_id, guid) DO NOTHING` (or temp staging table + `pgx.CopyFrom` -> `INSERT ... ON CONFLICT DO NOTHING` for sub-minute 427k performance).
- [ ] **Step 4: Run `go test -v ./internal/importer/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(importer): add idempotent FreshRSS SQLite snapshot importer`**

---

### Subsystem B: LunaRoute AI, Clustering & Ranking Lead
**Owned paths:** `internal/lunaroute/**`, `internal/jobs/**`, `internal/clustering/**`, `internal/ranking/**`

#### Task B1: LunaRoute HTTP Client (`/v1/embeddings`, `/v1/systemone`, `/v1/responses`)

**Files:**
- Create: `internal/lunaroute/client.go`, `internal/lunaroute/embeddings.go`, `internal/lunaroute/systemone.go`, `internal/lunaroute/responses.go`, `internal/lunaroute/client_test.go`

**Interfaces:**
- Consumes: `internal/model` (`Embedder`, `Decider`, `TextGenerator`).
- Produces:
  - `lunaroute.NewClient(baseURL, apiKey string, httpClient *http.Client) *Client` implementing `model.Embedder`, `model.Decider`, and `model.TextGenerator`.
  - Model shape routing inside `Decide`: `clairic-flash` sends `POST /v1/systemone` with `fields` (`{"type":"boolean","description":...}`) and maps `{value:true, confidence:c} -> c`, `{value:false, confidence:c} -> 1-c`; `pplx-decider-v1.3` and `djev` send `POST /v1/systemone` with `questions` (`{"type":"noul","instructions":...}`) and return `answers.<k>.noul`.

- [ ] **Step 1: Write failing contract tests**
  - `TestEmbedBatchedAndDimensionValidation`: asserts exact `/v1/embeddings` request JSON and ordered vector extraction.
  - `TestSystemOneQuestionsAndFieldsAdapters`: tests exact verified live JSON fixtures from Section 3 of spec for `pplx-decider-v1.3` (`answers.<k>.noul`), `djev` (`answers.<k>.noul`), and `clairic-flash` (`answers.<k>.value` + `confidence`), confirming multiple candidate keys batch in one call.
  - `TestResponsesJSONParsingAndRateLimitRetry` *(Review Focus #3)*: tests `/v1/responses` parsing when output JSON is wrapped in ```` ```json ... ``` ```` code fences, AND tests HTTP 429 with `Retry-After` header triggering bounded retry and succeeding on attempt 2.
- [ ] **Step 2: Run `go test ./internal/lunaroute/...` -> verify FAIL**
- [ ] **Step 3: Implement `client.go`, `embeddings.go`, `systemone.go`, `responses.go`**
  Include bounded concurrency semaphore, `Retry-After` + jittered exponential backoff on HTTP 429/502/503/504, and fence-stripping JSON decoder for `/v1/responses`.
- [ ] **Step 4: Run `go test -v ./internal/lunaroute/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(lunaroute): add embeddings, systemone, and responses API client`**

#### Task B2: Durable Postgres `SKIP LOCKED` Job Queue

**Files:**
- Create: `internal/jobs/queue.go`, `internal/jobs/queue_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`Job`, `JobEnqueuer`).
- Produces:
  - Job kind constants: `KindHydrate`, `KindEmbed`, `KindStoryCluster`, `KindClusterOverview`, `KindTopicAssign`, `KindTopicDiscover`, `KindRankRefresh`.
  - `jobs.NewQueue(pool *pgxpool.Pool) *Queue` implementing `model.JobEnqueuer`.
  - `(*Queue).Register(kind string, fn func(ctx context.Context, payload []byte) error)`
  - `(*Queue).RunOnce(ctx context.Context) (processed bool, err error)` and `(*Queue).Run(ctx context.Context, workers int) error`
  - `(*Queue).PendingCount(ctx context.Context) (int64, error)`

- [ ] **Step 1: Write failing tests**
  - `TestQueueDedupeAndSkipLockedConcurrency`: enqueues duplicate `dedupe_key` twice (only 1 row created), launches 2 concurrent workers claiming distinct jobs via `FOR UPDATE SKIP LOCKED`, asserts both complete without double execution.
  - `TestQueueRetryBackoffAndDeadLetter`: failing handler increments `attempts`, schedules `run_after` in future, and marks `failed` after max attempts (5).
- [ ] **Step 2: Run `go test ./internal/jobs/...` -> verify FAIL**
- [ ] **Step 3: Implement `internal/jobs/queue.go`**
- [ ] **Step 4: Run `go test -v ./internal/jobs/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(jobs): add Postgres SKIP LOCKED background job queue`**

#### Task B3: Article Embedding Worker, Layer 1 Tight Story Clustering, and Neutral-POV Cluster Overview Writer

**Files:**
- Create: `internal/clustering/embed.go`, `internal/clustering/embed_test.go`
- Create: `internal/clustering/story.go`, `internal/clustering/story_test.go`
- Create: `internal/clustering/overview.go`, `internal/clustering/overview_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`Embedder`, `Decider`, `TextGenerator`, `JobEnqueuer`), `feeds.SanitizeHTML`.
- Produces:
  - `clustering.ArticleEmbedder`: `NewArticleEmbedder(pool *pgxpool.Pool, embedder model.Embedder, enqueuer model.JobEnqueuer, modelName string) *ArticleEmbedder`, `EmbedArticle(ctx context.Context, articleID int64) error`, `EmbedBatch(ctx context.Context, articleIDs []int64) error` (builds `title + "\n" + first 1500 chars` preferring `content_text` supplemented by `extracted_text`, writes `(article_id, model, dims, embedding)` into `article_embeddings`, and enqueues `KindStoryCluster` + `KindTopicAssign`).
  - `clustering.StoryClusterer`: `NewStoryClusterer(pool *pgxpool.Pool, decider model.Decider, enqueuer model.JobEnqueuer, cfg StoryConfig) *StoryClusterer`, `ClusterArticle(ctx context.Context, articleID int64) (clusterID int64, err error)`.
  - `clustering.OverviewGenerator`: `NewOverviewGenerator(pool *pgxpool.Pool, llm model.TextGenerator, modelName string) *OverviewGenerator`, `GenerateOverview(ctx context.Context, clusterID int64) error`, `ShouldRefreshOverview(articleCount, overviewArticleCount int) bool`.

- [ ] **Step 1: Write failing tests**
  - `TestArticleEmbedderCombinesExtractedTextAndEnqueuesDownstream`: seeds a short article with `extracted_text`, calls `EmbedArticle`, asserts `article_embeddings` stores `(article_id, model, dims, vector)` and enqueues both `story_cluster` and `topic_assign`.
  - `TestStoryClustererLinkOverlapAndVectorMatch`: inserts two articles from distinct feeds within 72h sharing a `linked_urls` URL and a third unrelated article; verifies URL overlap brings the pair into candidates even with moderate vector distance, `Decider` runs once with batched candidates, creates `story_clusters` with `article_count=2`, `distinct_feed_count=2`, normalized centroid, and enqueues `cluster_overview`; a 4th matching article attaches to the existing cluster and updates counts/centroid; an article > 72h away is excluded.
  - `TestOverviewGeneratorWritesNeutralSanitizedHTMLAndThrottles` *(Review Focus #3)*: verifies `ShouldRefreshOverview` triggers at sizes 2, 4, 7, 12 (not every single post); verifies `GenerateOverview` builds source-attributed prompt, converts returned `{headline, overview_md}` via `goldmark` + `bluemonday` into `overview_html`, updates `story_clusters`; verifies malformed JSON error leaves existing `headline`/`overview_html` intact and returns error for job retry.
- [ ] **Step 2: Run `go test ./internal/clustering/...` -> verify FAIL**
- [ ] **Step 3: Implement `embed.go`, `story.go`, and `overview.go`**
  Embedder text selection uses `title + "\n" + first 1500 chars of best available text` (combining `content_text` and `extracted_text` when `content_text` is short). Overview prompt instructs neutral journalistic POV, verified shared facts, explicit differences in coverage/angle/claims across sources, and inline Markdown citations linking to each source URL.
- [ ] **Step 4: Run `go test -v ./internal/clustering/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(clustering): add article embedder, Layer 1 story clustering, and neutral overview writer`**

#### Task B4: Layer 2 Auto-Discovered High-Level Topic Feeds

**Files:**
- Create: `internal/clustering/kmeans.go`, `internal/clustering/topics.go`, `internal/clustering/topics_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`Decider`, `TextGenerator`).
- Produces:
  - `clustering.SphericalKMeans(vectors [][]float32, k int, maxIter int, seed int64) (assignments []int, centroids [][]float32)`
  - `clustering.TopicManager`: `NewTopicManager(pool *pgxpool.Pool, decider model.Decider, llm model.TextGenerator, cfg TopicConfig) *TopicManager`
  - `(*TopicManager).DiscoverTopics(ctx context.Context, lookbackDays int) error`
  - `(*TopicManager).AssignArticleTopics(ctx context.Context, articleID int64) error`

- [ ] **Step 1: Write failing tests**
  - `TestSphericalKMeansSeparatesSyntheticClusters`: feeds 30 unit vectors around 3 orthogonal directions and asserts deterministic, pure separation.
  - `TestDiscoverTopicsPreservesExistingSlugsAndArchivesDead`: seeds 24 recent embedded articles + 1 existing active Topic (`ai-agents`), runs `DiscoverTopics` with a stub `TextGenerator` returning `{keep, create, archive}`, and verifies existing Topic ID/slug stays stable, new topics get centroids, and archived topics set `status='archived'`.
  - `TestAssignArticleTopicsMultiLabelCapAtThree`: seeds 6 active Topics, returns scores `[0.91, 0.82, 0.71, 0.68, 0.20, 0.10]` from one batched `Decider` call, and asserts top 3 passing `>= 0.65` are written to `article_topics`.
- [ ] **Step 2: Run `go test ./internal/clustering/...` -> verify FAIL**
- [ ] **Step 3: Implement `kmeans.go` and `topics.go`**
  Choose `k = clamp(n / 60, 8, 20)` for discovery (filtering raw clusters with `< 8` members) and pass top 10 representative titles per raw cluster + existing active Topics to `deepseek-4.1-flash-background`.
- [ ] **Step 4: Run `go test -v ./internal/clustering/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(clustering): add spherical k-means topic discovery and multi-label assignment`**

#### Task B5: Attention-Firewall Ranker and Offline `cluster-eval` Harness

**Files:**
- Create: `internal/ranking/ranker.go`, `internal/ranking/ranker_test.go`
- Create: `internal/clustering/eval.go`, `internal/clustering/eval_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`Embedder`, `Decider`, `TextGenerator`, `ScoreRecomputer`).
- Produces:
  - `ranking.Ranker` implementing `model.ScoreRecomputer`: `NewRanker(pool *pgxpool.Pool, embedModel string, dimThreshold float64) *Ranker`, `RecomputeRecent(ctx context.Context) error`, `ComputeRankScore(affinity float64, ageHours float64, distinctFeedCount int) float64`.
  - `clustering.EvalOptions{Days int, EmbedModels []string, DeciderModels []string, LLMModel string, OutDir string, MaxArticles int}`
  - `clustering.RunClusterEval(ctx context.Context, pool *pgxpool.Pool, embedder model.Embedder, decider model.Decider, llm model.TextGenerator, opts EvalOptions) (*EvalSummary, error)` (reads articles from Postgres without mutating `story_clusters` or `topics`, caches embeddings into `article_embeddings(article_id, model)`, writes `report.html` and `report.md` in `OutDir`).

- [ ] **Step 1: Write failing tests**
  - `TestRankerExplicitVoteTopicAndEmbeddingAffinityAndFutureDateClamp` *(Review Focus #1)*:
    - Verifies explicit `-1` on a cluster/article always produces `is_dimmed=true` without touching `is_read`.
    - Verifies negative topic vote + negative nearest-neighbor feedback embeddings (`>= 0.55` sim floor) auto-dim a similar unread Black Friday deal post (`affinity <= -0.35`), while an unrelated post stays undimmed.
    - Verifies `ComputeRankScore` lifts corroborated multi-feed stories (`0.35 * ln(max(distinctFeedCount, 1))`) and clamps future `published_at` (`ageHours < 0`) safely to `0`.
  - `TestRunClusterEvalWritesComparisonReportWithoutMutatingLiveTables`: seeds 12 test articles in Postgres, runs `RunClusterEval` comparing 2 mock deciders + 2 embedding models (`1024d` and `768d`), verifies `report.html` and `report.md` exist with cluster sizes, pairwise agreement %, and latency stats, and verifies `story_clusters` and `topics` tables remain completely untouched.
- [ ] **Step 2: Run `go test ./internal/ranking/... ./internal/clustering/...` -> verify FAIL**
- [ ] **Step 3: Implement `ranker.go` and `eval.go`**
  Exact formula from Section 8.4: `affinity = clamp(0.55*topic_score + 0.45*embed_score, -1, 1)` (overridden to `±1.0` on explicit article/cluster vote), `is_dimmed = explicit==-1 || affinity <= -0.35`, `rank_score = 2.0*affinity + 1.0*exp(-max(age_hours,0)/36.0) + 0.35*ln(max(distinct_feed_count,1))`.
- [ ] **Step 4: Run `go test -v ./internal/ranking/... ./internal/clustering/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(ranking): add interest ranker and offline cluster-eval benchmark harness`**

---

### Subsystem C: Domain Service & HTTP API Lead
**Owned paths:** `internal/service/**`, `internal/api/**`

#### Task C1: Stream and Sidebar Query Service

**Files:**
- Create: `internal/service/stream.go`, `internal/service/stream_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`StreamQuery`, `StreamPage`, `StreamItem`, `SidebarData`).
- Produces:
  - `service.StreamService`: `NewStreamService(pool *pgxpool.Pool) *StreamService`
  - `(*StreamService).GetSidebar(ctx context.Context) (*model.SidebarData, error)`
  - `(*StreamService).GetStream(ctx context.Context, q model.StreamQuery) (*model.StreamPage, error)`
  - `(*StreamService).GetArticle(ctx context.Context, id int64) (*model.Article, error)`

- [ ] **Step 1: Write failing tests**
  - `TestStreamRankedVsChronoAndDimmedOrdering`: seeds undimmed, boosted, and dimmed clusters/articles; asserts `sort="ranked"` orders non-dimmed items by rank score first and dimmed items at the bottom (all unread); asserts `sort="chrono"` returns strict `published_at DESC` with dimmed items remaining in-place carrying `is_dimmed=true`.
  - `TestStreamMultiTopicClusterAndSharedUnreadCounts` *(Review Focus #4)*: seeds a 3-article story cluster tagged in both Topic 1 and Topic 2 + 1 standalone article in Topic 1. Asserts:
    - `GetSidebar` reports `All Unread = 2`, `Topic 1 = 2`, `Topic 2 = 1`, while each raw Feed shows its own unread article count.
    - Marking 1 of the 3 cluster articles read leaves the cluster unread (count still 1 in both Topics); marking all 3 read drops both Topics and All Unread immediately.
  - `TestStreamFullTextSearchAndSavedScope`: verifies `q="nixie"` matches via `search_tsv` across both `content_text` and `extracted_text`, and `scope="saved"` returns saved articles ordered by `saved_at DESC`.
- [ ] **Step 2: Run `go test ./internal/service/...` -> verify FAIL**
- [ ] **Step 3: Implement `internal/service/stream.go`**
  Group clustered articles into a single `kind="cluster"` stream item (carrying `overview_html`, `headline`, all member articles ordered best-first, union of member topics, and cluster dim/rank score) in `all` and `topic` scopes; show flat articles in `feed` and `saved` scopes. Include cursor pagination.
- [ ] **Step 4: Run `go test -v ./internal/service/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(service): add stream, search, and sidebar triage-unit query service`**

#### Task C2: Read, Save, Mark-All-Read Undo, and Feedback Mutation Service

**Files:**
- Create: `internal/service/mutations.go`, `internal/service/mutations_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`ScoreRecomputer`).
- Produces:
  - `service.MutationService`: `NewMutationService(pool *pgxpool.Pool, ranker model.ScoreRecomputer) *MutationService`
  - `(*MutationService).SetArticleRead(ctx context.Context, articleID int64, isRead bool) error`
  - `(*MutationService).SetClusterRead(ctx context.Context, clusterID int64, isRead bool) ([]int64, error)`
  - `(*MutationService).MarkStreamRead(ctx context.Context, scope string, scopeID int64, before time.Time) ([]int64, error)`
  - `(*MutationService).SetArticlesReadBulk(ctx context.Context, articleIDs []int64, isRead bool) error` (powers Undo!)
  - `(*MutationService).SetArticleSaved(ctx context.Context, articleID int64, isSaved bool) error`
  - `(*MutationService).SetFeedback(ctx context.Context, targetType string, targetID int64, value int) (isDimmed bool, err error)`

- [ ] **Step 1: Write failing tests**
  - `TestClusterReadUpdatesAllMembersAndStateUpdatedAt` *(Review Focus #4)*: marks a 3-article cluster read, verifies all 3 `articles.is_read=true`, `read_at` and `state_updated_at` updated, and toggling back to unread restores all 3.
  - `TestMarkStreamReadReturnsOnlyNewlyReadIDsForUndo` *(Review Focus #4)*: seeds 2 already-read articles and 3 unread articles in a Topic; `MarkStreamRead` returns only the 3 newly marked IDs; calling `SetArticlesReadBulk(ids, false)` restores exactly those 3 while keeping the original 2 read.
  - `TestSetFeedbackUpsertClearAndSoftDim`: `value=-1` inserts feedback, invokes `ranker.RecomputeRecent`, returns `isDimmed=true`, and leaves `articles.is_read=false`; `value=0` deletes feedback row and clears dim.
- [ ] **Step 2: Run `go test ./internal/service/...` -> verify FAIL**
- [ ] **Step 3: Implement `internal/service/mutations.go`**
- [ ] **Step 4: Run `go test -v ./internal/service/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(service): add canonical read, save, undo, and feedback mutations`**

#### Task C3: Feed Management and Health Service

**Files:**
- Create: `internal/service/feeds.go`, `internal/service/feeds_test.go`

**Interfaces:**
- Consumes: `internal/db`, `internal/model` (`FeedDiscoverer`, `FeedPollerTrigger`, `OPMLCodec`, `Feed`, `HealthStatus`).
- Produces:
  - `service.FeedService`: `NewFeedService(pool *pgxpool.Pool, discoverer model.FeedDiscoverer, poller model.FeedPollerTrigger, opml model.OPMLCodec) *FeedService`
  - `ListFeeds`, `DiscoverFeeds`, `CreateFeed` (inserts + triggers async `PollFeedNow`), `UpdateFeed` (title/category/paused), `DeleteFeed`, `ImportOPML`, `ExportOPML`, `GetHealth(ctx context.Context) (*model.HealthStatus, error)`.

- [ ] **Step 1: Write failing tests**
  - `TestCreateUpdateDeleteFeedAndHealth`: creates a feed, asserts duplicate URL returns `ErrConflict`, verifies `PollFeedNow` hook is called, updates title/paused state, checks `GetHealth` returns DB ok + queue depth, deletes feed cleanly.
- [ ] **Step 2: Run `go test ./internal/service/...` -> verify FAIL**
- [ ] **Step 3: Implement `internal/service/feeds.go`**
- [ ] **Step 4: Run `go test -v ./internal/service/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(service): add feed management and health service`**

#### Task C4: Route-Scoped Optional Auth Middleware, Router, and Embedded SPA Host

**Files:**
- Create: `internal/api/auth.go`, `internal/api/auth_test.go`, `internal/api/router.go`

**Interfaces:**
- Consumes: `internal/config`, `internal/service`, `web.DistFS`.
- Produces:
  - `api.NewRouter(deps api.RouterDeps) http.Handler`
  - `api.AuthManager` handling optional `EDITION_PASSWORD` / `EDITION_PASSWORD_HASH`: HMAC-SHA256 signed `HttpOnly`, `SameSite=Lax` cookie, `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/status`.
  - Middleware strictly scoped to Edition's `/api/*` routes (leaving `/api/health`, `/api/auth/*`, and future `/api/greader.php/*` & `/api/fever.php` unencumbered by cookie auth). SPA fallback serves `index.html` for non-`/api/` paths.

- [ ] **Step 1: Write failing tests**
  - `TestAuthOptionalModeAllowsUnauthenticated`: when neither password nor hash is configured, `GET /api/auth/status` reports `{auth_enabled: false, authenticated: true}` and protected routes succeed.
  - `TestAuthPasswordModeEnforcesCookieAndBcrypt`: when `Password` or `PasswordHash` is set, unauthenticated `GET /api/sidebar` returns `401`, wrong password returns `401`, valid `POST /api/auth/login` sets `HttpOnly; SameSite=Lax` cookie, subsequent `GET /api/sidebar` returns `200`, `POST /api/auth/logout` clears cookie; `GET /api/health` stays `200`.
- [ ] **Step 2: Run `go test ./internal/api/...` -> verify FAIL**
- [ ] **Step 3: Implement `auth.go` and `router.go`**
  Use `net/http` Go 1.22+ method+path routing (`GET /api/stream`, `POST /api/clusters/{id}/read`, etc.) and `golang.org/x/crypto/bcrypt` + `crypto/subtle.ConstantTimeCompare`.
- [ ] **Step 4: Run `go test -v ./internal/api/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(api): add route-scoped optional auth middleware and router`**

#### Task C5: REST JSON Handlers and Full HTTP Integration Tests

**Files:**
- Create: `internal/api/handlers_stream.go`, `internal/api/handlers_mutations.go`, `internal/api/handlers_feeds.go`, `internal/api/handlers_test.go`

**Interfaces:**
- Consumes: `internal/service` (`StreamService`, `MutationService`, `FeedService`), `api.NewRouter`.
- Produces: Complete JSON HTTP API from Section 9.3:
  - `GET /api/sidebar`
  - `GET /api/stream`
  - `GET /api/articles/{id}`
  - `POST /api/articles/{id}/read`
  - `POST /api/clusters/{id}/read`
  - `POST /api/stream/mark-all-read`
  - `POST /api/articles/read-bulk` (for Undo)
  - `POST /api/articles/{id}/save`
  - `POST /api/feedback`
  - `GET /api/feeds`, `POST /api/feeds/discover`, `POST /api/feeds`, `PATCH /api/feeds/{id}`, `DELETE /api/feeds/{id}`, `POST /api/feeds/opml`, `GET /api/feeds/opml`
  - `GET /api/health`

- [ ] **Step 1: Write failing integration tests in `internal/api/handlers_test.go`**
  Run against real `httptest.Server` + `db.NewTestPool(t)` + real `ranking.Ranker` (or `service` with real DB):
  - `TestAPISharedReadStateAcrossTopicAndFeed` *(Review Focus #4)*: verifies `POST /api/clusters/{id}/read` clears unread count in both Topics, All Unread, and underlying Feeds via `GET /api/sidebar` and `GET /api/stream`.
  - `TestAPIFeedbackSoftDimsInRankedAndChrono`: posts `-1` feedback to `/api/feedback`, verifies item remains unread, moves to bottom in `sort=ranked` with `is_dimmed=true`, and stays in chronological position in `sort=chrono` with `is_dimmed=true`.
  - `TestAPIMarkAllReadAndUndoBulk` and `TestAPIFeedCRUDAndOPML`.
- [ ] **Step 2: Run `go test ./internal/api/...` -> verify FAIL**
- [ ] **Step 3: Implement `handlers_stream.go`, `handlers_mutations.go`, `handlers_feeds.go`**
- [ ] **Step 4: Run `go test -v ./internal/api/...` -> verify PASS**
- [ ] **Step 5: Commit `feat(api): add REST JSON handlers and Postgres integration tests`**

---

### Subsystem D: Frontend SPA Lead (Layout A Desktop & Mobile)
**Owned paths:** `web/src/**`, `web/public/**`

#### Task D1: Typed API Client, Optimistic Store, and Article Prefetcher

**Files:**
- Create: `web/src/api/types.ts`, `web/src/api/client.ts`, `web/src/state/readerStore.ts`, `web/src/state/readerStore.test.ts`

**Interfaces:**
- Consumes: HTTP JSON contract in Section 9.3 (`SidebarData`, `StreamPage`, `StreamItem`, `Article`, `Feedback`).
- Produces:
  - `apiClient` methods matching every endpoint in Task C5.
  - `useReaderStore` (React state/TanStack Query hooks) with optimistic `toggleRead`, `toggleClusterRead`, `toggleSave`, `setFeedback`, `markAllRead` (with undo snackbar payload), `undoMarkAllRead`, per-view `sort` (`ranked` | `chrono`) and `filter` (`unread` | `all`), and adjacent-item article body prefetching.

- [ ] **Step 1: Write failing tests in `web/src/state/readerStore.test.ts`**
  - `TestOptimisticReadAndRollbackOnFailure` *(Review Focus #5)*: simulates rapid mark-read + downvote, asserts immediate optimistic UI update to stream item and sidebar counts, and asserts clean rollback + error banner if `fetch` rejects.
- [ ] **Step 2: Run `npm --prefix web test -- --run` -> verify FAIL**
- [ ] **Step 3: Implement `types.ts`, `client.ts`, and `readerStore.ts`**
- [ ] **Step 4: Run `npm --prefix web test -- --run` -> verify PASS**
- [ ] **Step 5: Commit `feat(web): add typed API client and optimistic reader state store`**

#### Task D2: Sidebar, Mobile Topic Pills, and Feed Manager / OPML Modal

**Files:**
- Create: `web/src/components/Sidebar.tsx`, `web/src/components/TopicPills.tsx`, `web/src/components/FeedManagerModal.tsx`, `web/src/components/Sidebar.test.tsx`

**Interfaces:**
- Consumes: `SidebarData`, `apiClient` (`discoverFeeds`, `createFeed`, `updateFeed`, `deleteFeed`, `importOPML`, `exportOPML`).
- Produces:
  - `<Sidebar />`: desktop fixed 240px collapsible rail + mobile slide-over drawer showing `All Unread`, `Saved`, `Topics` (active ordered by score/unread, downvoted topics muted at bottom, hover/menu `+`/`-` feedback controls), collapsed searchable `Feeds` grouped by category with error indicator badges, and `+ Add Feed` button.
  - `<TopicPills />`: mobile horizontal scrollable pill bar (`All`, then active topics) for one-thumb switching.
  - `<FeedManagerModal />`: URL paste -> auto-discovery picker -> subscribe, OPML file upload & export link, feed rename/pause/unsubscribe.

- [ ] **Step 1: Write failing tests in `web/src/components/Sidebar.test.tsx`**
  - Renders `All Unread`, `Saved`, active and muted `Topics`, collapsed `Feeds` toggle, verifies clicking topic `+`/`-` fires feedback callback, and verifies Add Feed discovery picks a candidate feed and subscribes.
- [ ] **Step 2: Run `npm --prefix web test -- --run` -> verify FAIL**
- [ ] **Step 3: Implement `Sidebar.tsx`, `TopicPills.tsx`, and `FeedManagerModal.tsx`**
- [ ] **Step 4: Run `npm --prefix web test -- --run` -> verify PASS**
- [ ] **Step 5: Commit `feat(web): add sidebar, mobile topic pills, and feed manager modal`**

#### Task D3: Layout A Stream Rows, Inline Article Expand, and Cluster Overview Tabs

**Files:**
- Create: `web/src/components/StreamList.tsx`, `web/src/components/StreamRow.tsx`, `web/src/components/ExpandedArticle.tsx`, `web/src/components/ExpandedCluster.tsx`, `web/src/components/StreamList.test.tsx`

**Interfaces:**
- Consumes: `StreamItem`, `Article`, `ExpandedCluster` active tab index.
- Produces:
  - `<StreamList />` rendering dense ~12-16 rows/screen, subtle separator before dimmed items in `ranked` mode, and in-place muted styling (`opacity-50`) for dimmed items in `chrono` mode.
  - `<ExpandedArticle />` rendering sanitized `content_html` (with optional toggle to `extracted_html` when hydrated) at readable `68ch` measure, author/age metadata, link to original, and action bar (`Into`, `Not into`, `Save`, `Read`).
  - `<ExpandedCluster />` defaulting to the **`Overview`** tab when `overview_html` exists (showing neutral-POV briefing + inline citations) alongside clickable source tabs (`Techmeme / FT`, `Engadget`, ...), and falling back cleanly to the first source tab with a subtle `"Generating overview..."` note while overview generation is pending.

- [ ] **Step 1: Write failing tests in `web/src/components/StreamList.test.tsx`**
  - Verifies cluster expands to `Overview` tab by default when `overview_html` is present and switches cleanly to source tabs (`[`/`]` or click).
  - Verifies cluster without `overview_html` opens to first source tab with `"Generating overview..."` indicator.
  - Verifies dimmed items carry dimmed styling in both `ranked` and `chrono` views and remain unread.
- [ ] **Step 2: Run `npm --prefix web test -- --run` -> verify FAIL**
- [ ] **Step 3: Implement `StreamList.tsx`, `StreamRow.tsx`, `ExpandedArticle.tsx`, and `ExpandedCluster.tsx`**
- [ ] **Step 4: Run `npm --prefix web test -- --run` -> verify PASS**
- [ ] **Step 5: Commit `feat(web): add Layout A stream rows, inline expand, and cluster overview tabs`**

#### Task D4: Google Reader Keyboard Engine, Mobile Swipe Triage, and Quick Switcher

**Files:**
- Create: `web/src/hooks/useKeyboardNav.ts`, `web/src/hooks/useSwipeTriage.ts`, `web/src/components/ShortcutsModal.tsx`, `web/src/components/QuickSwitcher.tsx`, `web/src/hooks/useKeyboardNav.test.ts`

**Interfaces:**
- Consumes: Stream list state, selected index, expanded state, active cluster tab index, modal open flags.
- Produces:
  - `useKeyboardNav`: exact bindings from Section 5.3 (`j`/`k`, `n`/`p`, `o`/`Enter`, `[`/`]`, `m`, `s`, `+`/`=`, `-`, `v`, `r`, `Shift+A`, `g a`, `g s`, `g t`, `/`, `?`, `Esc`). Advances and auto-marks expanded cluster read on `j`/`k` (when auto-read-on-leave setting is enabled).
  - `useSwipeTriage`: touch gesture handler for mobile rows (swipe right >= 72px = mark read + undo snackbar, swipe left >= 72px = "Not into this" dim + undo snackbar, tap = inline expand).
  - `<ShortcutsModal />` and `<QuickSwitcher />` (`g t` fuzzy filter over Topics and Feeds).

- [ ] **Step 1: Write failing tests in `web/src/hooks/useKeyboardNav.test.ts`**
  - Verifies `j`/`k`/`n`/`p`/`o`/`m`/`s`/`+`/`-`/`r`/`[`/`]`/`g a`/`g s`/`g t`/`?`/`Esc` dispatch the exact callbacks.
  - `TestShortcutsIgnoredInsideInputs` *(Review Focus #5)*: focuses an `<input>` and `<textarea>`, dispatches `j`, `m`, `-`, `r`, and asserts zero shortcut callbacks fire.
- [ ] **Step 2: Run `npm --prefix web test -- --run` -> verify FAIL**
- [ ] **Step 3: Implement `useKeyboardNav.ts`, `useSwipeTriage.ts`, `ShortcutsModal.tsx`, and `QuickSwitcher.tsx`**
- [ ] **Step 4: Run `npm --prefix web test -- --run` -> verify PASS**
- [ ] **Step 5: Commit `feat(web): add Google Reader keyboard engine, mobile swipe triage, and modals`**

#### Task D5: Clean Light Editorial App Shell, Login Screen, PWA Manifest, and UI Suite

**Files:**
- Create: `web/src/components/LoginScreen.tsx`, `web/public/manifest.webmanifest`
- Modify: `web/src/App.tsx`, `web/src/styles.css`, `web/index.html`, `web/src/App.test.tsx`

**Interfaces:**
- Consumes: Tasks D1, D2, D3, D4.
- Produces: Complete responsive Edition SPA (clean, light, editorial aesthetic with crisp contrast, high legibility, mobile viewport meta + PWA manifest, top bar with `[Ranked | Chronological]`, `[Unread | All]`, `/` search, `Mark all read` with confirmation > 50 items and Undo toast, and optional single-field login screen when `auth_enabled && !authenticated`).

- [ ] **Step 1: Write failing integration tests in `web/src/App.test.tsx`**
  - Renders full `<App />` against mocked `fetch` responses for `/api/auth/status`, `/api/sidebar`, `/api/stream`: verifies stream loads in Ranked mode, pressing `r` switches to Chronological, pressing `j` then `o` expands a cluster to its `Overview` tab, pressing `]` switches to source tab, pressing `m` marks read and updates sidebar unread count, pressing `-` dims without marking read.
  - Verifies `<LoginScreen />` renders when `auth_enabled=true` and `authenticated=false`.
- [ ] **Step 2: Run `npm --prefix web test -- --run` -> verify FAIL**
- [ ] **Step 3: Implement `App.tsx`, `LoginScreen.tsx`, `styles.css`, `index.html`, and `manifest.webmanifest`**
- [ ] **Step 4: Run `npm --prefix web test -- --run && npm --prefix web run build` -> verify PASS**
- [ ] **Step 5: Commit `feat(web): assemble Edition Layout A app shell, login screen, and PWA manifest`**

---

## Wave 2: Integration, CLI Wiring, Milestone 1 Live Import & Eval, and E2E Verification

### Task E1: Unified `edition` Binary Wiring, Worker Pipeline, and End-to-End Verification

**Files:**
- Create: `internal/app/app.go`, `cmd/edition/main.go`, `cmd/edition/main_test.go`, `e2e/reader.spec.ts`, `Makefile`

**Interfaces:**
- Consumes: All four subsystems (`internal/feeds`, `internal/importer`, `internal/lunaroute`, `internal/jobs`, `internal/clustering`, `internal/ranking`, `internal/service`, `internal/api`, `web`).
- Produces:
  - Single CLI binary `edition` with subcommands:
    - `edition serve`: runs migrations, starts HTTP server on `EDITION_ADDR`, starts feed poller + job queue workers (wiring `hydrate -> embed -> story_cluster -> overview` + `topic_assign` + periodic `topic_discover` + `rank_refresh`), and handles graceful `SIGINT`/`SIGTERM`.
    - `edition import-freshrss --db <path> [--cluster-days 30]`
    - `edition cluster-eval --days 7 --embed emb-qwen3,emb-nomic-moe --deciders pplx-decider-v1.3,djev,clairic-flash --out <dir>`
    - `edition recluster [--days 30]`

- [ ] **Step 1: Write failing end-to-end backend + pipeline test in `cmd/edition/main_test.go`**
  Wires `app.New(...)` against real test Postgres + local fake HTTP RSS server + deterministic fake LunaRoute `httptest.Server`, runs full ingest -> hydrate -> embed -> story cluster -> neutral overview -> topic discover/assign -> rank -> HTTP `GET /api/stream` & `POST /api/feedback` & `POST /api/clusters/{id}/read`, asserting the entire loop end to end.
- [ ] **Step 2: Run `go test ./cmd/edition/...` -> verify FAIL**
- [ ] **Step 3: Implement `internal/app/app.go`, `cmd/edition/main.go`, and `Makefile`**
- [ ] **Step 4: Build SPA + Go binary, run full test suites, and run Playwright desktop + mobile E2E tests**
  - Run: `npm --prefix web test -- --run && npm --prefix web run build && go test ./...`
  - Run Playwright `e2e/reader.spec.ts` against a real running `edition serve` + real Postgres on desktop (`1280x800`) and mobile (`390x844`) viewports checking: add feed, keyboard `j`/`k`/`o`/`]`/`m`/`-`/`r`, cluster Overview tab, shared read state across topics, soft-dimming in Ranked and Chronological views, mobile topic pills and swipe gestures.
  - Verify `docker compose build` succeeds cleanly.
- [ ] **Step 5: Commit `feat: wire unified edition binary, background pipeline, and E2E tests`**

### Task E2: Live Milestone 1 (Jesse's FreshRSS Import, 7-Day `cluster-eval`, and Docker Compose Launch)

> **Early trigger:** The Orchestrator can kick off Steps 1 through 3 immediately once Subsystem Leads A and B report green, in parallel with any remaining frontend or E2E work, so Jesse sees real clustering results early.

**Files:**
- Local runtime artifacts only (`.env` gitignored; SQLite snapshot and eval report in `$EVENER_SCRATCH_DIR` or ignored output dir, never committed).

- [ ] **Step 1: Take a safe read-only SQLite backup of FreshRSS from `fsck.com`**
  Run `sqlite3 .backup` on `fsck.com` into `/tmp` and copy to `$EVENER_SCRATCH_DIR/freshrss-snapshot.sqlite` (never mutating the live FreshRSS container DB).
- [ ] **Step 2: Launch Postgres via `docker compose up -d postgres` and run `edition import-freshrss`**
  Import all 13 categories, 99 feeds, and 427,451 entries (preserving read & favorite state) with `--cluster-days 30`. Verify exact counts in Postgres match the source SQLite counts.
- [ ] **Step 3: Run `edition cluster-eval --days 7` against live LunaRoute**
  Use Jesse's LunaRoute API key via runtime env (`LUNAROUTE_API_KEY`, never written to git) to compare `pplx-decider-v1.3`, `djev`, and `clairic-flash` (plus `emb-qwen3` vs `emb-nomic-moe`) on the last 7 days (~970 real posts) and generate the side-by-side HTML/Markdown inspection report with real story clusters, sample neutral-POV overviews, and auto-discovered topics.
- [ ] **Step 4: Launch Edition via `docker compose up -d` on `magic-kingdom` (`0.0.0.0:8080`)**
  Verify `GET http://magic-kingdom:8080/api/health` returns `200`, inspect the live UI on desktop & mobile viewports, and share both the live Edition URL (`http://magic-kingdom:8080`) and the `cluster-eval` report URL with Jesse!
