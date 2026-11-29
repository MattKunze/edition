# Edition Front Page Briefings, Historical Previous Coverage, and Card UX Redesign

Date: 2026-11-29
Status: Draft pending review and approval

## 1. Intent and Why

Edition currently lands directly in an `All Unread` stream with a horizontal scrolling strip of topic pills on mobile and four unlabeled icon buttons (`+`, `-`, star, check) tucked in the top-right corner of every card. Real daily use on desktop and iPhone Duo exposed four UX gaps:

1. **The horizontal topic strip is awkward to scan and tap on mobile.** Topics are long names ("Photography Gear and Technique", "DIY Hardware and Retro...") that clip off-screen and give no preview of what is happening inside each topic until you tap through them one by one.
2. **There is no bird's-eye edition view.** Opening the reader drops you into individual items with no dated high-level synthesis of what matters across your feeds today, and no stored edition history to roll up into weekly or monthly digests later.
3. **Topic and feed streams hide already-read posts by default.** Opening a topic or feed filters to `unread` globally (with the `Unread | All` switch buried in the mobile search bar), making older read posts disappear instead of staying browsable in context.
4. **Card controls are opaque and marking read on mobile takes effort.** Bare `+`, `-`, star, and check icons at the top-right do not explain themselves, and after finishing a card on a phone your thumb is at the bottom of the card rather than back at the top-right corner.

At the same time, Edition holds 427,600+ imported FreshRSS articles back to 1996, while only ~2,089 recent posts currently have embeddings. Backfilling embeddings across the full archive unlocks clean vector-based **Previous coverage** on any story or article without maintaining a separate full-text keyword fallback.

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
- Make a **dated Front Page Edition** the home screen on mobile and desktop, removing the horizontal scrolling topic strip completely.
- Persist each periodic briefing as a first-class dated `edition` with immutable per-topic snapshots (`edition_topic_briefs`) designed to support future daily, weekly, and monthly roll-ups.
- Backfill `emb-qwen3` (1024-dim) embeddings newest-first across all 427k historical articles in the background without starving live feed polling or clustering.
- Add an expandable **Previous coverage** section on every story cluster and standalone article, powered by HNSW-indexed pgvector search across the embedded archive plus a fast System One decider filter, cached on demand.
- Show already-read posts (softly desaturated) by default inside Topic and Feed streams, with a visible one-tap `Unread only` filter toggle on mobile and desktop.
- Replace unlabeled top-right card icons with unmistakable labeled controls and a thumb-reachable bottom-of-card `Mark read` / `Read` action, while preserving swipe triage and all desktop keyboard shortcuts.

### Non-Goals
- Building weekly/monthly roll-up generation jobs or UI right now (this design builds the dated schema and storage model that roll-ups will consume).
- Adding push notifications or notification permissions (standing constraint: zero Notification/Push APIs).
- Changing existing RSS/Atom/OPML management, custom prompt topics, or the local-first Web Worker sync engine architecture (we extend `/api/sync` and IndexedDB cleanly to include the latest Edition).

### Anti-Goals
- Regenerating LLM briefings every time a single post is marked read (wasteful latency and churn).
- Letting historical embedding backfill saturate LunaRoute or delay live article hydration/clustering.
- Running unindexed sequential vector scans over 427k rows during interactive Previous Coverage expansion.
- Adding visual clutter or dense dashboard widgets that break Edition's calm archival typography (Newsreader + Inter, cool white/slate surfaces, cobalt accent).

## 3. Constraints

- **Offline-first PWA:** The latest dated Edition (top blurb + per-topic briefs) must sync via `GET /api/sync` into IndexedDB (`edition-offline-v2`) so the Front Page opens instantaneously offline. Previously expanded Previous Coverage results cache locally in IndexedDB as well.
- **iPhone Duo and Safari 27.1+:** Every new surface (Front Page, topic cards, card action footers, Previous Coverage accordion, mobile bottom tab bar) must follow `/home/jesse/.config/evener/skills/designing-for-iphone-duo-safari/` (all four physical safe-area insets, `100dvh`, `16px` touch inputs under `pointer: coarse`, zero horizontal overflow).
- **Zero Push/Notification APIs.**
- **Real Postgres tests:** Backend Go integration tests run against real Postgres 17 + pgvector with no SQL mocks.

