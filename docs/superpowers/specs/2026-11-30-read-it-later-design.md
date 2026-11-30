# Edition Read-It-Later System Design Specification

**Date:** 2026-11-30
**Status:** Draft for approval
**Target implementers & testers:** `lunaroute/deepseek-4.1-flash` subagents (2 review rounds) + backstop verification
**Related issue:** [obra/edition#5](https://github.com/obra/edition/issues/5) (Agent-forward CLI, shares Bearer API token auth)

---

## 1. Overview & Goals

Turn Edition's existing **Saved** view into a complete, offline-ready personal read-it-later service (Instapaper / Pocket / Readwise Reader workflow) integrated into the same single-binary Go + SQLite + React PWA app.

### Core user journeys
1. **Save any web URL from anywhere:**
   - Web UI ("Save URL" input inside the `Saved` view, plus pasting a URL into `Cmd+K` QuickSwitcher).
   - **iOS / iPadOS / iPhone Duo:** Apple Shortcut in the native iOS Share Sheet sending `POST /api/saved` with a Bearer token (iOS Safari does not reliably support PWA `share_target`).
   - **Desktop / Android PWA:** `manifest.webmanifest` `share_target` (`GET /?share=1&url=...&title=...&text=...`).
   - **Desktop browsers:** One-click bookmarklet from Settings -> Capture.
   - **API / scripts / future CLI:** `POST /api/saved` with optional caller-supplied `content_html` for paywalled or logged-in pages where server-side fetch hits a login wall.
2. **Read clean, full HTML offline and online:**
   - Every saved URL stores **both** sanitized `extracted_html` (rich readable markup: headings, paragraphs, blockquotes, code blocks, lists, tables, figures/captions, images, links) **and** plain `extracted_text` (powering SQLite FTS5 search, semantic embeddings, Previous Coverage, and compact 5-line card excerpts).
   - Existing `/api/sync` already syncs all `is_saved = 1` articles in full into IndexedDB, so saved URLs are automatically readable offline on phones, tablets, and desktops.
3. **Unified triage queue:**
   - Manually saved URLs and starred RSS feed articles live together in **Saved**, ordered newest-saved first (`saved_at DESC`).
   - **Unread** is the active reading queue; marking a saved item read archives it (still accessible under **All** inside Saved).
   - Manually saved URLs stay isolated from the RSS feed firehose: they do not appear in `All Unread`, subscribed `Feeds`, OPML exports, Front Page editions, topics, or news story clusters, and `Mark all as read` never marks them read. They **are** embedded so they participate in FTS5 search and Previous Coverage.

### Explicit non-goals (out of scope for v1)
- Inline highlights and text annotations (v2).
- PDF text extraction (v2; v1 saves PDF URLs as clean bookmarks with `extraction_status = 'skipped'` and an "Open original" link).
- Pocket / Instapaper / Omnivore / Raindrop bulk importer (v2).
- Dedicated browser extension (v2; v1 accepts optional `content_html` on `POST /api/saved` so a future extension works without API changes).
- Agent-forward CLI (tracked separately in `obra/edition#5`).
- Zero Push or Notification APIs (standing project constraint).

---

## 2. Why Both `extracted_html` and `extracted_text`

| Column | Role | Consumers |
| --- | --- | --- |
| `articles.extracted_html` | Sanitized readable HTML preserving article structure, formatting, code blocks, blockquotes, lists, tables, figures, and resolved images | `ExpandedArticle.tsx` Reader view, offline IndexedDB corpus (`/api/sync`), lead-image extraction |
| `articles.extracted_text` | Plain text derived directly from `extracted_html` via `SanitizeHTML` | `articles_fts` (SQLite FTS5 triggers), `ArticleEmbedder` (`article_embeddings` + in-process `VectorIndex`), Previous Coverage, compact 5-line card excerpts (`snippet`) |

### `extracted_html` fidelity & security rules
1. **Resolve relative URLs before sanitization:**
   - Resolve relative `<img src>` and `<a href>` attributes against the final post-redirect URL so images and links work when rendered on `magic-kingdom:8080`.
   - Promote lazy-loaded images: if `<img src>` is missing or a `data:` placeholder and `data-src` (or first URL in `data-srcset` / `srcset`) resolves to a valid `http(s)` URL, copy it into `src` before sanitization.
2. **Preserve rich reading markup (`internal/feeds/sanitize.go`):**
   - Keep `bluemonday.UGCPolicy()` baseline (headings `h1`-`h6`, `p`, `br`, `hr`, `blockquote`, `pre`, `code`, `ul`, `ol`, `li`, `dl`, `dt`, `dd`, `table`/`thead`/`tbody`/`tr`/`th`/`td`, `em`, `strong`, `del`, `sup`, `sub`, `a`, `img`).
   - Explicitly allow `<figure>` and `<figcaption>` (standard output of `go-readability/v2` for captioned images and code figures).
   - Keep strict XSS defense: no `<script>`, `<style>`, `<iframe>`, `<object>`, `<embed>`, `<form>`, `on*` handlers, or `javascript:`/`vbscript:`/`data:text/html` URLs. External `<a>` tags keep `target="_blank" rel="nofollow noopener noreferrer"`.
   - Frontend `web/src/lib/sanitizeHtml.ts` stays as defense-in-depth (it already allows `<figure>`/`<figcaption>` and strips dangerous elements/attributes).
3. **Never drop caller-supplied HTML:**
   - When `POST /api/saved` includes `content_html`, do not make an outbound HTTP fetch.
   - First try `readability.FromReader(strings.NewReader(contentHTML), parsedURL)` -> `RenderHTML` -> resolve URLs -> `SanitizeHTML`.
   - If readability returns an error or empty plain text (for example, caller passed a pre-extracted HTML fragment rather than a full HTML page), fall back directly to resolving relative URLs + `SanitizeHTML(contentHTML)`.
4. **Never lose a bookmark when extraction fails:**
   - If server fetch returns a non-200 status (e.g. 403 paywall, 429 rate limit), times out, fails SSRF checks, or returns non-HTML (e.g. `application/pdf`), still save the bookmark with:
     - `extraction_status = 'skipped'` for non-HTML content types (PDF, binary) or `'failed'` for fetch/parse errors.
     - `source_meta.extraction_error` recording a concise human-readable reason (capped at 200 chars, no stack traces or internal IPs).
     - Title priority: caller-supplied `title` (`title_source: "user"`) -> readability `Title()` (`title_source: "extracted"`) -> HTML `<title>` (`title_source: "extracted"`) -> cleaned `host + path` (`title_source: "fallback"`).

---

## 3. Data Model & SQLite Migration (`005_read_it_later.sql`)

Edition already includes `'manual'` in `feeds.kind` (`001_init.sql:19`), `articles.source_meta`, `articles.extracted_html`, `articles.extracted_text`, `articles.is_saved`, `articles.saved_at`, `articles.canonical_url`, and `idx_articles_saved`.

Create `internal/db/migrations/005_read_it_later.sql`:

```sql
-- Read-it-later system feed, Bearer API tokens, and Saved queue index.

-- Single non-polled container feed for manually saved URLs.
-- Uses a non-HTTP scheme so it can never collide with a subscribed RSS URL.
INSERT OR IGNORE INTO feeds (kind, url, title, paused, poll_interval_sec)
VALUES ('manual', 'edition://saved-urls', 'Saved URLs', 1, 86400);

-- Hashed Bearer tokens for iOS Shortcuts, bookmarklets, and CLI clients.
CREATE TABLE api_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    token_prefix TEXT NOT NULL,
    token_hash TEXT UNIQUE NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    last_used_at TEXT
);

-- Fast unread/all saved-queue pagination ordered by saved_at DESC.
CREATE INDEX idx_articles_saved_queue
    ON articles (is_saved, is_read, saved_at DESC, id DESC)
    WHERE is_saved = 1;
```

### Structured `articles.source_meta` for saved URLs
Define a typed Go struct in `internal/model/model.go`:

```go
// SavedMeta holds optional read-it-later metadata inside articles.source_meta.
type SavedMeta struct {
    SiteName        string `json:"site_name,omitempty"`
    Domain          string `json:"domain,omitempty"`
    ImageURL        string `json:"image_url,omitempty"`
    Note            string `json:"note,omitempty"`
    SavedVia        string `json:"saved_via,omitempty"`        // "web", "shortcut", "share", "bookmarklet", "api"
    TitleSource     string `json:"title_source,omitempty"`     // "user", "extracted", "fallback"
    ExtractionError string `json:"extraction_error,omitempty"` // omitted/deleted when extraction succeeds
}
```

When merging updates into `source_meta` on any article that already has `source_meta` JSON, parse into `map[string]any`, preserve unknown keys, apply set/delete changes, and re-marshal (deleting empty keys like `extraction_error` on successful extraction or `note` when cleared).

### Model & SQL projection additions
1. **`internal/model/model.go` & `web/src/api/types.ts`:**
   - Add to `Article`: `FeedKind string` (`json:"feed_kind,omitempty"`), `Note string` (`json:"note,omitempty"`), `ExtractionError string` (`json:"extraction_error,omitempty"`).
   - Add to `StreamItem`: `FeedKind string` (`json:"feed_kind,omitempty"`), `SavedAt *time.Time` (`json:"saved_at,omitempty"`), `Note string` (`json:"note,omitempty"`), `ExtractionStatus string` (`json:"extraction_status,omitempty"`).
   - Add to `SidebarData`:
     - `SavedCount int` (`json:"saved_count"`) — **unread** saved count (`WHERE is_saved = 1 AND is_read = 0`), matching `all_unread`, `topic.unread_count`, and `feed.unread_count`.
     - `SavedTotal int` (`json:"saved_total,omitempty"`) — total saved count (`WHERE is_saved = 1`).
   - Add `APIToken`:
     ```go
     type APIToken struct {
         ID          int64      `json:"id"`
         Name        string     `json:"name"`
         TokenPrefix string     `json:"token_prefix"`
         CreatedAt   time.Time  `json:"created_at"`
         LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
     }
     ```
2. **Exact SQL projection updates in `internal/service/stream.go`:**
   - `articleColumns` (`stream.go:459-468`): add `f.kind` after `f.title`, replace `f.title` with the `CASE WHEN f.kind = 'manual' ...` display expression below, and update `articleScan.dests` (`stream.go:505-516`) + `articleScan.articleValue` to populate `FeedKind`, `Note`, and `ExtractionError` from `source_meta`.
   - `streamArticleColumns` (`stream.go:481-491`): add `f.kind`, `a.extraction_status`, and `COALESCE(a.source_meta, 'null')`; replace `f.title` with the same `CASE` expression; update `streamArticleScan.dests` (`stream.go:551-559`) and `articleStreamItem` (`stream.go:711-731`) to copy `FeedKind`, `SavedAt`, `Note`, and `ExtractionStatus`.
   - `hydrateLeadImages` (`stream.go:758-760`): add `COALESCE(source_meta, 'null')` to the `SELECT` and fall back to `source_meta.image_url` when `leadImageURL(...)` returns empty.
   - `GetArticle` (`stream.go:1080-1094`) and `populateSyncArticleDisplay` (`sync.go:494-510`): apply the same `source_meta.image_url` fallback when HTML body has no content image.

---

## 4. Manual Feed Isolation Matrix (Mandatory Invariants)

Because manually saved URLs live in `articles` under `feeds.kind = 'manual'`, **every** query and worker below must apply these exact rules:

| Subsystem & Exact Location | Required Behavior |
| --- | --- |
| `internal/feeds/poller.go:223-225` (`pollDueFeeds`) & `:70-79` (`PollFeedNow`) | `pollDueFeeds` adds `AND kind != 'manual'`. `PollFeedNow` loads `kind`; if `kind == "manual"`, returns `nil` immediately without fetching or touching `last_error`. |
| `internal/service/feeds.go:82` (`ListFeeds`), `:352` (`GetHealth`), `UpdateFeed`, `DeleteFeed` | `ListFeeds` adds `WHERE f.kind != 'manual'`. `GetHealth` counts `WHERE kind != 'manual'`. `UpdateFeed` and `DeleteFeed` reject `kind = 'manual'` with `ErrNotFound`. |
| `internal/feeds/opml.go:147` (`Export`) | OPML export query adds `WHERE f.kind != 'manual'`. |
| `internal/service/stream.go:40-52` (`sidebarAllUnreadSQL`), `:54-81` (`sidebarTopicsSQL`), `:83-89` (`sidebarFeedsSQL`) | `sidebarFeedsSQL` adds `WHERE f.kind != 'manual'`. `sidebarAllUnreadSQL` excludes `a.feed_id IN (SELECT id FROM feeds WHERE kind = 'manual')`. `sidebarTopicsSQL` unclustered branch excludes manual-feed articles. `GetSidebar` sets `SavedCount` to `SELECT count(*) FROM articles WHERE is_saved = 1 AND is_read = 0` and `SavedTotal` to `SELECT count(*) FROM articles WHERE is_saved = 1`. |
| `internal/service/stream.go:459-491` (`feed_title` display) | Project display `feed_title` as `CASE WHEN f.kind = 'manual' THEN COALESCE(NULLIF(json_extract(a.source_meta, '$.site_name'), ''), NULLIF(json_extract(a.source_meta, '$.domain'), ''), 'Saved') ELSE f.title END`. |
| `internal/service/stream.go:576-603` (`articleConditions`) | For `scope == "all"`, `"topic"`, and `"feed"`, add `f.kind != 'manual'`. For `scope == "saved"`, honor `filter == "unread"` (`NOT a.is_read`) and `filter == "all"`, and order `saved` chrono by `a.saved_at DESC NULLS LAST, a.id DESC`. |
| `internal/service/mutations.go:148-192` (`markStreamRead`) | Append `AND articles.feed_id NOT IN (SELECT id FROM feeds WHERE kind = 'manual')` for **all** scopes (`all`, `topic`, `feed`) so `Mark all as read` never marks read-it-later items read (and targeting the manual feed ID directly marks 0 rows or returns `ErrInvalidInput`). |
| `internal/service/mutations.go:244-266` (`SetArticleSaved`) | When `isSaved == false` and the article's feed has `kind = 'manual'`, delete the manual row instead of leaving an invisible unsaved orphan (so swipe-unsave and card Unsave buttons stay consistent with `DELETE /api/saved/{id}`). For subscribed RSS feed articles, only clear `is_saved = 0, saved_at = NULL`. |
| `internal/clustering/embed.go:46-89` (`EmbedBatch`) | Still embeds `kind = 'manual'` articles into `article_embeddings`, and checks feed kind before enqueueing `story_cluster` and `topic_assign` (skipping both for `kind = 'manual'`). |
| `internal/clustering/story.go:244-273` (`linkCandidates`) | Add `AND f.kind != 'manual'` so RSS link clustering can never absorb a manually saved URL into a news `story_cluster`. |
| `internal/clustering/topics.go:290-302` (`topicLoadRecentArticles`), `:802-807` (`BackfillTopic`), `:964-970` & `:1012-1016` (`PreviewTopic`) | Join `feeds f ON f.id = a.feed_id` and add `AND f.kind != 'manual'` so manual bookmarks never feed topic discovery, topic backfill, or custom-topic previews. |
| `internal/clustering/edition.go:213-218` (`HasNewArticlesSinceLatest`), `:289-292` (unread count), `:429-433` (candidates) | Exclude `f.kind != 'manual'` at all three sites so saving a URL never triggers or enters a Front Page edition. |
| `internal/ranking/ranker.go:159-165` (`loadTargets`) | Exclude `feed_id NOT IN (SELECT id FROM feeds WHERE kind = 'manual')` so the ranker does not score read-it-later bookmarks. |
| `internal/service/coverage.go` (`PreviousCoverage`) | **Intentional inclusion:** manual saved URLs remain eligible in `article_embeddings` / Previous Coverage so previously saved longreads surface as prior reading context alongside archived feed posts. |
| `internal/feeds/hydrate.go:86-98` (`HydrateArticle`) | On both success and failure, bump `state_updated_at = db.Now()`. On failure/skip, persist `ErrorMessage` into `source_meta.extraction_error`; on success, delete `source_meta.extraction_error`. |
| `internal/service/sync.go:365-388` (`loadFullSyncArticleIDs`) | `saved_ids` already includes all `is_saved = 1` articles; add `AND feed_id NOT IN (SELECT id FROM feeds WHERE kind = 'manual')` to `recent_ids`. |
| `web/src/lib/localStream.ts:220-280,326,386-435` | Exclude `article.feed_kind === 'manual'` from `scope === 'all'`, `scope === 'topic'`, and `all_unread` deltas. In `scope === 'saved'`, honor `filter` (`unread` vs `all`) and sort by `saved_at DESC` (fallback `published_at DESC`). Update `saved_count` delta when `is_read` OR `is_saved` changes on any saved item (count unread saved items). |
| `web/src/state/readerStore.ts:229-265` (`adjustSidebarReadCounts`) & `:1664-1668` (`toggleSave`) | When marking a `feed_kind === 'manual'` article read/unread, do **not** modify `all_unread`, topic counts, or feed counts. For **any** article where `is_saved === true`, toggling `is_read` adjusts `saved_count` (`-1` on read, `+1` on unread). In `toggleSave`, only adjust `saved_count` when the article is unread (and `saved_total` on every save/unsave). |

---

## 5. Page Extraction Module (`internal/feeds/extract.go`)

Factor extraction out of `internal/feeds/hydrate.go` into a shared, pure-testable module used by both background RSS hydration and interactive read-it-later saves:

```go
type ExtractedPage struct {
    FinalURL      string
    CanonicalURL  string
    Title         string
    Author        string
    SiteName      string
    Domain        string
    Excerpt       string
    ImageURL      string
    PublishedAt   *time.Time
    ExtractedHTML string
    ExtractedText string
    LinkedURLs    []string
    Status        string // "ok", "failed", "skipped"
    ErrorMessage  string
}
```

### Functions
1. `ExtractFromURL(ctx context.Context, client *http.Client, rawURL string) ExtractedPage`
   - Uses `client` (`NewSafeHTTPClient` in production, preventing SSRF on initial dial and every redirect hop).
   - Timeout controlled by `ctx` (15s for interactive `POST /api/saved` / refetch, 10s for background `HydrateArticle`).
   - Headers: `User-Agent: Edition/1.0`, `Accept: text/html,application/xhtml+xml;q=0.9,*/*;q=0.1`.
   - Reads at most `hydrateMaxBodyBytes` (5 MiB).
   - Non-2xx status -> `Status: "failed"`, `ErrorMessage: fmt.Sprintf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))`.
   - Non-HTML `Content-Type` (after `mime.ParseMediaType`, anything other than `text/html` or `application/xhtml+xml`) -> `Status: "skipped"`, `ErrorMessage: fmt.Sprintf("unsupported content type %q", mediaType)`.
   - Delegates parsed body + `resp.Request.URL` to `ExtractFromHTML`.
2. `ExtractFromHTML(pageURL *url.URL, htmlBody string) ExtractedPage`
   - Pre-pass on HTML node tree: promote lazy `<img data-src>` / `data-srcset` -> `src`, resolve relative `img[src]` and `a[href]` against `pageURL`.
   - Run `readability.FromReader` -> `RenderHTML` -> `SanitizeHTML`.
   - If readability fails or produces empty `plainText`, fall back to resolving relative URLs on `htmlBody` and running `SanitizeHTML` (supports pre-extracted HTML fragments; empty text after fallback returns `Status: "failed"`, `ErrorMessage: "no readable content found"`).
   - Populate `Title` (`article.Title()` -> HTML `<title>` -> cleaned `host + path`), `Author` (`article.Byline()`), `SiteName` (`article.SiteName()` -> normalized hostname without `www.`), `Domain` (lowercase hostname without `www.`), `Excerpt` (`article.Excerpt()` -> first 360 runes of `ExtractedText`), `ImageURL` (validated `article.ImageURL()` -> `ExtractLeadImage(finalURL, extractedHTML)`), `PublishedAt` (`article.PublishedTime()` if valid & non-zero), `LinkedURLs` (`ExtractLinkedURLs(finalURL, extractedHTML)`).
3. `Hydrator.HydrateArticle(ctx, articleID)`
   - Calls `ExtractFromURL`, updates `extracted_html`, `extracted_text`, `extraction_status`, merges `source_meta` (clearing `extraction_error` on success, setting it on failure/skip, and updating `site_name`/`domain`/`image_url` + upgrading `title`/`author` for `kind = 'manual'` rows when `source_meta.title_source == "fallback"`), and bumps `state_updated_at = db.Now()`.

---

## 6. Bearer Token Auth (`internal/config`, `internal/api/auth.go`, `internal/service/tokens.go`)

### Configuration & wiring
- Add `APIToken string` to `config.Config` (`internal/config/config.go:12-32`), loaded from `EDITION_API_TOKEN` in `config.Load()`.
- Add fluent builder options on `AuthManager` (`internal/api/auth.go`):
  - `func (a *AuthManager) WithAPIToken(token string) *AuthManager`
  - `func (a *AuthManager) WithTokenVerifier(verifier TokenVerifier) *AuthManager`
  ```go
  type TokenVerifier interface {
      VerifyToken(ctx context.Context, plaintext string) (bool, error)
  }
  ```
- Wire both in `internal/app/app.go` (`auth.WithAPIToken(cfg.APIToken).WithTokenVerifier(tokenService)`).

### Request authentication order in `AuthManager.Authenticated(r)`
1. If `!a.Enabled()` (no password or password hash configured) -> return `true` immediately. (Preserves existing no-auth local Tailscale mode; API tokens can still be created and stored ahead of enabling a password.)
2. Check `Authorization` header for a case-insensitive `Bearer <token>` prefix:
   - If `a.apiToken != ""` and `subtle.ConstantTimeCompare` matches -> return `true`.
   - Else if `a.tokenVerifier != nil` -> call `VerifyToken(r.Context(), token)`; if `ok && err == nil` -> return `true`.
   - If a `Bearer` header was sent and failed verification -> return `false` immediately (do not fall through to a session cookie).
3. Otherwise verify the `edition_session` cookie as today.

### Token format & management (`internal/service/tokens.go`, `internal/api/handlers_tokens.go`)
- Plaintext token: `"ed_"` + 32 random bytes base64url-encoded without padding (46 chars).
- Stored fields: `name` (trimmed, 1-80 chars), `token_prefix` (first 10 chars), `token_hash` (lowercase hex SHA-256).
- `VerifyToken` hashes the candidate token, checks `api_tokens.token_hash`, and updates `last_used_at` only if `last_used_at IS NULL` or older than 5 minutes (throttling SQLite writes).
- Endpoints (all wrapped in `auth.RequireAuth`):
  - `GET /api/settings/tokens` -> `200 OK` `{ "tokens": APIToken[] }`
  - `POST /api/settings/tokens` `{ "name": "iPhone Shortcut" }` -> `201 Created` `{ "token": APIToken, "plaintext": "ed_..." }` (`400` if name empty or >80 chars)
  - `DELETE /api/settings/tokens/{id}` -> `204 No Content` (`404` if not found)

---

## 7. Read-It-Later Service & HTTP API (`internal/service/saved.go`, `internal/api/handlers_saved.go`)

All endpoints are wrapped in `auth.RequireAuth`.

### 7.1 `POST /api/saved`
Save a web URL to the read-it-later queue.

**Request Go struct & JSON contract:**
```go
type SaveURLRequest struct {
    URL         string `json:"url"`
    Title       string `json:"title,omitempty"`
    Note        string `json:"note,omitempty"`
    ContentHTML string `json:"content_html,omitempty"`
    SavedVia    string `json:"saved_via,omitempty"`
    Wait        *bool  `json:"wait,omitempty"` // nil defaults to true
}
```
- Validation:
  - `url` required, `feeds.SafeHTTPURL(url) != ""`, length <= `2048` -> else `400 Bad Request`.
  - `note` trimmed, length <= `4000` runes -> else `400 Bad Request`.
  - `title` trimmed, length <= `500` runes -> else `400 Bad Request`.
  - `content_html` bounded by `maxJSONBodyBytes` (2 MiB).
  - `wait`: pointer field; `wait == nil || *wait` runs extraction inline (15s timeout) when `content_html == ""`. `*wait == false` inserts immediately with `extraction_status = 'none'`, enqueues `jobs.KindHydrate` (dedupe key `hydrate:<id>`), and returns `201 Created` immediately (for fast iOS Shortcuts). When `content_html != ""`, `ExtractFromHTML` always runs inline.

**Deduplication on canonical URL:**
Compute `canonical := feeds.CanonicalizeURL(rawURL)` (and after redirect if fetched inline, also check `CanonicalizeURL(finalURL)`).
1. **Matches an existing article in a subscribed feed (`kind != 'manual'`):**
   - Update `is_saved = 1`, `is_read = 0`, `read_at = NULL`, `saved_at = now`, `state_updated_at = now`. (See Open Choice #2 in Section 11.)
   - Merge non-empty `note` into `source_meta` (preserving existing keys).
   - If `content_html != ""` and `extraction_status != 'ok'`, save extracted HTML/text and clear `extraction_error`. Else if `extraction_status != 'ok'`, run/enqueue hydration.
   - Return `200 OK`: `{ "article": Article, "created": false, "deduplicated": true }`.
2. **Matches an existing article in the `manual` feed:**
   - Update `is_saved = 1`, `is_read = 0`, `read_at = NULL`, `saved_at = now`, `state_updated_at = now`.
   - If caller supplied `title`, update `title` and set `source_meta.title_source = "user"`.
   - Merge non-empty `note` into `source_meta`.
   - If `content_html != ""`, re-run `ExtractFromHTML` and update `extracted_html`, `extracted_text`, `extraction_status`, and `source_meta`.
   - Return `200 OK`: `{ "article": Article, "created": false, "deduplicated": true }`.
3. **New URL (no canonical match):**
   - Insert into `articles` under the `manual` feed (`guid = canonical`, `url = finalURL`, `canonical_url = canonical`, `title`, `author`, `extracted_html`, `extracted_text`, `extraction_status`, `linked_urls`, `source_meta` including `title_source`, `published_at` = extracted `PublishedAt` or `now`, `fetched_at = now`, `is_read = 0`, `is_saved = 1`, `saved_at = now`, `state_updated_at = now`).
   - Enqueue `jobs.KindEmbed` (when AI is ready and extraction ran inline; when `wait == false`, `KindHydrate` completion already enqueues `KindEmbed` in `internal/app/app.go`).
   - Return `201 Created`: `{ "article": Article, "created": true, "deduplicated": false }`.

**Concurrency:** `UNIQUE (feed_id, guid)` on the `manual` feed + `ON CONFLICT (feed_id, guid) DO UPDATE` inside the write transaction guarantees concurrent duplicate saves return a clean `200`/`201` with exactly one row and zero 500s.

### 7.2 `PATCH /api/saved/{id}`
Update mutable bookmark metadata on any saved article (`is_saved = 1`).
- Request JSON: `{ "title"?: string, "note"?: string }` (pointer fields: omitted = unchanged; empty `note: ""` clears note; `note` > 4000 runes -> `400`; empty `title: ""` or > 500 runes -> `400`).
- If `title` updated, sets `source_meta.title_source = "user"`.
- Bumps `state_updated_at = now`.
- Returns `200 OK` `{ "article": Article }` or `404 Not Found`.

### 7.3 `POST /api/saved/{id}/refetch`
Re-fetches and re-extracts readable HTML for any saved article (`is_saved = 1`).
- Runs `ExtractFromURL` with a 15-second timeout.
- Updates `extracted_html`, `extracted_text`, `extraction_status`, `linked_urls`, `state_updated_at = now`, and merges `source_meta`:
  - Preserves `note` and `saved_via`.
  - Updates `site_name`, `domain`, `image_url`.
  - On `Status == "ok"`: deletes `source_meta.extraction_error`; if `feed_kind == "manual"` and `source_meta.title_source == "fallback"` and `extracted.Title != ""`, upgrades `title`, `author`, and sets `source_meta.title_source = "extracted"`. Re-enqueues `KindEmbed`.
  - On `Status != "ok"`: sets `source_meta.extraction_error = extracted.ErrorMessage`.
- Returns `200 OK` `{ "article": Article }` or `404 Not Found`.

### 7.4 `DELETE /api/saved/{id}`
Removes an item from Read-It-Later.
- If the article belongs to the `manual` feed: deletes the row from `articles` (FTS5 and embeddings cascade via triggers/FKs).
- If the article belongs to a subscribed RSS feed: sets `is_saved = 0`, `saved_at = NULL`, `state_updated_at = now` without deleting the feed article.
- Returns `204 No Content` or `404 Not Found`.

---

## 8. Frontend, PWA & Capture UX

### 8.1 Store Contracts & Saved Queue (`web/src/api/client.ts`, `web/src/state/readerStore.ts`)
Add API client methods & TypeScript contracts:
```ts
export interface SaveUrlInput {
  url: string
  title?: string
  note?: string
  content_html?: string
  saved_via?: 'web' | 'shortcut' | 'share' | 'bookmarklet' | 'api'
  wait?: boolean
}

export interface SaveUrlResult {
  article: Article
  created: boolean
  deduplicated: boolean
}

export interface UpdateSavedInput {
  title?: string
  note?: string
}

export interface CreateTokenResult {
  token: APIToken
  plaintext: string
}
```
Store methods on `ReaderStore`:
- `saveUrl(input: SaveUrlInput): Promise<SaveUrlResult>` — calls `POST /api/saved`, updates `articles` cache, prepends/updates item in `items` if `scope === 'saved'`, updates `sidebar.saved_count` / `saved_total`, refreshes offline sync in background.
- `updateSavedMeta(articleId: number, patch: UpdateSavedInput): Promise<Article>` — calls `PATCH /api/saved/{id}` and updates cached `articles` and `items`.
- `refetchSaved(articleId: number): Promise<Article>` — calls `POST /api/saved/{id}/refetch` and updates cached `articles` and `items`.
- `deleteSaved(articleId: number): Promise<void>` — calls `DELETE /api/saved/{id}`, removes item from `items` and `articles`, updates `sidebar.saved_count` / `saved_total`.

Default scope behavior in `readerStore.ts`:
- `defaultFilterForScope('saved')` returns `'unread'`.
- `selectScope(nextScope, nextScopeId)`: when `nextScope === 'saved'`, also sets `sort` to `'chrono'`; when leaving `'saved'` for `'all'` or `'topic'`, restores `sort` to `'ranked'` (leaving `'feed'` untouched or `'chrono'`).
- In `web/src/App.tsx:1295-1297` (mobile header read filter): change `store.scope === 'all' || store.scope === 'topic' || store.scope === 'feed'` to include `|| store.scope === 'saved'` so mobile and desktop both show `Unread | All` in Saved. Keep `Mark all as read` hidden on `saved`.

### 8.2 Save URL Bar (`web/src/components/SaveUrlBar.tsx`)
Rendered at the top of `<main>` when `store.scope === 'saved'`:
- Single-row form with URL input (`type="url"`, placeholder `"Paste a URL to read later..."`), optional toggle button `"+ Note"` revealing a short note input, and `"Save"` submit button (44px touch height on mobile, 34px on desktop).
- Inline status feedback: `"Saving & extracting..."` while pending, `"Saved"` or `"Already saved, moved to top"` on 201/200, clear error alert on invalid URL or server error.
- Disabled cleanly when `store.isOffline` with hint `"Connect to save new URLs"`.

### 8.3 Reader View Polish (`web/src/components/ExpandedArticle.tsx`)
- **Hide `"Feed view"` toggle when `content_html` is empty:** `const hasFeedContent = Boolean(article.content_html?.trim())`. Only render the `Feed view / Reader view` toggle when `canShowExtracted && hasFeedContent`.
- **Extraction failed/skipped banner:** When `article.is_saved && (article.extraction_status === 'failed' || article.extraction_status === 'skipped')`, render a calm callout above the body showing `article.extraction_error` (or fallback copy), an `"Open original"` link, and a `"Refetch readable copy"` button calling `onRefetch`.
- **Inline note:** When `article.is_saved`, render `article.note` if present plus an `"Add note"` / `"Edit note"` inline editor saving via `onUpdateNote`.
- **Manual bookmark actions:** When `article.feed_kind === 'manual'`, expose `"Refetch"` and `"Delete"` (with inline confirm calling `onDeleteSaved`) alongside `"Mark read"` (archive) / `"Mark unread"`.

### 8.4 QuickSwitcher URL Capture (`web/src/components/QuickSwitcher.tsx`)
- Accept optional `onSaveUrl?: (url: string) => void`.
- When `query.trim()` matches `^https?://\S+`, prepend a `{ kind: 'save_url', url }` entry labeled `"Save URL to Edition"` with the URL subtitle as index 0 so hitting `Enter` saves immediately and closes the modal.

### 8.5 PWA Share Target (`web/public/manifest.webmanifest` & `web/src/App.tsx`)
- Add to `web/public/manifest.webmanifest`:
  ```json
  "share_target": {
    "action": "/?share=1",
    "method": "GET",
    "params": {
      "title": "title",
      "text": "text",
      "url": "url"
    }
  }
  ```
- In `web/src/App.tsx` after auth resolves: if `searchParams.get('share') === '1'`, extract the first `https?://\S+` URL from `url` or fallback scan of `text`, immediately clear query params via `window.history.replaceState({}, '', window.location.pathname)`, call `store.saveUrl({ url, title, saved_via: 'share' })`, navigate to `Saved`, and display a status toast.

### 8.6 Settings Modal: Third Tab `"Capture"` (`web/src/components/SettingsModal.tsx`)
Add a dedicated third tab **`Capture`** cleanly across `SettingsModal.tsx`:
- Update `SettingsTab = 'ux' | 'prompts' | 'capture'` and add `TAB_CAPTURE_ID` / `PANEL_CAPTURE_ID`.
- Compute `visibleTabs` dynamically (`['ux']`, plus `'prompts'` when `onLoadPrompts` is passed, plus `'capture'` when `onLoadTokens` is passed); `showTabs = visibleTabs.length > 1`.
- Update `focusTab` and `handleTabArrow` to cycle across `visibleTabs` in order (wrapping modulo length).
- Use concise tab labels with `whitespace-nowrap`: **`Reading`**, **`Prompts`**, **`Capture`** so all 3 fit on one row at 466px mobile width without wrapping or overflowing.
- Contents of the **Capture** tab:
  1. **API Tokens:** list (`name`, `token_prefix...`, created/last-used), `"Revoke"` (`DELETE /api/settings/tokens/{id}`), and `"Create token"` form (`name` input + submit) displaying the one-time `plaintext` token in a copyable read-only box with `"Copy this token now. It will not be shown again."`.
  2. **iOS / iPadOS / iPhone Duo Apple Shortcut:** copyable endpoint `POST <window.location.origin>/api/saved`, copyable JSON body `{"url":"<Shortcut Input>","saved_via":"shortcut","wait":false}`, and 3-step Apple Shortcuts setup notes.
  3. **Browser Bookmarklet:** copyable/draggable `javascript:` link opening `<origin>/?share=1&url=<encoded>&title=<encoded>` (uses existing browser session cookie, zero CORS issues).

---

## 9. Implementation Waves & Ownership (For DeepSeek 4.1 Flash Subagents)

Each wave has disjoint owned paths, strict TDD (red tests first -> production code -> green), and size budgets:

| Wave | Scope | Owned Paths | Est. Prod LOC |
| --- | --- | --- | --- |
| **Wave 1** | Migration `005`, `ExtractFromURL`/`ExtractFromHTML` + `SanitizeHTML` `<figure>`/lazy-img fidelity, `HydrateArticle` error/timestamp persistence, `config.APIToken`, `TokenService`, Bearer auth in `AuthManager` | `internal/db/migrations/005_read_it_later.sql`, `internal/db/migrate_test.go`, `internal/feeds/extract.go`, `internal/feeds/extract_test.go`, `internal/feeds/hydrate.go`, `internal/feeds/hydrate_test.go`, `internal/feeds/sanitize.go`, `internal/feeds/sanitize_test.go`, `internal/model/model.go`, `internal/config/config.go`, `internal/config/config_test.go`, `internal/service/tokens.go`, `internal/service/tokens_test.go`, `internal/api/auth.go`, `internal/api/auth_test.go` | ~420 |
| **Wave 2** | `SavedService`, manual-feed isolation across every Go query/worker listed in Section 4, `handlers_saved.go`, `handlers_tokens.go`, `router.go`, `app.go`, plus updating existing Go tests listed in Section 10 | `internal/service/saved.go`, `internal/service/saved_test.go`, `internal/service/feeds.go`, `internal/service/feeds_test.go`, `internal/service/stream.go`, `internal/service/stream_test.go`, `internal/service/mutations.go`, `internal/service/mutations_test.go`, `internal/service/sync.go`, `internal/service/sync_test.go`, `internal/feeds/poller.go`, `internal/feeds/poller_test.go`, `internal/feeds/opml.go`, `internal/feeds/opml_test.go`, `internal/clustering/embed.go`, `internal/clustering/embed_test.go`, `internal/clustering/story.go`, `internal/clustering/story_test.go`, `internal/clustering/topics.go`, `internal/clustering/topics_test.go`, `internal/clustering/edition.go`, `internal/clustering/edition_test.go`, `internal/ranking/ranker.go`, `internal/ranking/ranker_test.go`, `internal/api/handlers_saved.go`, `internal/api/handlers_tokens.go`, `internal/api/handlers_saved_test.go`, `internal/api/handlers_test.go`, `internal/api/router.go`, `internal/app/app.go` | ~520 |
| **Wave 3** | Frontend types/client, `readerStore` Saved queue + sidebar count rules, `localStream.ts` offline parity, `SaveUrlBar`, `ExpandedArticle` reader/note/refetch/delete polish, `QuickSwitcher` URL save, PWA `share_target`, `SettingsModal` 3rd `Capture` tab, `App.tsx` wiring | `web/public/manifest.webmanifest`, `web/src/api/types.ts`, `web/src/api/client.ts`, `web/src/api/client.test.ts`, `web/src/state/readerStore.ts`, `web/src/state/readerStore.test.ts`, `web/src/lib/localStream.ts`, `web/src/lib/localStream.test.ts`, `web/src/components/SaveUrlBar.tsx`, `web/src/components/SaveUrlBar.test.tsx`, `web/src/components/ExpandedArticle.tsx`, `web/src/components/StreamList.test.tsx`, `web/src/components/QuickSwitcher.tsx`, `web/src/components/QuickSwitcher.test.tsx`, `web/src/components/SettingsModal.tsx`, `web/src/components/SettingsModal.test.tsx`, `web/src/App.tsx`, `web/src/App.test.tsx` | ~480 |
| **Wave 4** | Dedicated DeepSeek QA/test pass + 2-round read-only DeepSeek 4.1 flash code review + backstop review + full Go/Web gates + live Docker deploy + live Chrome verification (desktop 1280x900, tablet 820x1180, Duo 466x678) | Test files + review fixes | ~150 |

---

## 10. Required Test Matrix (For DeepSeek Implementers & Testers)

Every item below must have a concrete automated test using real SQLite + `httptest.Server` on Go and jsdom + fetch routes on Web.

### Existing tests intentionally updated by this spec
- `internal/db/migrate_test.go:221-269`: add `"005_read_it_later.sql"`, table `"api_tokens"`, and index `"idx_articles_saved_queue"`.
- `internal/service/feeds_test.go:533-540`: count `WHERE kind != 'manual'` (migration 005 seeds the manual system feed).
- `internal/feeds/opml_test.go:144,193` and `internal/api/handlers_test.go:193`: filter `WHERE kind != 'manual'` when counting subscribed feeds in OPML tests.
- `internal/service/stream_test.go:510-523`: rewrite saved-scope filter assertion so `scope="saved"&filter="unread"` excludes already-read saved items and `filter="all"` includes them.
- `web/src/lib/localStream.test.ts:173-179,240`: update Saved scope filter assertion to honor `unread` vs `all`, and update `saved_count` expectation to unread saved count.

### Security & Extraction (`internal/feeds`)
1. `ExtractFromURL` returns populated `ExtractedHTML` (preserving `<h1>`, `<p>`, `<figure>`, `<figcaption>`, `<blockquote>`, `<pre><code>`, `<a>`, `<img>`), `ExtractedText`, `Title`, `Author`, `SiteName`, `Domain`, `ImageURL`, `PublishedAt`.
2. Relative `img[src]`, lazy `img[data-src]`, and relative `a[href]` resolve against the final post-redirect URL.
3. Malicious HTML (`<script>`, `<iframe src=...>`, `onerror=`, `javascript:` href) is stripped from `ExtractedHTML`.
4. SSRF protection: saving `http://127.0.0.1/...`, `http://169.254.169.254/...`, or a public URL redirecting to `127.0.0.1` is refused at dial time (`Status: "failed"`, never connects to loopback/private IP when `allowPrivate=false`).
5. HTTP 403/404/500 and `application/pdf` responses return `Status: "failed"` / `"skipped"` with concise `ErrorMessage` and still persist the bookmark.
6. `ExtractFromHTML` handles both full HTML documents and bare article HTML fragments cleanly.

### Auth & Tokens (`internal/service/tokens_test.go`, `internal/api/auth_test.go`)
7. `POST /api/settings/tokens` returns `ed_...` plaintext once; `GET /api/settings/tokens` never exposes plaintext or hash; DB stores SHA-256 hash only.
8. With password auth enabled, `Authorization: Bearer <valid>` passes `RequireAuth`, updates `last_used_at` (throttled), and works on `POST /api/saved`.
9. With password auth enabled, an invalid Bearer token returns `401` even when a valid session cookie is also present; a revoked token immediately returns `401`.
10. With password auth enabled, `EDITION_API_TOKEN` authenticates with constant-time comparison.

### Saved Service & Manual Feed Isolation (`internal/service/saved_test.go` + subsystem tests)
11. `POST /api/saved` with a fresh URL creates an article in the `manual` feed with `is_saved = 1`, `is_read = 0`, `extracted_html` populated, `extracted_text` indexed in `articles_fts`, and returns `201`.
12. `POST /api/saved` with `wait: false` returns `201` immediately with `extraction_status = 'none'` and enqueues a `hydrate` job; running the worker populates `extracted_html`, `extracted_text`, clears `extraction_error`, and bumps `state_updated_at` (and on failed fetch persists `source_meta.extraction_error`).
13. `POST /api/saved` with `content_html` makes zero outbound HTTP requests and stores sanitized `extracted_html` + `extracted_text`.
14. Deduplication: saving a canonical match (ignoring `utm_*`, `#fragment`, trailing slash) of an existing RSS feed article marks that RSS article saved (without creating a duplicate in `manual`) and returns `200 { deduplicated: true }`; re-saving an already-saved manual URL updates `saved_at`, clears `is_read`, merges `note`, and returns `200 { deduplicated: true }`.
15. Concurrent duplicate `POST /api/saved` calls for the same URL produce exactly 1 row and zero 500 errors.
16. **Complete isolation checks (all mandatory):**
    - `Poller.pollDueFeeds` and `PollFeedNow` never poll the `manual` feed.
    - `FeedService.ListFeeds`, `GetHealth().FeedCount`, `GetSidebar().Feeds`, and OPML export never include the `manual` feed.
    - `FeedService.UpdateFeed` and `DeleteFeed` reject the `manual` feed with `ErrNotFound`.
    - `StreamService.GetStream(scope="all"|"topic"|"feed")` and `sidebar.AllUnread` never include `manual` feed articles.
    - `MutationService.MarkStreamRead` and `MarkStreamReadAll` across `all`, `topic`, and `feed` NEVER mark `manual` feed articles read.
    - `MutationService.SetArticleSaved(id, false)` deletes `manual` rows and only clears `is_saved` on subscribed RSS rows.
    - `ArticleEmbedder.EmbedBatch` embeds a `manual` feed article into `article_embeddings` WITHOUT enqueueing `story_cluster` or `topic_assign`.
    - `StoryClusterer.linkCandidates`, `TopicManager` (`topicLoadRecentArticles`, `BackfillTopic`, `PreviewTopic`), `EditionGenerator` (`HasNewArticlesSinceLatest`, unread counts, candidates), and `Ranker.loadTargets` all ignore `manual` feed articles.
    - `PreviousCoverage` DOES surface embedded `manual` feed articles as prior reading context.
17. `PATCH /api/saved/{id}` validates length limits (4000 runes note, 500 runes title), updates `note` and `title` without losing existing `source_meta` keys; `POST /api/saved/{id}/refetch` refreshes `extracted_html`, clears `extraction_error` on success, upgrades fallback titles (`title_source == "fallback"`), and keeps `note`; `DELETE /api/saved/{id}` deletes manual rows permanently and only unsaves subscribed RSS feed rows.
18. `GET /api/stream?scope=saved&filter=unread` returns unread saved items ordered `saved_at DESC`; `filter=all` includes read/archived saved items; `feed_title` displays `site_name`/`domain` instead of `"Saved URLs"`, and `image_url` falls back to `source_meta.image_url`.
19. `GET /api/sync` includes manually saved articles with `extracted_html` and `feed_kind = "manual"`, excludes manual articles from `recent_ids`, and delta sync picks up post-hydration updates via `state_updated_at`.

### Frontend & Offline Parity (`web/src/**/*.test.ts(x)`)
20. `Saved` scope defaults to `Unread` + `Chrono`, shows `Unread | All` on both desktop and mobile headers, switches cleanly to `All` to see archived saved items, and leaves `all_unread` untouched when reading manual bookmarks.
21. `SaveUrlBar` validates URL, submits `POST /api/saved`, prepends result, handles deduplicated response, and disables cleanly when offline.
22. `ExpandedArticle` renders `extracted_html`, hides `"Feed view"` toggle when `content_html` is empty, displays failed/skipped banner with `"Refetch readable copy"`, edits/saves personal notes, and confirms delete on manual bookmarks.
23. `QuickSwitcher` recognizes pasted `http(s)://` URLs and saves on Enter (`QuickSwitcher.test.tsx`).
24. Share-target query params (`/?share=1&url=...` and `/?share=1&text=Look+https://...`) trigger `saveUrl`, strip the URL query string, and navigate to `Saved`.
25. `SettingsModal` 3-tab navigation (`Reading`, `Prompts`, `Capture`) cycles with arrow keys, fits on 466px mobile without wrapping, lists/creates/copies/revokes API tokens, and renders the iOS Shortcut recipe and bookmarklet.
26. `localStream.ts` offline parity: filters `saved` by `unread`/`all`, sorts `saved` by `saved_at DESC`, excludes `feed_kind === 'manual'` from `all`, `topic`, and `all_unread`, and updates `saved_count` accurately on offline read/save mutations.

---

## 11. Open Design Choices for Jesse to Confirm

Before dispatching Wave 1, confirm these two defaults (or tell me if you want the alternate):
1. **Saved sidebar badge count:** Spec sets `saved_count` to **unread saved count** (your active reading queue, matching `All Unread` / Topics / Feeds), with `All` inside Saved showing archived items too. Alternate: keep `saved_count` as total saved (unread + archived).
2. **Duplicate URL from an RSS feed:** Spec flips `is_saved = 1` and `is_read = 0` on the existing RSS article so it lands in your Saved Unread queue (no duplicate copy). Alternate: leave `is_read` untouched if you already read it in the feed.
