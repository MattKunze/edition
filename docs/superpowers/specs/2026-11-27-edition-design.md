# Edition Design Document

**Project:** Edition (`github.com/obra/edition`)
**Date:** 2026-11-27
**Status:** Draft (pending review and approval)

## 1. Intent and Why

Jesse currently reads 99 RSS and Atom feeds in FreshRSS on `fsck.com`. Those feeds produce roughly 140 posts per day (~970 in the last 7 days, ~4,454 in the last 30 days), and the archive holds 427,451 entries with 11,681 unread. Because top subscriptions heavily overlap (The Verge, Engadget, Techmeme, Lifehacker, Hackaday, Fstoppers, DPReview, Daring Fireball, Simon Willison), the same news event or recurring noise (such as 16 Black Friday deal posts across 4 feeds in one afternoon) floods the stream. FreshRSS does not cluster, so reading feels overwhelming.

Edition is a single-user, modern, open-source web feed reader and attention firewall designed to recapture the speed, lightness, and keyboard ergonomics of Google Reader while cutting daily volume down to a calm, scannable stream. It collapses duplicate coverage into story clusters, writes high-quality neutral-POV overview articles highlighting how sources differ (an automated Techmeme), organizes unread items into auto-discovered high-level topic feeds, and learns personal reading taste via lightweight feedback.

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
- **Clean, light, fast reading experience:** Instant keyboard triage on desktop and effortless thumb/swipe triage on mobile web.
- **Two-layer automatic clustering:**
  1. **Tight story clusters with neutral overview articles:** Collapse overlapping posts about the same specific news event or release into one expandable row whose default view is a neutral-POV synthesis highlighting differences in coverage, angle, and claims across sources, with clickable source tabs underneath.
  2. **Auto-discovered high-level topic feeds:** Surface ongoing themes in the sidebar as virtual feeds alongside raw subscriptions and Saved items. Multi-label membership: reading or marking a post or cluster read in any view marks it read everywhere.
- **Attention firewall and interest ranking:** Bubble up important stories corroborated across distinct sources while applying per-post, per-cluster, and per-topic "into this" / "not into this" signals. Ranked by default, with a chronological view on every stream.
- **Soft demote (never silent hiding):** Downvoting dims and sinks items without auto-marking them read; dimmed items remain visible (dimmed) in chronological views.
- **Readability hydration for short and link-only posts:** Fetch readable article text for short/excerpt-only posts and linkblogs (such as Techmeme and Daring Fireball) so embeddings and cluster overviews have real source material, laying the exact ingestion foundation needed for future social media and WhatsApp link feeds.
- **Web feed management and full FreshRSS migration:** Add feeds directly from the web (plus OPML import/export) and back-import Jesse's entire FreshRSS SQLite history (feeds, categories, 427k articles, read and favorite state), using real FreshRSS data to run clustering model experiments.
- **Simple self-hosting and future extensibility:** Runs in Docker Compose on Jesse's Linux host (`magic-kingdom`, accessible over Tailscale), packages cleanly under `obra/edition`, and keeps schema and service boundaries ready for future social/WhatsApp ingestion and Google Reader / Fever protocol adapters.

### Non-Goals (Deferred from v1)
- **Sharing / publishing / public feeds:** Explicitly deferred ("let's do sharing later").
- **Multi-user tenancy:** Single-user by design.
- **Native mobile apps:** Mobile web (responsive + installable PWA) only.
- **Third-party reader sync APIs (Google Reader / Fever server):** Deferred past v1, with lightweight schema and service-layer guardrails built in now (Section 9.4).
- **Social media and WhatsApp connectors:** Deferred past v1, with source-kind and linked-URL hooks built in now so adding link-drop connectors later does not require schema rework.
- **Full-archive historical scraping:** Readability fetching runs on recent/newly ingested short posts (not retroactively scraping 427k historical URLs from 1996-2026).

### Anti-Goals (Failure Modes to Avoid)
- **Laggy navigation:** Waiting on network round-trips for `j`/`k`, inline expand, or mark-read breaks the Google Reader feel.
- **Silent disappearance:** Auto-hiding or auto-marking downvoted posts read destroys trust in unread state.
- **Heavy "AI dashboard" clutter:** The UI should feel like an airy, crisp editorial reader, with AI clustering and ranking working quietly underneath.
- **Blurry clustering:** Merging loosely related posts into messy mega-clusters or exploding the sidebar into dozens of unstable topics makes overwhelm worse.
- **Guessing model quality in the dark:** Committing to one decision model and similarity threshold without running a comparison on real FreshRSS data.

## 3. Constraints and Verified Environment Facts

### Deployment Environment
- Runs in Docker Compose on `magic-kingdom` (Linux, Docker 29.9.1, Docker Compose v5.6.0).
- Must bind all interfaces (`0.0.0.0`) because Jesse accesses the machine remotely over Tailscale (`magic-kingdom`).
- Open source under `github.com/obra/edition`: zero hardcoded personal hostnames, secrets, or user-specific paths in code or committed config.

### FreshRSS Source Data (Verified on `fsck.com`)
- Container `freshrss` (`freshrss/freshrss:edge`), SQLite database at `/var/lib/docker/volumes/freshrss-data/_data/users/jesse/db.sqlite` (1.6 GB).
- Counts as of 2026-11-27: 13 categories, 99 feeds, 427,451 entries (1996-09-01 to 2026-11-27), 11,681 unread, 28 favorites, 0 tags.
- Verified SQLite tables to import:
  - `category(id, name, ...)`
  - `feed(id, url, category, name, website, description, lastUpdate, error, ttl, ...)`
  - `entry(id, guid, title, author, content, link, date, lastSeen, is_read, is_favorite, id_feed, tags, ...)` with `UNIQUE(id_feed, guid)`.
  - `tag(id, name)` and `entrytag(id_tag, id_entry)` (currently empty for Jesse, supported cleanly for other FreshRSS users).
- Import must read from a safely copied snapshot (never write to or lock the live FreshRSS container DB).