## 4. Approaches Considered

1. **Selected: Periodic dated Editions + on-demand cached Previous Coverage + newest-first full embedding backfill.**
   - A periodic background job generates a dated Edition every 6 hours (when new articles exist) and on manual refresh, persisting `editions` and `edition_topic_briefs`.
   - Expanding Previous Coverage on a story or article queries the HNSW-indexed `article_embeddings` table on demand, filters candidates with the System One decider, and caches results in Postgres and IndexedDB.
   - A low-priority newest-first background backfill embeds all 427k historical articles into `article_embeddings` (~4.5 to 5.5 GB total including the HNSW index on a volume with 574 GB free), giving uniform semantic recall across the entire archive with no TSV special-casing.
   - **Why chosen:** Keeps LLM costs bounded to periodic editions plus stories you actually expand, renders the Front Page instantly offline, stores clean dated artifacts for future roll-ups, and gives ~10 ms HNSW archive lookup once backfilled.
2. **Pre-compute Previous Coverage for every cluster in the background:** Gives instant offline expansion on brand-new stories, at the cost of running archive searches and decider calls for every cluster you never expand. Rejected as unnecessary background AI churn.
3. **Hybrid TSV + partial embeddings without archive backfill:** Avoids embedding old posts, at the cost of entity-extraction prompts and brittle keyword matching differences between recent and older posts. Rejected because backfilling embeddings keeps retrieval uniform and simpler.

## 5. Detailed Design

### 5.1 Database Schema (`internal/db/migrations/003_editions_and_coverage.sql`)

```sql
CREATE TABLE editions (
    id BIGSERIAL PRIMARY KEY,
    cadence TEXT NOT NULL DEFAULT 'edition'
        CONSTRAINT editions_cadence_check CHECK (cadence IN ('edition', 'daily', 'weekly', 'monthly')),
    title TEXT NOT NULL,
    period_start TIMESTAMPTZ NOT NULL,
    period_end TIMESTAMPTZ NOT NULL,
    summary_md TEXT NOT NULL,
    summary_html TEXT NOT NULL,
    source_article_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_editions_cadence_period ON editions (cadence, period_end DESC, id DESC);

CREATE TABLE edition_topic_briefs (
    id BIGSERIAL PRIMARY KEY,
    edition_id BIGINT NOT NULL REFERENCES editions(id) ON DELETE CASCADE,
    topic_id BIGINT REFERENCES topics(id) ON DELETE SET NULL,
    topic_name TEXT NOT NULL,
    topic_slug TEXT NOT NULL,
    topic_source TEXT NOT NULL DEFAULT 'auto',
    sort_order INT NOT NULL DEFAULT 0,
    summary_md TEXT NOT NULL,
    summary_html TEXT NOT NULL,
    cited_article_ids BIGINT[] NOT NULL DEFAULT '{}',
    story_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_edition_topic_briefs_edition ON edition_topic_briefs (edition_id, sort_order, id);

CREATE TABLE previous_coverage_cache (
    target_type TEXT NOT NULL
        CONSTRAINT previous_coverage_target_check CHECK (target_type IN ('cluster', 'article')),
    target_id BIGINT NOT NULL,
    embedding_model TEXT NOT NULL,
    items_json JSONB NOT NULL,
    generated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (target_type, target_id)
);
```

Design notes:
- `editions.cadence` reserves `'daily'`, `'weekly'`, and `'monthly'` so future roll-up jobs write into the same table and reuse the same reader UI.
- `edition_topic_briefs.topic_id` uses `ON DELETE SET NULL` while snapshotting `topic_name`, `topic_slug`, and `topic_source`, so historical dated editions remain intact for roll-ups even if a topic is later archived, renamed, or deleted.

### 5.2 Dated Edition Generator & Scheduler (`internal/clustering/edition.go`, `internal/service/editions.go`)

- **Trigger cadence:**
  - Startup check in `App.RunServer` (when `aiReady`): if no `'edition'` row exists yet and at least 1 active topic + recent articles exist, enqueue `KindEditionGenerate`.
  - Periodic ticker every **6 hours**: checks whether new articles arrived since the latest edition's `period_end`; if so, enqueues `KindEditionGenerate` (deduped by 6-hour window bucket).
  - Manual refresh via `POST /api/editions/refresh` (protected by `RequireAuth`, deduped if an `edition_generate` job is already pending or running; returns `202 Accepted` with `{ status: "queued" | "already_running" }`, or `503` when AI is disabled).
- **Window and content selection:**
  - Edition window: `period_end = now()`, `period_start = latestEdition.PeriodEnd` clamped to `[now - 48h, now - 6h]` (for the first edition, `now - 48h`).
  - For each active, non-dimmed topic (ordered by sidebar rank, custom topics included):
    - Load top ranked story clusters + unclustered articles tagged with that topic in the window (up to 12 items; if a topic has 0 items in the primary window, widen to 7 days and mark it as quieter rather than inventing news; skip topics with 0 stories in 7 days).
    - Pass headlines, feed names, published times, URLs, and short excerpts to `LLMModel` (`deepseek-4.1-flash-background`) with instructions to write 1 to 2 concise journalistic Markdown paragraphs summarizing what is interesting, relevant, or unusual inside that topic, citing sources inline as `[Source Name](https://...)` and returning `summary_md` and `cited_article_ids`.
    - **Citation validation (builder call):** Strictly filter LLM-returned `cited_article_ids` against the exact article IDs passed into that topic's prompt (dropping any hallucinated IDs) and sanitize rendered Markdown with `bluemonday` before persisting the immutable brief.
  - After topic briefs complete (bounded parallel workers, e.g. 4):
    - Pass all topic briefs into one synthesis call producing the top-level **Front Page Blurb** (2 to 4 crisp sentences highlighting the biggest developments and cross-cutting themes across the feeds).
  - **Edition timestamp & title formatting (builder call):** Persist canonical UTC `period_start` and `period_end` in Postgres (plus a UTC server title, or `EDITION_TIMEZONE` if configured). The frontend formats the human-readable masthead label (e.g., `Sunday, Nov 29 · Morning Edition`, `Afternoon Edition`, `Evening Edition`) in the browser's local timezone from `period_end` so the edition date stays accurate when traveling.
  - Commit `editions` + `edition_topic_briefs` atomically in one transaction.
- **API, refresh completion, and offline sync (builder call):**
  - `GET /api/editions` — lists the 30 most recent dated edition headers (`id`, `cadence`, `title`, `period_start`, `period_end`, `source_article_count`, `created_at`).
  - `GET /api/editions/latest` — always returns HTTP `200 OK` with a uniform envelope `{ edition: Edition | null, generating: boolean, ai_enabled: boolean }`, with `topic_briefs` enriched with live `unread_count` and `is_dimmed` from active topics.
  - `GET /api/editions/{id}` — returns a specific historical dated Edition with its topic briefs.
  - `POST /api/editions/refresh` — queues a fresh dated Edition (`202 Accepted` `{ status: "queued" | "already_running" }`, or `503` when AI is disabled).
  - **Completion polling:** When `generating === true` (on boot or right after clicking `Refresh`), the Front Page polls `GET /api/editions/latest` every 4 seconds until `edition.id` advances or `generating` flips to `false`, then triggers a background sync so IndexedDB persists it immediately.
  - **Offline sync payload:** `model.SyncSnapshot` (`GET /api/sync`) includes `LatestEdition *model.Edition` on full sync and on delta sync only when `latest_edition.created_at >= effectiveSince`, keeping unchanged 5-minute deltas small (~5 KB) while guaranteeing the Front Page renders instantaneously offline.
  - **When AI is permanently disabled (`ai_enabled: false`, no edition):** Front Page remains functional rather than showing an eternal spinner: it skips the AI blurb banner and renders the clean vertical topic directory (topic cards with descriptions and live unread counts) plus one-tap jump to `All Unread`.