### LunaRoute AI Endpoints (Verified on `https://gw.lunaroute.com/v1`)
All model names, base URL, and API key are configured via environment variables. Verified live endpoints and contracts:
1. **Embeddings (`POST /v1/embeddings`):**
   - Four live models (note: omitted from `/v1/models` enumeration, verified by direct POST):
     - `emb-qwen3` (1024 dimensions)
     - `emb-nomic-moe` (768 dimensions)
     - `emb-granite` (768 dimensions)
     - `emb-nomic-code` (3584 dimensions)
2. **System One Decision / Extraction Models (`POST /v1/systemone`):**
   - These models return `CAPABILITY_UNSUPPORTED` on `/v1/responses` and `/v1/chat/completions`; they must be called on `POST /v1/systemone`.
   - **Question shape (`pplx-decider-v1.3`, `djev`):**
     ```json
     {
       "model": "pplx-decider-v1.3",
       "state": "<article and candidates text>",
       "questions": {
         "cand_1": {
           "type": "noul",
           "instructions": "Are the new article and Candidate 1 about the exact same specific news event?"
         }
       }
     }
     ```
     Question `type` supports `noul` (continuous probability 0..1), `choice`, or `score`. `pplx-decider-v1.3` evaluates with 0 output tokens; `djev` uses a short reasoning pass. Multiple candidate questions can be evaluated against one shared `state` in a single request. Verified live JSON response shape:
     ```json
     {
       "model": "pplx-decider-v1.3",
       "answers": {
         "cand_1": { "type": "noul", "noul": 0.9400252665505608 }
       },
       "usage": { "input_tokens": 107, "output_tokens": 0 }
     }
     ```
     (`djev` returns the identical `answers.<key>.noul` shape with non-zero `output_tokens`.)
   - **Extraction shape (`clairic-flash`):**
     ```json
     {
       "model": "clairic-flash",
       "state": "<article and candidates text>",
       "fields": {
         "cand_1": {
           "type": "boolean",
           "description": "True if the new article and Candidate 1 cover the exact same specific news event."
         }
       }
     }
     ```
     Verified live JSON response shape (also supports evaluating multiple fields against one shared `state` in a single call):
     ```json
     {
       "model": "clairic-flash",
       "answers": {
         "cand_1": {
           "value": true,
           "valid": true,
           "complete": true,
           "confidence": 0.9673402032211975,
           "log_probability": -0.03320503234863281
         }
       },
       "truncated": false,
       "usage": { "input_tokens": 204, "output_tokens": 1, "passes": 1 }
     }
     ```
3. **Full LLM (`POST /v1/responses`):**
   - `deepseek-4.1-flash-background` via OpenAI Responses API (`{"model": "deepseek-4.1-flash-background", "input": "..."}`).
   - Jesse's LunaRoute DeepSeek service is rate-limited (not per-token billed), so background workers must respect HTTP 429 / backoff headers and bound concurrency cleanly.

## 4. Approaches Considered

Three architecture and deployment approaches were evaluated:

1. **Go backend + Postgres (`pgvector`) + embedded React/TypeScript SPA via `docker compose` (Chosen by Jesse)**
   - Two containers (`edition` Go binary with embedded static SPA + `pgvector/pgvector:pg17`).
   - Native HNSW vector indexing and Postgres `tsvector` full-text search across all 427k+ articles; zero SQLite write-lock contention when 99 feed pollers, LunaRoute background workers, bulk imports, and UI actions run concurrently.
   - Single static Go binary (no CGO needed), low memory footprint, clean goroutine concurrency, and a client-cached SPA for instant keyboard navigation.
   - *Tradeoff:* Requires two containers in `docker compose` (~200 MB RAM for Postgres) instead of a single container.

2. **Single-container Go + SQLite + in-memory recent vector index + embedded React/TS SPA**
   - One container and one SQLite file to back up, similar to FreshRSS.
   - Holds recent clustering window vectors in RAM (~18 MB for 30 days) and older vectors as blobs.
   - *Tradeoff:* Requires serialized write queues to avoid `SQLITE_BUSY` during heavy imports/clustering, and full-archive vector search across 427k entries would require CGO (`sqlite-vec`).

3. **TypeScript full-stack (Node/Fastify + React SPA) + Postgres (`pgvector`) via `docker compose`**
   - Single language across server, frontend, and OpenAI SDK.
   - *Tradeoff:* Higher baseline memory than Go and less natural concurrency for 99 feed fetchers plus long-running background job queues.

**Decision:** Jesse selected **Approach 1** for clean concurrent background processing, first-class `pgvector` indexing across the archive, and simple `docker compose` operation.

## 5. Product and User Experience Design

### 5.1 Layout (Layout A: Google Reader 2-Pane List + Inline Expand)

Chosen by Jesse via visual mockup review:

- **Desktop (>= 768px): 2-pane layout**
  - **Left Sidebar (~240px, collapsible):**
    - `All Unread` (with unread item count)
    - `Saved` (with saved item count)
    - `Topics` section: auto-discovered high-level topic feeds, ordered by interest score and unread count. Downvoted/muted topics stay listed at the bottom of `Topics` in a muted style with counts intact. Each topic row exposes hover/context controls for "Into this" / "Not into this".
    - `Feeds` section (collapsed by default so the sidebar stays calm): searchable list of raw RSS/Atom subscriptions (grouped by imported FreshRSS category or uncategorized, with unread counts and error indicator badges if a feed is failing).
    - Bottom/top utility action: `+ Add Feed` (opens add/manage feeds modal with URL auto-discovery and OPML import/export).
  - **Main Reading Pane:**
    - **Top bar:** Stream title (e.g., `All Unread`, `AI & Agents`, or a feed name), `[Ranked | Chronological]` segmented toggle, `[Unread | All]` filter toggle, compact search input (`/`), and `Mark all read` button (with undo toast).
    - **Dense scannable list:** Fits ~12-16 collapsed rows per screen. Each row represents either a **story cluster** (2+ overlapping posts) or a **standalone post**:
      - *Standalone row:* source name, title, up to 2 subtle topic tags, relative age, inline quick actions (`↑` into, `↓` not into, `★` save, `✓` read).
      - *Story cluster row:* synthesized cluster headline, `N sources` pill, up to 2 subtle topic tags, newest post age, inline quick actions affecting the cluster.
    - **Inline expansion (`o` / `Enter` / click):**
      - Expanding a **standalone post** opens the sanitized HTML article body directly underneath its row (clean readable column width ~68ch, author/date metadata, link to original, action bar) and marks that post read.
      - Expanding a **story cluster** opens an inline cluster card directly underneath its row showing:
        - Synthesized headline and clickable tabs: **`Overview`** (selected by default once generated) followed by each underlying source article (`Techmeme / FT (4h)`, `Engadget (3h)`, etc.).
        - The **`Overview` tab**: a first-class, neutral-POV overview article written by `deepseek-4.1-flash-background` summarizing the core facts, explicitly calling out where sources differ in angle, emphasis, or claims, and citing/linking each source inline. While the background overview is still generating for a brand-new cluster, the cluster expands directly to the first source tab with a subtle "Generating overview..." note.
        - Individual source tabs: each source's sanitized article body (plus hydrated readability view if the feed only shipped a brief stub), with per-post Save (`s`) and Open Original (`v`), plus cluster-level actions (`+` into, `-` not into, `m` mark entire cluster read).
        - *Read behavior on cluster expand (our call):* Opening a cluster marks the viewed content/cluster read on leaving via `j`/`k` (or pressing `m` to mark the entire cluster read immediately; toggleable setting, defaulting to on so `j`/`k` triage clears overlapping coverage in one step, with `m` toggling back to unread anytime).