### 5.3 Newest-First Historical Embedding Backfill (`internal/clustering/embed.go`, `internal/app/app.go`, `cmd/edition`)

- Add `EmbedArchiveBatch(ctx context.Context, batchSize int) (int, error)` on `ArticleEmbedder`:
  - Queries up to `batchSize` (default `64`) articles missing an `article_embeddings` row for `e.modelName`, ordered `published_at DESC, id DESC`.
  - Formats inputs via the existing `formatEmbeddingInput` helper (zero duplicated text logic), calls `e.embedder.Embed` in one batched request, and inserts all vectors in a single transaction.
  - Does **not** enqueue `story_cluster` or `topic_assign` jobs for historical archive rows.
- **Background runner in `App.RunServer` (when `aiReady`):**
  - Runs in a dedicated low-priority goroutine when `EDITION_EMBED_BACKFILL` is enabled (default `true`; set `EDITION_EMBED_BACKFILL=false` to pause/disable at any time). Backfills all historical articles newest-first (~427k posts = ~6.7k batches of 64, ~4.5 to 5.5 GB total with HNSW index).
  - Before each batch, checks if the live `jobs` table has pending/running jobs; if live work is active, sleeps briefly (e.g. 5s) so live polling, clustering, and previews always take priority.
  - Sleeps a short throttle interval (e.g. 500ms) between batches and uses exponential backoff (up to 5m) on transient LunaRoute errors, exiting cleanly on `ctx.Done()`.
- **CLI subcommand:** `edition embed-backfill [--batch-size 64] [--limit N]` for manual/foreground runs and progress inspection.
- **Health observability:** Add `embedded_article_count` to `GET /api/health` (`model.HealthStatus`) so backfill progress against `article_count` is directly observable.

### 5.4 Expandable Previous Coverage (`internal/service/coverage.go`, `internal/api/handlers_coverage.go`)

- **Endpoints (under `RequireAuth`, `Cache-Control: no-store`):**
  - `GET /api/clusters/{id}/previous-coverage`
  - `GET /api/articles/{id}/previous-coverage`
  - Optional `?refresh=1` bypasses the 24-hour `previous_coverage_cache` row.
- **Retrieval pipeline (pure HNSW pgvector, zero TSV special-casing):**
  1. Check `previous_coverage_cache` for `(target_type, target_id)` matching current `embedding_model` and `generated_at >= now() - 24h`. Return immediately on hit.
  2. Obtain the target vector and reference timestamp (`refTime`):
     - For a **cluster**: use `story_clusters.centroid` only when `story_clusters.embedding_model == cfg.EmbedModel`; otherwise compute the normalized mean of its member `article_embeddings` for `cfg.EmbedModel` (returning empty results cleanly if no member has an embedding for the current model yet); `refTime = first_published_at`; exclude all member `article_id`s of this cluster.
     - For an **article**: load its `article_embeddings` row for `embedding_model` (if missing and AI is configured, embed it on the fly and store it); `refTime = published_at`; exclude its own `article_id` and any same-cluster siblings.
  3. Query `article_embeddings` for the **top 40** nearest neighbors using the **exact partial HNSW index expression** for the vector's dimension:
     - `dims == 1024`: `WHERE e.model = $1 AND e.dims = 1024 ... ORDER BY (e.embedding::vector(1024)) <=> $2::vector(1024)`
     - `dims == 768`: `WHERE e.model = $1 AND e.dims = 768 ... ORDER BY (e.embedding::vector(768)) <=> $2::vector(768)`
     - `dims == 3584`: `WHERE e.model = $1 AND e.dims = 3584 ... ORDER BY (e.embedding::halfvec(3584)) <=> $2::halfvec(3584)`
     - Restrict to strictly earlier coverage: `a.published_at < refTime - interval '24 hours'` (excluding the current news burst) and cosine similarity `>= 0.50` (floor configurable).
  4. Collapse vector candidates that belong to the same historical `story_cluster` into one representative entry (using the cluster's headline, overview snippet, source count, and earliest/latest date) so a single past news cycle does not take 5 duplicate slots. Keep up to 20 distinct prior items.
  5. Run the System One decider (`DeciderModel`, parallel workers, 30s deadline) on those top 20 candidates with a focused question: *"Does this earlier article provide relevant background or previous coverage about the same company, product, person, or ongoing issue as the current story?"* Keep passing items (`score >= 0.65`), ordered by `published_at DESC` (chronological backstory timeline) or confidence tie-break, capped to 8 items.
  6. Persist into `previous_coverage_cache` and return:
     ```json
     {
       "items": [
         {
           "kind": "cluster" | "article",
           "id": 1234,
           "article_id": 5678,
           "headline": "...",
           "feed_title": "The Verge",
           "source_count": 3,
           "url": "https://...",
           "snippet": "...",
           "published_at": "2026-09-12T14:00:00Z",
           "is_read": true,
           "confidence": 0.88
         }
       ],
       "cached": false,
       "embedded_coverage_pct": 100
     }
     ```
  - Including `embedded_coverage_pct` lets the UI calmly note while backfill is still running (e.g., `"Archive index 34% complete"`) without needing a special-case TSV code path.

### 5.5 Frontend UX Redesign (Front Page, Read History in Streams, Clear Actions & Mobile Mark-as-Read)

#### A. Remove the horizontal topic strip; Front Page becomes Home
- Delete `TopicPills` from `App.tsx` and retire the horizontal scrolling topic bar.
- Introduce `scope: 'frontpage'` as the default landing view on desktop, iPad, and mobile.
- **Front Page layout (`web/src/components/FrontPage.tsx`):**
  - Clean masthead header with the dated edition title (e.g. `Sunday, Nov 29 · Morning Edition`), timestamp (`Updated 18m ago`), compact past-edition selector (when multiple dated editions exist), and quiet `Refresh` button.
  - **Top-level Edition Blurb:** Archival editorial card (`Newsreader` lead / calm `Inter` prose, hairline bottom border) giving the high-level briefing across all feeds.
  - **Vertical Topic Briefing List:** One clean vertical card per active topic (custom topics badged subtly with a cobalt dot):
    - Header row: Topic name (`Newsreader` 20px), live unread count pill (`14 unread` or `Caught up`), and a clear chevron / `Open →` affordance.
    - Body: The well-sourced editorial overview with inline clickable source links (`target="_blank" rel="noopener noreferrer"`).
    - Footer row: `Open topic` button (navigates straight into that topic's stream) plus subtle `Mark topic read` (when unread > 0) and `Tune` (boost/mute topic).
    - Dimmed/muted topics sit collapsed at the bottom under a quiet `Muted topics (N)` toggle.
  - Offline/empty states: renders instantaneously from IndexedDB `latest_edition`; if no edition has been generated yet (first boot), shows a clean `"Building your first Edition..."` card with an immediate button to jump straight into `All Unread` or topics.

#### B. Navigation across Desktop, iPad, and Mobile / iPhone Duo
- **Sidebar (Desktop & iPad `md:` + Mobile Library drawer):**
  - Primary scopes at top: **Front Page** (new home), **All Unread** (count), **Saved** (count).
  - Topics list and collapsible Feeds list underneath as today.
- **Mobile Bottom Tab Bar (`MobileTabBar.tsx`, 4 clean tabs):**
  - `Edition` (Front Page home), `Unread` (All Unread stream with unread indicator dot), `Saved`, `Library` (opens Sidebar drawer with all Topics, Feeds, Manage feeds/topics, and offline sync status).
  - Place a crisp `Search` icon button in the mobile top header bar so Search remains one tap away from any stream without losing a dedicated `Edition` vs `Unread` bottom tab.
  - When inside a Topic or Feed stream on mobile, show a crisp `← Edition` back button in the mobile header next to the topic/feed name so returning to the Front Page takes one tap.

#### C. Older Read Posts Visible in Topic and Feed Streams
- Change default `filter` per scope in `readerStore.ts`:
  - `scope === 'all'` (`All Unread`): defaults to `'unread'`.
  - `scope === 'topic'` and `scope === 'feed'`: default to `'all'` so older already-read posts always appear in chronological or ranked context (softly desaturated via existing `[data-read='true']` styling so unread items stand out visually).
  - Switching scopes resets to that scope's sensible default, while manual toggles (`All` / `Unread only`) take effect immediately in the active view.
- Surface a visible, compact `All | Unread` filter toggle directly in the stream header on mobile (`< 640px` too, not hidden inside Search!) for Topic and Feed streams.

#### D. Best-of-Breed Card Action Bar, Clear Icons, and Obvious Mobile Mark-as-Read
- **Clean up the card header:** Remove the four bare `+`, `-`, star, check icons from the top-right metadata line of `StoryCard.tsx`. Keep the top metadata line calm and scannable: unread dot, source/cluster label, age, and topic badge.
- **Add a clear, labeled Card Action Footer** at the bottom of every `StoryCard` (after the summary/overview and sources list, right where your thumb finishes reading on mobile):
  - **Primary left action (`Mark read` / `Read`):** High-clarity pill button (`min-h-[38px]` on touch) with a checkmark icon and explicit text label:
    - Unread state: `Mark read` (tapping marks the story or whole cluster read, softly desaturates the card, updates sidebar/Front Page counts immediately, and flips the pill to `Read`).
    - Read state: `Read` (muted cobalt-tinted check, tapping marks unread again).
  - **Save action (`Save` / `Saved`):** Bookmark icon + explicit label (for standalone articles; inside clusters, each sub-article row keeps its clear `Save` / `Saved` button).
  - **Previous coverage toggle (`Previous coverage`):** History/clock icon + explicit label + chevron. Tapping expands an inline **Previous coverage** drawer right inside the card showing loading state, dated prior coverage items with feed name, relative date (e.g. `3mo ago` or `Oct 2025`), clickable headline, brief snippet, and an inline read-status dot.
  - **Clear relevance tuning (`More` / `Less` or `Tune` menu):**
    - On `sm:` and desktop (`>= 640px`): clean subtle thumbs-up `More` and thumbs-down `Less` labeled buttons (clearer icons than `+` and `-`, with explicit labels!).
    - On compact phones (`< 640px`): a clean `More` / `Less` pair or compact `Tune` button opening a 2-item inline strip (`More like this` / `Less like this`) so the action footer never crowds or wraps awkwardly on a `382px` iPhone Duo outer screen!
- Keep right/left swipe triage (`Mark read` / `Less like this`) active with undo toast as an accelerator, alongside the visible footer button so mobile mark-as-read is immediately obvious even to a first-time user.
- Preserve every desktop keyboard shortcut (`j`, `k`, `n`, `p`, `m`, `s`, `+`, `-`, `o`, `v`, `r`, `g a`, `g s`, plus add `g h` for Front Page Home!).

## 6. Left to the Builder

- Exact wording of the LLM prompts in `internal/clustering/edition.go` and `internal/service/coverage.go` (following `storyOverviewInstructions` voice: neutral, direct, inline Markdown links, zero filler, zero emdashes).
- Exact visual spacing, hairline borders, and subtle color tokens within Edition's existing archival palette (`--color-canvas`, `--color-surface`, `--color-cobalt`, `--color-amber-save`).
- Exact backfill throttle timings and retry backoff parameters.
- Offline IndexedDB storage key layout for `latest_edition` and cached `previous_coverage` records inside `edition-offline-v2`.