- **Mobile (< 768px): Single-column list with thumb triage**
  - Sticky header: drawer button (`☰`) for Saved / Topics / Feeds / Add Feed, current view title, compact `[Ranked | Chrono]` toggle.
  - Horizontal scrollable **topic pills** directly under the header (`All`, `AI & Agents`, `Apple & Hardware`, `Photography`, ...) for one-thumb jumping across topics.
  - Touch-friendly compact rows showing source (or `Cluster · N sources`), age, and 2-line headline.
  - **Gestures:**
    - Swipe right -> mark post/cluster read (with brief Undo snackbar).
    - Swipe left -> "Not into this" (dims and soft-demotes, keeps unread, with brief Undo snackbar).
    - Tap -> expand inline with a large thumb action bar (`Into`, `Not into`, `Save`, `Read all`, `Original`).
  - PWA web manifest and responsive viewport styling so Jesse can pin Edition to his phone home screen.

### 5.2 Stream Ordering, Dimming, and Shared Read State

- **Default order (Jesse's choice):** Ranked by default in `All Unread` and every `Topic` feed. Every stream (including `All Unread`, every `Topic`, and every raw `Feed`) has a `[Ranked | Chronological]` toggle.
- **Soft demote (Jesse's choice):**
  - Clicking `-` ("Not into this") on a post or cluster records negative feedback and marks the item `dimmed` without marking it read.
  - Items whose predicted taste affinity falls below the negative dim threshold also render `dimmed`.
  - In **Ranked** view, dimmed items sink to the bottom (separated cleanly or visually muted) while staying unread.
  - In **Chronological** view, dimmed items remain in exact chronological position, visibly dimmed/muted.
- **Shared read state (Jesse's choice):**
  - Read status is stored once per article (`articles.is_read`).
  - A story cluster's unread state is derived: unread if any member article has `is_read = false`.
  - Marking a post or story cluster read in any view (a Topic feed, `All Unread`, or a raw Feed) immediately updates its state everywhere and decrements all affected unread counts optimistically in the UI.
- **Unread counts (our call):**
  - Sidebar counts represent **unread feed units** (a 5-post story cluster counts as 1 unread story in `All Unread` and in each Topic it belongs to, matching what the user actually has to triage; raw Feed counts show unread articles in that feed).

### 5.3 Desktop Keyboard Bindings

Classic Google Reader ergonomics, ignored when focus is inside an input/textarea:
- `j` / `k`: move to next / previous item (in expanded mode, collapses current and expands next/previous; in list mode, moves selection smoothly with scroll-into-view).
- `n` / `p`: move selection down / up without expanding.
- `o` / `Enter`: toggle inline expansion of the selected item/cluster.
- `[` / `]`: previous / next source tab inside an expanded story cluster.
- `m`: toggle read/unread on the selected post or entire story cluster.
- `s`: toggle Save (star) on the selected post (or active source tab inside an expanded cluster).
- `+` (or `=`): toggle "Into this" on the selected post or story cluster.
- `-`: toggle "Not into this" (dim / soft-demote) on the selected post or story cluster.
- `v`: open original URL in a new background/foreground tab.
- `r`: toggle Ranked / Chronological ordering for the current stream.
- `Shift+A`: mark all unread items in the current stream as read (confirmation when > 50 items, plus Undo toast).
- `g` then `a`: jump to `All Unread`.
- `g` then `s`: jump to `Saved`.
- `g` then `t`: open quick topic/feed switcher palette.
- `/`: focus search bar.
- `?`: open keyboard shortcut cheat-sheet modal.
- `Esc`: collapse expanded item or close modal/palette.

## 6. System Architecture

```mermaid
flowchart LR
  Browser[Desktop & Mobile SPA] -->|JSON API| Server[Go HTTP Server]
  Server -->|Reads & Writes| PG[(Postgres 17 + pgvector)]
  Poller[RSS/Atom Feed Poller] -->|Upsert Articles + Enqueue| PG
  FreshRSS[FreshRSS SQLite Snapshot] -->|edition import-freshrss| PG
  PG -->|SKIP LOCKED Jobs| Workers[AI Pipeline Workers]
  Workers -->|POST /v1/embeddings| LR[LunaRoute API]
  Workers -->|POST /v1/systemone| LR
  Workers -->|POST /v1/responses| LR
  Workers -->|Clusters, Topics, Scores| PG
```

### Single Go Binary (`edition`)
One Go binary with embedded Vite/React assets (`go:embed`) and subcommands:
1. `edition serve`: runs HTTP API + SPA, background feed poller, and AI pipeline workers.
2. `edition import-freshrss --db <path> [--cluster-days 30]`: idempotent importer from a FreshRSS SQLite snapshot.
3. `edition cluster-eval --days 7 --embed emb-qwen3 --deciders pplx-decider-v1.3,djev,clairic-flash --out <dir>`: offline benchmark runner that executes story clustering and topic assignment against a real date window from Postgres without mutating live production clusters, writing side-by-side HTML/Markdown inspection reports and timing/agreement metrics.
4. `edition recluster [--days 30]`: re-runs topic discovery or story clustering for maintenance or after changing models/thresholds.

### Backend Packages (Suggested Module Layout, Builder May Refine)
- `cmd/edition`: CLI entrypoint and subcommands.
- `internal/config`: Env-var configuration (DB URL, bind address, optional auth password, LunaRoute URL/key/models, tuning thresholds).
- `internal/db`: Postgres connection pool (`pgxpool`), embedded SQL migrations, typed query layer.
- `internal/feeds`: Feed discovery (HTML `<link rel="alternate">` + direct RSS/Atom check), SSRF-safe HTTP client, `gofeed` parsing (MIT), `bluemonday` HTML sanitization (BSD-3-Clause), readability/link extraction via `codeberg.org/readeck/go-readability/v2` (MIT) plus URL-canonicalization and scraping heuristics informed by Miniflux (`miniflux/v2`, Apache-2.0, keeping licensing clean vs FreshRSS's AGPL-3.0), OPML import/export, and background polling scheduler.
- `internal/service`: Core domain service layer (stream queries, mark read/unread, save/unsave, feedback, feed CRUD, OPML) shared by Edition's JSON API and future protocol adapters (GReader/Fever).
- `internal/importer`: FreshRSS SQLite reader (pure-Go `modernc.org/sqlite` so Docker stays CGO-free) + batched `pgx` upsert into Postgres.
- `internal/lunaroute`: Typed HTTP client for `/v1/embeddings`, `/v1/systemone` (supporting both `questions` and `fields` adapters behind one `Decider` interface), and `/v1/responses` (with retry, 429 rate-limit backoff, and timeouts).
- `internal/clustering`: Story clustering, cluster synthesis, periodic topic discovery, multi-label topic assignment, and `cluster-eval` harness.
- `internal/ranking`: Interest profile computation, article/cluster scoring, and dim-state evaluation.
- `internal/api`: REST JSON handlers, optional session auth middleware, embedded SPA static serving.
- `web/`: React + TypeScript + Vite + Tailwind CSS SPA.

## 7. Data Model (Postgres 17 + `pgvector`)

### Core Tables
- `categories`: `id BIGSERIAL PK`, `name TEXT UNIQUE NOT NULL`, `freshrss_id BIGINT UNIQUE`, `created_at TIMESTAMPTZ`.
- `feeds`:
  - `id BIGSERIAL PK`, `kind TEXT NOT NULL DEFAULT 'rss'` (`rss` | `atom` | `jsonfeed` | `social` | `whatsapp` | `manual`), `url TEXT UNIQUE NOT NULL`, `title TEXT NOT NULL`, `site_url TEXT`, `description TEXT`, `category_id BIGINT REFERENCES categories(id) ON DELETE SET NULL`, `freshrss_id BIGINT UNIQUE`.
  - Polling state: `etag TEXT`, `last_modified TEXT`, `poll_interval_sec INT DEFAULT 900`, `next_poll_at TIMESTAMPTZ`, `last_polled_at TIMESTAMPTZ`, `last_error TEXT`, `error_count INT DEFAULT 0`, `paused BOOLEAN DEFAULT false`.
- `articles`:
  - `id BIGSERIAL PK`, `feed_id BIGINT NOT NULL REFERENCES feeds(id) ON DELETE CASCADE`, `guid TEXT NOT NULL`, `url TEXT NOT NULL`, `canonical_url TEXT`, `linked_urls TEXT[] NOT NULL DEFAULT '{}'`, `title TEXT NOT NULL`, `author TEXT`, `content_html TEXT`, `content_text TEXT`, `extracted_html TEXT`, `extracted_text TEXT`, `extraction_status TEXT NOT NULL DEFAULT 'none'` (`none` | `ok` | `failed` | `skipped`), `source_meta JSONB`, `published_at TIMESTAMPTZ NOT NULL`, `fetched_at TIMESTAMPTZ NOT NULL DEFAULT now()`.
  - User state: `is_read BOOLEAN NOT NULL DEFAULT false`, `read_at TIMESTAMPTZ`, `is_saved BOOLEAN NOT NULL DEFAULT false`, `saved_at TIMESTAMPTZ`, `state_updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`.
  - Provenance/search: `freshrss_id BIGINT`, `search_tsv TSVECTOR GENERATED ALWAYS AS (...) STORED` (GIN indexed over `title`, `content_text`, and `extracted_text`).
  - Constraint: `UNIQUE(feed_id, guid)`.
  - Indexes: `(is_read, published_at DESC)`, `(is_read, fetched_at DESC)`, `(state_updated_at DESC)`, `(feed_id, is_read, published_at DESC)`, `(is_saved, saved_at DESC)` where `is_saved = true`, `(canonical_url)`, and GIN index on `linked_urls`.
- `article_embeddings`:
  - `article_id BIGINT NOT NULL REFERENCES articles(id) ON DELETE CASCADE`, `model TEXT NOT NULL`, `dims INT NOT NULL`, `embedding vector NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PK(article_id, model)`.
  - Variable-dimension storage with partial expression HNSW indexes per supported dimension (`CREATE INDEX ... USING hnsw ((embedding::vector(1024)) vector_cosine_ops) WHERE dims = 1024`, and the same for `768` and `3584`). This lets `edition cluster-eval` store and compare `emb-qwen3` (1024d) and `emb-nomic-moe` (768d) side-by-side in Postgres and allows switching `EDITION_EMBED_MODEL` via config + `edition recluster` with zero schema surgery.
- `story_clusters`:
  - `id BIGSERIAL PK`, `headline TEXT NOT NULL`, `overview_md TEXT`, `overview_html TEXT`, `embedding_model TEXT`, `centroid_dims INT`, `centroid vector`, `first_published_at TIMESTAMPTZ NOT NULL`, `last_published_at TIMESTAMPTZ NOT NULL`, `article_count INT NOT NULL DEFAULT 0`, `distinct_feed_count INT NOT NULL DEFAULT 0`, `overview_article_count INT NOT NULL DEFAULT 0`, `overview_updated_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ`, `updated_at TIMESTAMPTZ`.
  - Partial expression HNSW indexes on `(centroid::vector(N)) vector_cosine_ops` for `centroid_dims IN (768, 1024, 3584)` + btree on `last_published_at DESC`.
- `story_cluster_articles`:
  - `cluster_id BIGINT NOT NULL REFERENCES story_clusters(id) ON DELETE CASCADE`, `article_id BIGINT UNIQUE NOT NULL REFERENCES articles(id) ON DELETE CASCADE`, `match_score REAL`, `added_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PK(cluster_id, article_id)`.
- `topics`:
  - `id BIGSERIAL PK`, `slug TEXT UNIQUE NOT NULL`, `name TEXT NOT NULL`, `description TEXT NOT NULL`, `embedding_model TEXT`, `centroid_dims INT`, `centroid vector`, `status TEXT NOT NULL DEFAULT 'active'` (`active` | `archived`), `created_at TIMESTAMPTZ`, `updated_at TIMESTAMPTZ`.
- `article_topics`:
  - `article_id BIGINT NOT NULL REFERENCES articles(id) ON DELETE CASCADE`, `topic_id BIGINT NOT NULL REFERENCES topics(id) ON DELETE CASCADE`, `confidence REAL NOT NULL`, `assigned_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PK(article_id, topic_id)`.
  - Index on `(topic_id, article_id)`.
- `feedback`:
  - `id BIGSERIAL PK`, `target_type TEXT NOT NULL CHECK (target_type IN ('article', 'cluster', 'topic'))`, `target_id BIGINT NOT NULL`, `value SMALLINT NOT NULL CHECK (value IN (-1, 1))`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`.
  - `UNIQUE(target_type, target_id)` so clicking again updates or deletes cleanly.
- `article_scores` (materialized cache for fast stream queries):
  - `article_id BIGINT PK REFERENCES articles(id) ON DELETE CASCADE`, `affinity_score REAL NOT NULL DEFAULT 0`, `is_dimmed BOOLEAN NOT NULL DEFAULT false`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`.
- `jobs` (Postgres-backed durable job queue):
  - `id BIGSERIAL PK`, `kind TEXT NOT NULL`, `dedupe_key TEXT UNIQUE`, `payload JSONB NOT NULL`, `status TEXT NOT NULL DEFAULT 'pending'`, `attempts INT NOT NULL DEFAULT 0`, `run_after TIMESTAMPTZ NOT NULL DEFAULT now()`, `last_error TEXT`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`.

## 8. Two-Layer Clustering and Ranking Pipeline

### 8.1 Stage 1: Link Hydration and Article Embedding
- **URL canonicalization and link extraction (on ingest):** Strip tracking parameters (`utm_*`, `fbclid`, `gclid`, `ref`, etc., following Miniflux's Apache-2.0 URL-cleaning patterns) to populate `canonical_url` and extract outbound external links from HTML anchors into `linked_urls` (ignoring self-links, social-share buttons, and image assets).
- **Readability hydration for short/link-only items:** When a newly ingested or recent-window article has fewer than ~400 characters of `content_text` (common for Techmeme, Daring Fireball, excerpt-only feeds, and future WhatsApp/social link posts), enqueue a hydration job before embedding:
  - Target URL: for linkblog posts whose `url` points back to the aggregator/blog while `linked_urls` carries a primary external article link (e.g., Techmeme), hydrate the primary linked URL; otherwise hydrate `url`.
  - Fetch through the SSRF-safe HTTP client with short timeouts (10s), sane size cap (e.g. 5 MB), and polite User-Agent; extract clean content with `codeberg.org/readeck/go-readability/v2` and sanitize via `bluemonday` into `extracted_html` / `extracted_text`.
  - Graceful fallback: on HTTP 401/403/429, paywall shells, timeouts, or non-HTML responses, mark `extraction_status = 'failed'` and proceed immediately with feed `content_text` without blocking embedding or clustering.
- **Embedding:** Combine `title + "\n" + first 1,500 characters of best available text` (preferring `content_text` when substantive, supplemented by `extracted_text` when `content_text` is short) -> batched calls (up to 32 articles/call) to `POST /v1/embeddings` using `EDITION_EMBED_MODEL` (default `emb-qwen3`, 1024d; benchmarked against `emb-nomic-moe` during `cluster-eval`).

### 8.2 Stage 2: Layer 1 (Tight Story Clustering and Neutral Overview Articles)
- Triggered for each newly embedded article:
  1. **Candidate retrieval (URL overlap + `pgvector`):** Find candidate recent `story_clusters` and standalone articles within `±72 hours` from two sources combined:
     - **Direct link match:** Any recent item sharing the same `canonical_url` or intersecting `linked_urls` (immediately links Techmeme, Daring Fireball, and future social/WhatsApp link drops pointing at the same source story).
     - **Vector match:** Top 5 nearest existing `story_clusters` (by centroid) and recent standalone articles with cosine similarity >= `0.72` (configurable).
  2. **Decision call (`POST /v1/systemone`):** If candidates exist, pack the new article (title + 400-char best excerpt + linked URL domain) and all candidate summaries/titles into one shared `state` string, and evaluate one boolean/`noul` question per candidate in a single API call:
     - *"Does the new article cover the exact same specific news event, announcement, product launch, paper, or recurring deal roundup as Candidate N? Answer yes only if a reader who read Candidate N would treat the new article as another take on the same item, not merely the same broad industry."*
  3. **Attachment:** Select the highest-scoring candidate passing threshold (default `>= 0.70`, tuned via `cluster-eval`).
     - Match on existing cluster -> insert into `story_cluster_articles`, update normalized centroid, `article_count`, `distinct_feed_count`, and `last_published_at`.
     - Match on standalone article -> create a new `story_cluster` containing both articles (initial headline = earliest/cleanest title until the overview finishes).
     - No match -> article stays standalone.
  4. **Neutral-POV Overview Generation (`POST /v1/responses` with `deepseek-4.1-flash-background`):**
     - Enqueued when a cluster reaches 2 articles, and refreshed when `article_count >= overview_article_count + 2` (up to a cap, e.g. re-synthesize when size hits 2, 4, 7, 12, preventing runaway regeneration on 16-post deal floods).
     - Input includes each source's feed name, publication time, headline, URL, and substantive excerpt (up to ~1,500 chars per source, prioritizing `content_text` + `extracted_text`).
     - Prompt instructs `deepseek-4.1-flash-background` to return JSON `{headline, overview_md}`:
       - `headline`: concise, factual, neutral headline (<= 90 chars).
       - `overview_md`: a high-quality, neutral point-of-view briefing (2-4 short paragraphs or a lead paragraph plus concise "How coverage differs" bullets) that establishes the verified core facts, explicitly contrasts where sources differ in angle, emphasis, evidence, or claims, avoids filler and hype, and links inline to each cited source by name.
     - Rendered from Markdown to sanitized HTML (`overview_html`) on write so expanding a cluster displays instantaneously.

### 8.3 Stage 3: Layer 2 (Auto-Discovered High-Level Topic Feeds)
- **Topic Discovery / Maintenance** (runs after initial recent-window import, and periodically every 24h or when >= 150 unassigned/new articles accumulate):
  1. Pull embeddings of articles from the last 30 days (up to e.g. 5,000 most recent articles).
  2. Run unsupervised embedding clustering (spherical k-means or agglomerative clustering in Go targeting 10-22 macro clusters with minimum size >= 8).
  3. Send the top 10 representative titles from each discovered cluster, alongside the list of **existing active Topics** (name + description), to `deepseek-4.1-flash-background` (`/v1/responses`).
  4. Instruct the model to keep existing Topics stable whenever they still fit, propose new Topics only for genuinely unrepresented recurring themes (such as "Black Friday & Tech Deals" or "Photography Gear"), and flag empty/dead Topics for archiving. Goal: ~10-20 stable, human-friendly Topics in the sidebar.
  5. Compute/update each Topic's centroid from its representative articles.
- **Per-Article Multi-Label Topic Assignment:**
  1. For each newly embedded article, find the top 6 active Topics by cosine similarity to `topics.centroid` (plus always include any Topic above a loose floor like `0.35`).
  2. Make ONE `POST /v1/systemone` call placing the article (title + 500-char excerpt) and the 6 candidate topic names/descriptions in `state`, asking one question per topic ("Does this article belong in topic `<name>`?").
  3. Attach all passing Topics (default threshold `>= 0.65`, capped at top 3 topics per article).
  4. **Cluster consistency:** When displaying a story cluster in a Topic feed, a cluster appears in every Topic attached to any of its member articles (with at least 1 unread member).

### 8.4 Stage 4: Interest Ranking and Soft Dimming
- **Feedback signals:**
  - Explicit `+1` / `-1` on an `article`, `story_cluster`, or `topic`.
  - Feedback on a `story_cluster` also applies to its member articles for taste-profile training.
- **Affinity calculation (`internal/ranking`):**
  - **Topic component (`topic_score`):** Average of explicit topic votes (`+1`/`-1`) across the article's assigned topics (weighted by assignment confidence).
  - **Embedding component (`embed_score`):** Compare the article's embedding against Jesse's feedback vectors (all `+1` and `-1` articles/clusters, decayed gently with age, e.g., 90-day half-life):
    - `pos_sim` = mean cosine similarity to top-3 nearest positive feedback embeddings (above a minimum similarity floor `0.55` so unrelated votes don't add noise).
    - `neg_sim` = mean cosine similarity to top-3 nearest negative feedback embeddings (above floor `0.55`).
    - `embed_score = pos_sim - neg_sim`.
  - **Combined affinity:** `affinity = 0.55 * topic_score + 0.45 * embed_score` (capped to `[-1, 1]`), overridden strongly when the article/cluster itself has an explicit vote (`+1.0` or `-1.0`).
  - **Dim rule:** `is_dimmed = true` if explicit vote == `-1` OR `affinity <= -0.35` (conservative threshold so items only auto-dim after clear negative signal on a topic or tight cluster neighborhood).
  - **Final Ranked sort score (Attention Firewall):**
    `rank_score = 2.0 * affinity + 1.0 * exp(-age_hours / 36.0) + 0.35 * ln(max(distinct_feed_count, 1))`
    - Corroboration across **distinct feeds/sources** lifts important multi-source stories (preventing one noisy feed from inflating its own score).
    - Non-dimmed items always sort above dimmed items in **Ranked** mode, so even a 4-feed Black Friday deal cluster stays dimmed at the bottom once Jesse downvotes deals.
    - When no feedback exists yet (day 1), `affinity = 0`, so Ranked smoothly surfaces corroborated breaking stories blended with recency.
  - Recomputing `article_scores` across recent/unread articles (~5k-15k rows) runs in-process in milliseconds whenever Jesse clicks `+`/`-`, so rankings update immediately on the next view refresh (and the clicked item updates optimistically in the UI right away).

### 8.5 Build Sequencing and Early Clustering Experiment (`edition cluster-eval`)
Per Jesse's request to start by importing his feeds and use his FreshRSS archive for clustering experiments:
- **Milestone 1 (Import + Experiment):** Build the Postgres/`pgvector` schema, FreshRSS SQLite importer (`edition import-freshrss`), LunaRoute client, readability hydration, and `edition cluster-eval`. Copy a read-only snapshot of Jesse's FreshRSS DB from `fsck.com`, import all 99 feeds and 427k entries, and run `edition cluster-eval --days 7` (~970 real posts) comparing:
  - Decision models: `pplx-decider-v1.3` vs `djev` vs `clairic-flash`
  - Embedding models: `emb-qwen3` (1024d) vs `emb-nomic-moe` (768d)
  - Output a self-contained HTML inspection report showing side-by-side story clusters, sample neutral-POV overviews, auto-discovered topics, agreement rate, latency, and rate-limit behavior.
- **Checkpoint behavior (our call):** Share the Milestone 1 report with Jesse so he can inspect real clusters on his own feeds and adjust default model/threshold picks if he wants, while continuing cleanly into Milestones 2 and 3 (feed poller, live background clustering/overview workers, JSON API, and Layout A desktop/mobile SPA) using defaults (`emb-qwen3`, `pplx-decider-v1.3`, `deepseek-4.1-flash-background`) that remain runtime-configurable via env vars. Automated test suites run fully offline against synthetic fixtures and local Postgres without requiring `fsck.com` or live LunaRoute credentials.

## 9. Feed Fetching, FreshRSS Importer, and API Surface

### 9.1 Feed Polling and Web Feed Adding
- **Add Feed from Web:** User pastes either a direct feed URL or a website URL (e.g., `daringfireball.net`). Backend fetches the page safely, auto-discovers RSS/Atom `<link rel="alternate">` feeds if HTML, lets the user pick if multiple feeds exist, inserts into `feeds`, and triggers an immediate poll.
- **Background Poller:** Concurrent worker pool (default 8 workers) polling feeds where `next_poll_at <= now()`.
  - Sends `If-None-Match` (`ETag`) and `If-Modified-Since` (`Last-Modified`) to respect publishers and stay fast.
  - Adaptive intervals: active feeds poll every ~15 minutes; quiet feeds back off up to 2 hours; failing feeds use exponential backoff up to 24 hours and record `last_error` for visibility in Feed Management.
  - Parses RSS 1.0/2.0, Atom, and JSON Feed via `gofeed`.
  - Sanitizes `content_html` on ingest using `bluemonday` UGC policy (stripping scripts, event handlers, tracking pixels/iframes; adding `target="_blank" rel="noopener noreferrer"` on links) and extracts plain `content_text` for embeddings and full-text search.
  - **SSRF guard (our call):** Feed fetcher blocks private, loopback, and link-local IP ranges on DNS resolution (unless explicitly disabled via `EDITION_ALLOW_PRIVATE_FEEDS=true` for local tests).
- **OPML Import/Export:** Standard OPML 2.0 import and export endpoints for open-source portability.

### 9.2 FreshRSS Back-Import (`edition import-freshrss`)
- Reads a local snapshot copy of FreshRSS's `db.sqlite` (copied from `fsck.com` via `sqlite3 .backup` over SSH, never touching the live container).
- Maps:
  - `category` -> `categories`
  - `feed` -> `feeds` (`url`, `name -> title`, `website -> site_url`, `description`, `category -> category_id`, `id -> freshrss_id`)
  - `entry` -> `articles` (`id_feed -> feed_id`, `guid`, `link -> url`, `title`, `author`, `content -> sanitized content_html + content_text`, `date -> published_at`, `is_read`, `is_favorite -> is_saved`, `id -> freshrss_id`)
- Uses batched inserts (`pgx.CopyFrom` / chunked `INSERT ... ON CONFLICT (feed_id, guid) DO NOTHING`) so 427k entries import cleanly in under ~60 seconds and re-runs are idempotent.
- Enqueues embedding + clustering jobs only for the recent window (`--cluster-days 30`, ~4,454 articles by default, configurable) so the full 30-year archive is immediately searchable without running 427k historical LLM calls.

### 9.3 HTTP JSON API (Summary)
- `GET /api/sidebar`: unread counts for All Unread, Saved, active Topics (with user feedback state), and Feeds (grouped by category, with error status).
- `GET /api/stream`: unified stream endpoint parameterized by `scope` (`all` | `topic` | `feed` | `saved`), `id`, `sort` (`ranked` | `chrono`), `filter` (`unread` | `all`), `q` (search query), `cursor`, `limit`. Returns normalized stream items (`kind: "cluster" | "article"`), each carrying headline, `overview_html` (for clusters) or snippet (for standalone posts), member articles (for clusters), topics, read/saved flags, feedback state, `is_dimmed`, and rank metadata.
- `GET /api/articles/:id`: full sanitized HTML body and metadata (also included or prefetched for next few items so `j`/`k` expand has zero latency).
- `POST /api/articles/:id/read` / `POST /api/clusters/:id/read`: `{is_read: bool}` (updates underlying articles, returns updated unread deltas).
- `POST /api/stream/mark-all-read`: `{scope, id, before_timestamp}` (returns affected article IDs for client-side Undo).
- `POST /api/articles/:id/save`: `{is_saved: bool}`.
- `POST /api/feedback`: `{target_type: "article"|"cluster"|"topic", target_id, value: -1|0|1}` (0 removes vote; immediately recomputes affected scores and returns updated `is_dimmed`).
- `GET /api/feeds`, `POST /api/feeds/discover`, `POST /api/feeds`, `PATCH /api/feeds/:id`, `DELETE /api/feeds/:id`, `POST /api/feeds/opml`, `GET /api/feeds/opml`.
- `GET /api/health`: DB connectivity, poller status, queue depth, last cluster run.

### 9.4 Future Feed-Reader Protocol Readiness (Deferred Past v1)
To keep adding Google Reader API (`/api/greader.php/*`) and Fever API (`/api/fever.php`) straightforward later without bloating v1:
1. **Service-layer boundary:** All read/save/feed/stream operations live in `internal/service` rather than HTTP handlers, so future protocol endpoints are thin adapters.
2. **Sync-friendly IDs and timestamps:** Both `articles.id` and `story_clusters.id` are monotonic `BIGSERIAL` (`int64`, matching GReader 64-bit hex IDs and Fever integer IDs); `articles.fetched_at` supports GReader `crawlTimeMsec` (immune to backdated `published_at`), and `articles.state_updated_at` enables cheap incremental sync deltas.
3. **Route-scoped auth middleware:** Edition's cookie auth attaches only to Edition's web and `/api/*` routes, leaving protocol routes free to mount `ClientLogin` token auth or Fever MD5 API-key auth.
4. **Raw categories preserved alongside Topics:** Imported categories remain attached to feeds for classic folder views, while stable `topics` and `story_clusters` IDs leave the door open to exposing auto-discovered Topics as virtual feeds (containing synthesized cluster overview articles) in GReader/Fever clients later.

## 10. Deployment, Configuration, and Security

### Docker Compose (`compose.yaml`)
- Service `postgres`: `pgvector/pgvector:pg17`, persistent volume `edition_pgdata`, healthcheck via `pg_isready`.
- Service `edition`: multi-stage Dockerfile (Node builds `web/` -> Go builds static `edition` binary embedding `web/dist` -> minimal distroless/alpine runtime image). Exposes `0.0.0.0:8080:8080` (configurable via `EDITION_PORT`).
- Configuration via `.env` (gitignored; `.env.example` committed):
  - `DATABASE_URL`
  - `EDITION_ADDR` (default `:8080`)
  - `EDITION_PASSWORD` (optional; see below)
  - `LUNAROUTE_BASE_URL` (default `https://gw.lunaroute.com/v1`)
  - `LUNAROUTE_API_KEY`
  - `EDITION_EMBED_MODEL` (default `emb-qwen3`)
  - `EDITION_DECIDER_MODEL` (default `pplx-decider-v1.3`)
  - `EDITION_LLM_MODEL` (default `deepseek-4.1-flash-background`)

### Authentication (Our Call)
- Single-user optional password login controlled by `EDITION_PASSWORD` (plaintext or bcrypt hash via `EDITION_PASSWORD_HASH`).
- When unset (for private Tailscale deployments like Jesse's `magic-kingdom`), routes require no login and startup logs a clear notice.
- When set (for open-source users deploying on public VPSs), HTTP-only `SameSite=Lax` signed session cookie protects all UI and `/api/*` endpoints behind a clean single-field login screen.

## 11. Testing Strategy

- **Go unit and integration tests:** Real Postgres (`pgvector`) test harness (no mocked SQL); real RSS/Atom/OPML fixture feeds; FreshRSS SQLite importer tested against a synthetic SQLite fixture matching the exact verified FreshRSS schema; HTTP API tests verifying shared read state across topics, clusters, and raw feeds, plus soft-dimming in both Ranked and Chronological views.
- **LunaRoute adapter tests:** Contract tests verifying exact JSON shapes for `/v1/embeddings`, `/v1/systemone` (`questions` and `fields`), and `/v1/responses` (including 429 retry/backoff handling), plus an optional live integration test gated by env var.
- **Frontend tests:** Vitest/Testing Library tests for keyboard bindings (`j`/`k`/`o`/`m`/`s`/`+`/`-`/`r`), optimistic state updates, and cluster source tab switching; Playwright end-to-end checks on desktop and mobile viewports against a real running server + Postgres.

## 12. Decisions vs. Calls vs. Left to the Builder

### Decided by Jesse
- Project name: **Edition** (`obra/edition` on GitHub, open source, single user).
- Deployment: Docker Compose on `magic-kingdom` (`0.0.0.0` for Tailscale access).
- Architecture: Approach 1 (Go backend + Postgres `pgvector` + embedded React/TypeScript SPA).
- UI layout: Layout A (Google Reader 2-pane list with inline expand on desktop; mobile list with quick topic switching and swipe triage; clean, light, fast feel).
- Clustering model: Two layers (tight story clusters with high-quality neutral-POV overview articles highlighting coverage differences + auto-discovered high-level topic feeds in the sidebar; reading/marking read anywhere marks read everywhere).
- Attention firewall and link hydration: Readability fetching for short/link-only posts (drawing on permissively licensed Go engines/libraries such as `codeberg.org/readeck/go-readability/v2` and Miniflux's Apache-2.0 scraping/URL-cleaning patterns), canonical `linked_urls` extraction, source `kind` extensibility for future social/WhatsApp link drops, and distinct-source corroboration in ranking.
- Future protocol readiness: Keep schema and service boundaries ready for adding Google Reader / Fever APIs (and exposing Topics as virtual feeds) after v1.
- Interest signals and ordering: Per-post and per-cluster (plus topic) "into this / not into this" feedback; Ranked default with Chronological toggle on every stream; soft demote (dimmed items stay unread and remain visible dimmed in chronological views).
- Scope: Saving/starring in v1; sharing deferred; add feeds from the web; full FreshRSS back-import from `fsck.com` starting early and used for clustering experiments.
- AI stack: LunaRoute (`emb-qwen3` / `emb-nomic-moe` / `emb-granite` / `emb-nomic-code` embeddings; `pplx-decider-v1.3` / `djev` / `clairic-flash` decision models; `deepseek-4.1-flash-background` full LLM).

### Our Calls (Flagged for Jesse to Verify on Read)
- **Cluster expand read behavior:** Opening a story cluster marks the viewed source tab read; advancing past an expanded cluster with `j`/`k` (or hitting `m`) marks the entire cluster read (with a toggleable setting).
- **Unread count semantics:** `All Unread` and Topic counts show unread feed units (a story cluster counts as 1 item to triage), while raw Feeds show unread article count.
- **Recent clustering window on backfill:** Import all 427k FreshRSS articles for archive/search, and enqueue clustering for the last 30 days (~4,454 articles) by default rather than back-clustering 30 years on day 1.
- **Auth:** Optional single-user password via `EDITION_PASSWORD` (zero login friction on private Tailscale when unset, ready for public Docker installs when set).
- **SSRF protection & HTML sanitization:** Block private IPs on feed fetch by default and sanitize all feed HTML server-side via `bluemonday`.
- **FreshRSS migration cadence:** One-time (idempotent/repeatable) import from a safe snapshot of `fsck.com`, after which Edition polls the 99 feeds directly.
- **Dimension-flexible vector storage:** `article_embeddings` keys by `(article_id, model)` with untyped `vector` + partial expression HNSW indexes for 768/1024/3584 dims so `cluster-eval` can compare `emb-qwen3` and `emb-nomic-moe` side-by-side and model switching never requires schema changes.
- **Milestone 1 experiment flow:** Build and run the FreshRSS import + 7-day `cluster-eval` report first so Jesse sees real clusters early, while keeping the rest of the build non-blocking using runtime-configurable defaults (`emb-qwen3`, `pplx-decider-v1.3`, `deepseek-4.1-flash-background`).
- **Readability/scraper licensing:** Use MIT/BSD-3-Clause Go libraries (`go-readability/v2`, `gofeed`, `bluemonday`) and borrow URL-cleaning/scraping patterns from Apache-2.0 Miniflux (`miniflux/v2`), avoiding FreshRSS's AGPL-3.0 code.

### Left to the Builder
- Exact Go packages, migration tool (e.g., `golang-migrate` or embedded numbered SQL), and React state/styling libraries (e.g., TanStack Query + Tailwind).
- Exact visual palette, typography scale, spacing, and mobile swipe animation physics (keeping the clean, light, airy editorial direction from the Layout A mockup).
- Exact prompt wording, batch sizes, worker pool sizes, and initial numeric weights/thresholds (to be validated and tuned via `edition cluster-eval`).
- Exact clustering implementation details for periodic topic discovery (e.g., spherical k-means vs agglomerative clustering in Go).
- Exact search UI affordances and feed-management modal layout.
