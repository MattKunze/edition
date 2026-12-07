# Design Spec: Social Voices, Shared Links, and Bluesky (ATProto) Integration

**Date:** 2026-12-07  
**Status:** Proposed design (spec only; implementation deferred)  
**Scope:** First-class provider-agnostic Social Voices and Shared Links core in Edition, with **Bluesky / ATProto** as the first connector. Extensibility for Mastodon/ActivityPub, X, Threads, and link-sharing group chats is designed into the schema and interfaces now without building those connectors in v1.

---

## 1. Product Vision & Goals

When a story shows up in Edition (whether from your RSS feeds or shared by someone you follow), you want two things in one calm editorial view:

1. **Links from your social graph:** Capture outbound articles shared by people you follow on Bluesky, extract full readable text, deduplicate them cleanly against your RSS feeds and Read-It-Later queue, and rank them with a corroboration boost when multiple people you follow share the same link.
2. **NerdTicker / Techmeme-style "Voices" beneath the main story:** Show what people on Bluesky are saying about that link as concise, indented sub-items right beneath the story summary, putting people you follow at the top and collapsing bare link-drops into a compact avatar footer.
3. **Related social commentary on stories and topics (Phase 2):** Cluster substantive linkless Bluesky posts from people you follow onto matching stories and topics, so reactions and discussions appear in the same collapsible Voices tray without flooding `All Unread` or polluting neutral cluster overviews.

### Design Principles
- **Provider-agnostic core, Bluesky first:** All database tables, ranking hooks, API shapes, and UI components speak generic `platform`, `social_accounts`, and `social_posts`. Bluesky is the first connector implementing `SocialConnector`; Mastodon, X, Threads, and external collectors plug into the same tables and `POST /api/social/ingest` endpoint later with zero schema rewrite.
- **Zero browser, zero scraping, zero API fees for Bluesky:** Uses Bluesky's official free ATProto HTTP XRPC API (`3,000 requests / 5 minutes` per authenticated account, verified live on `bsky.social`) directly inside Edition's pure-Go `CGO_ENABLED=0` binary.
- **Calm reading first:** Social commentary never crowds out the headline or editorial summary. On desktop, up to 3 curated commentary voices appear in a subtle indented sub-block (NerdTicker/Techmeme style); on mobile and iPhone Duo (`466px`), voices default to a single collapsible 44px summary pill so 3-story density stays intact.
- **Zero noise in `articles`:** Raw short social posts live in `social_posts`, separate from `articles`. Only **extracted outbound web articles** enter `articles` (under the isolated system feed `edition://social-links` with `kind = 'social'`).

---

## 2. Architecture Overview

```mermaid
flowchart LR
  subgraph Connectors["Connectors (v1: Bluesky; future: Mastodon, X, Threads, external push)"]
    B1[Bluesky Poller: getTimeline and getFollows]
    B2[Bluesky Backlinks: searchPosts by canonical URL]
    F1[Future: Mastodon / RSSHub / Browser Extension]
  end

  subgraph Core["Edition Pure-Go Social Core"]
    ING[SocialService: normalize, dedup, mute filter]
    URL[CleanURL + dedup against RSS, Saved, social articles]
    PROM[Promote new URL -> edition://social-links article -> Hydrator, Embed, Cluster]
    RANK[Voice Ranker: follows first, strip bare link-drops and title echoes]
    SEM[Phase 2: Embed substantive linkless posts -> VectorIndex + djev reaction match]
  end

  subgraph UI["Edition UI (Desktop + iPhone Duo PWA)"]
    CARD[StoryCard: avatar count pill + indented Voices tray + Also on footer]
    STREAM[Social Links view + Front Page / Topic corroboration boost]
    MGR[Manage Feeds -> Social Sources + per-account Mute]
  end

  B1 --> ING
  F1 -->|POST /api/social/ingest| ING
  ING -->|Has outbound URL| URL
  URL --> PROM
  URL --> RANK
  B2 --> RANK
  ING -->|Linkless post, Phase 2| SEM
  SEM --> RANK
  PROM --> STREAM
  RANK --> CARD
  ING --> MGR
```

---

## 3. Data Model (Migration `008_social_voices_and_links.sql`)

Edition's initial schema (`internal/db/migrations/001_init.sql:19`) already permits `'social'` in `feeds_kind_check`:
```sql
CONSTRAINT feeds_kind_check CHECK (kind IN ('rss', 'atom', 'jsonfeed', 'social', 'whatsapp', 'manual'))
```
No table rebuild on `feeds` is needed. Migration `008` seeds one system container feed (mirroring `005_read_it_later.sql`'s `edition://saved-urls`) and adds six new provider-agnostic tables:

```sql
-- System container feed for outbound articles discovered via social posts.
-- Non-HTTP scheme avoids colliding with subscribed RSS feeds; paused=1 keeps
-- the RSS poller away from it.
INSERT OR IGNORE INTO feeds (kind, url, title, paused, poll_interval_sec)
VALUES ('social', 'edition://social-links', 'Social Links', 1, 86400);

-- Connected social accounts / collectors (e.g. Bluesky App Password, future Mastodon/push).
CREATE TABLE social_sources (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,                 -- 'bluesky' | 'mastodon' | 'x' | 'threads' | 'custom'
    account_id TEXT NOT NULL,               -- DID for Bluesky, acct/URL for Mastodon, etc.
    handle TEXT NOT NULL,                   -- e.g. 'jesse.bsky.social' or 'masnick.com'
    service_url TEXT NOT NULL DEFAULT '',   -- resolved PDS URL (e.g. 'https://bsky.social' or custom PDS)
    auth_mode TEXT NOT NULL DEFAULT 'app_password', -- 'app_password' | 'oauth' | 'push_only'
    credentials_enc BLOB,                   -- AES-256-GCM encrypted JSON (app password + refresh JWT)
    config_json TEXT NOT NULL DEFAULT '{}', -- voice_scope, include_reposts, include_replies, show_inline_desktop
    timeline_cursor TEXT NOT NULL DEFAULT '',
    last_post_at TEXT,                      -- newest post timestamp seen in getTimeline
    follows_synced_at TEXT,
    last_synced_at TEXT,
    last_error TEXT NOT NULL DEFAULT '',
    error_count INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    UNIQUE (platform, account_id)
);

-- Normalized social authors across all platforms (both followed and network-discovered).
CREATE TABLE social_accounts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    remote_id TEXT NOT NULL,                -- ATProto DID, Mastodon account ID, etc.
    handle TEXT NOT NULL,                   -- normalized lowercase handle
    display_name TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    profile_url TEXT NOT NULL DEFAULT '',
    is_followed INTEGER NOT NULL DEFAULT 0, -- 1 when present in an enabled source's follow graph
    muted INTEGER NOT NULL DEFAULT 0,       -- user muted inside Edition without unfollowing upstream
    affinity_bias REAL NOT NULL DEFAULT 0,  -- future per-author boost/dim weight
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    UNIQUE (platform, remote_id)
);

CREATE INDEX idx_social_accounts_followed ON social_accounts (platform, is_followed, muted);

-- Follow-graph membership per connected source (supports multi-source or clean disconnect).
CREATE TABLE social_follows (
    source_id INTEGER NOT NULL REFERENCES social_sources(id) ON DELETE CASCADE,
    account_id INTEGER NOT NULL REFERENCES social_accounts(id) ON DELETE CASCADE,
    synced_at TEXT NOT NULL,
    PRIMARY KEY (source_id, account_id)
);

-- Individual social posts ingested from timelines, backlink searches, or /api/social/ingest.
CREATE TABLE social_posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    platform TEXT NOT NULL,
    remote_id TEXT NOT NULL,                -- AT URI (at://did/app.bsky.feed.post/rkey) or platform post ID
    author_id INTEGER NOT NULL REFERENCES social_accounts(id) ON DELETE CASCADE,
    post_url TEXT NOT NULL,                 -- canonical web URL (https://bsky.app/profile/{handle}/post/{rkey})
    text TEXT NOT NULL DEFAULT '',
    quoted_text TEXT NOT NULL DEFAULT '',
    quoted_url TEXT NOT NULL DEFAULT '',
    quoted_author_handle TEXT NOT NULL DEFAULT '',
    reply_root_remote_id TEXT NOT NULL DEFAULT '',
    is_reply INTEGER NOT NULL DEFAULT 0,
    reposted_by_json TEXT NOT NULL DEFAULT '[]', -- followed handles who reposted this post
    like_count INTEGER NOT NULL DEFAULT 0,
    repost_count INTEGER NOT NULL DEFAULT 0,
    reply_count INTEGER NOT NULL DEFAULT 0,
    quote_count INTEGER NOT NULL DEFAULT 0,
    ingest_origin TEXT NOT NULL DEFAULT 'timeline', -- 'timeline' | 'backlink' | 'push'
    posted_at TEXT NOT NULL,
    fetched_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    UNIQUE (platform, remote_id)
);

CREATE INDEX idx_social_posts_posted ON social_posts (posted_at DESC, id DESC);
CREATE INDEX idx_social_posts_author ON social_posts (author_id, posted_at DESC);

-- Attaches a social post to an Edition article and/or story cluster.
-- match_kind separates deterministic link matches from Phase 2 semantic reaction matches.
-- Partial unique indexes avoid SQLite's NULL != NULL trap on nullable foreign keys.
CREATE TABLE social_post_attachments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    social_post_id INTEGER NOT NULL REFERENCES social_posts(id) ON DELETE CASCADE,
    article_id INTEGER REFERENCES articles(id) ON DELETE CASCADE,
    cluster_id INTEGER REFERENCES story_clusters(id) ON DELETE CASCADE,
    canonical_url TEXT NOT NULL DEFAULT '',
    match_kind TEXT NOT NULL
        CONSTRAINT spa_match_kind_check CHECK (match_kind IN ('link', 'quote_link', 'semantic')),
    confidence REAL NOT NULL DEFAULT 1.0,
    is_substantive INTEGER NOT NULL DEFAULT 1, -- 0 for bare link-drops or headline echoes
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    CONSTRAINT spa_target_check CHECK (article_id IS NOT NULL OR cluster_id IS NOT NULL)
);

CREATE UNIQUE INDEX idx_spa_post_article ON social_post_attachments (social_post_id, article_id) WHERE article_id IS NOT NULL;
CREATE UNIQUE INDEX idx_spa_post_cluster ON social_post_attachments (social_post_id, cluster_id) WHERE cluster_id IS NOT NULL;
CREATE INDEX idx_spa_article ON social_post_attachments (article_id, is_substantive DESC);
CREATE INDEX idx_spa_cluster ON social_post_attachments (cluster_id, is_substantive DESC);
CREATE INDEX idx_spa_url ON social_post_attachments (canonical_url);

-- Cache table for NerdTicker-style URL backlink lookups (searchPosts by URL).
CREATE TABLE social_backlink_cache (
    platform TEXT NOT NULL,
    canonical_url TEXT NOT NULL,
    hits_total INTEGER NOT NULL DEFAULT 0,
    fetched_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (platform, canonical_url)
);

CREATE INDEX idx_social_backlink_expires ON social_backlink_cache (expires_at);

-- Phase 2: embeddings and topic assignments for linkless social posts.
-- Kept separate from article_embeddings so social chatter never skews RSS k-means discovery.
CREATE TABLE social_post_embeddings (
    social_post_id INTEGER NOT NULL REFERENCES social_posts(id) ON DELETE CASCADE,
    model TEXT NOT NULL,
    dims INTEGER NOT NULL,
    vector BLOB NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    PRIMARY KEY (social_post_id, model)
);

CREATE TABLE social_post_topics (
    social_post_id INTEGER NOT NULL REFERENCES social_posts(id) ON DELETE CASCADE,
    topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    confidence REAL NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    PRIMARY KEY (social_post_id, topic_id)
);
```

### System Feed Isolation Rules (`kind = 'social'` vs `kind = 'manual'`)
Today Edition filters out `kind = 'manual'` (`edition://saved-urls`) across clustering, streams, feeds, and OPML. For `kind = 'social'` (`edition://social-links`):
- **Keep included automatically (no SQL changes needed):** `internal/clustering/story.go`, `topics.go`, `edition.go`, `embed.go`, `internal/ranking/ranker.go`, `internal/service/stream.go` (`all` and `topic` scopes), `internal/service/mutations.go`, and `internal/service/sync.go`. Outbound web articles discovered through your follows cluster with RSS coverage, show up in Topics and Front Page editions, and get read/saved/dimmed like any other article.
- **Exclude from RSS feed management (add `'social'` beside `'manual'` in 4 places):**
  - `internal/feeds/poller.go` (`:85, 165, 261`): never HTTP-poll `edition://social-links` as an RSS feed.
  - `internal/feeds/opml.go` (`:136, 178`): omit `kind = 'social'` from OPML export and resubscribe lookups.
  - `internal/service/feeds.go` (`:84, 150, 228, 335, 392`): keep `edition://social-links` out of the RSS Manage Feeds list and `health.feed_count`.
  - `internal/service/stream.go` (`:91`): keep `edition://social-links` out of the sidebar's `Feeds` list; instead display `source_meta.site_name` / `domain` in `feedTitleColumn` (`:468`) just like `kind = 'manual'` (`CASE WHEN f.kind IN ('manual', 'social') ...`) so cards show the real publisher name (e.g., `New Republic`, `Techdirt`) rather than `Social Links`.

---

## 4. Provider-Agnostic Connector Architecture (Future Multi-Platform Ready)

We build **only Bluesky** in v1, while defining two clean seams so other platforms drop in without touching Edition's database, ranking, or `StoryCard` UI.

### Go `SocialConnector` Interface (`internal/social/connector.go`)

```go
type Capabilities struct {
    HasTimeline  bool // Can poll a reverse-chronological Following feed
    HasFollows   bool // Can sync the user's followed-account IDs
    HasBacklinks bool // Can search platform-wide posts linking to a canonical URL
}

type NormalizedPost struct {
    Platform           string
    RemoteID           string
    PostURL            string
    Author             NormalizedAccount
    Text               string
    QuotedText         string
    QuotedURL          string
    QuotedAuthorHandle string
    ReplyRootRemoteID  string
    IsReply            bool
    RepostedBy         []string
    OutboundURLs       []ExtractedLink // URL + optional card title/description/image
    LikeCount          int
    RepostCount        int
    ReplyCount         int
    QuoteCount         int
    PostedAt           time.Time
}

type SocialConnector interface {
    Platform() string
    Capabilities() Capabilities
    SyncFollows(ctx context.Context, src SourceConfig) ([]NormalizedAccount, error)
    PollTimeline(ctx context.Context, src SourceConfig, cursor string, since *time.Time) (TimelinePage, error)
    SearchBacklinks(ctx context.Context, src SourceConfig, canonicalURL string, limit int) (BacklinkResult, error)
}
```

### Universal Push Endpoint (`POST /api/social/ingest`)
Protected by `RequireAuth` (accepts Bearer API tokens minted via RFC 8628 `/device` or Settings -> Capture). Accepts a batch of `NormalizedPost` payloads, runs the exact same URL cleaning, article deduplication, attachment, and voice-ranking pipeline as the built-in Bluesky poller.

### How Future Social Platforms Map (Not Built Today)

| Platform | Timeline & Shared Links | Follow Graph (`is_followed`) | NerdTicker Backlinks (`searchPosts` equivalent) | Ingestion Path |
|---|---|---|---|---|
| **Bluesky / ATProto (v1)** | `app.bsky.feed.getTimeline` (free, 3k req/5m) | `app.bsky.graph.getFollows` | `app.bsky.feed.searchPosts?url=...&sort=top` (free, 3k req/5m) | Built-in pure-Go `SocialConnector` |
| **Mastodon / ActivityPub (future)** | `GET /api/v1/timelines/home` (OAuth, free) | `GET /api/v1/accounts/:id/following` | Instance `GET /api/v2/search?q=<url>&type=statuses` (local + federated index) | Built-in pure-Go `SocialConnector` |
| **X / Twitter (future)** | RSSHub `/twitter/home_latest` (`$0/mo`), `twitterapi.io`, or Chrome extension | Extension or `GET /twitter/user/followings` | Optional via `twitterapi.io` `advanced_search` or extension | External collector -> `POST /api/social/ingest` |
| **Threads (future)** | Pure-Go HTTP SSR (`threads.com/@user` `<script data-sjs>`) or Chrome extension | Meta `following.json` import or extension | None officially; follows-only via timeline/profiles | Pure-Go poller or extension -> `POST /api/social/ingest` |
| **WhatsApp / Slack link feeds (future)** | Group/channel URL stream | Group member list | None | External bridge -> `POST /api/social/ingest` |

Every platform writes into `social_accounts`, `social_posts`, and `social_post_attachments`, so a single `StoryCard` can naturally display **Bluesky + Mastodon + X** voices side by side with a tiny platform glyph next to each handle.

---

## 5. Bluesky (ATProto) Connector Details (`internal/social/bluesky.go`)

### 5.1 Authentication & Custom PDS Resolution
- **v1 auth:** User enters their Bluesky handle (e.g., `jesse.bsky.social` or custom domain `masnick.com`) and a revocable **Bluesky App Password** (created at `bsky.app/settings/app-passwords`).
- **DID & PDS resolution:** Resolve handle -> DID via `com.atproto.identity.resolveHandle` (fallback DNS/HTTPS `.well-known/atproto-did`), then resolve DID document (`https://plc.directory/{did}` for `did:plc`, `https://{host}/.well-known/did.json` for `did:web`) to find the user's `AtprotoPersonalDataServer` endpoint (defaulting to `https://bsky.social`). This ensures self-hosted PDS accounts work natively.
- **Session lifecycle:** Authenticate with `POST {pds}/xrpc/com.atproto.server.createSession`, store `{app_password, access_jwt, refresh_jwt, did}` encrypted via AES-256-GCM using a dedicated persistent 32-byte key stored in `app_settings` under key `'social_credentials_key'` (generated once via `crypto/rand` + `INSERT OR IGNORE`, independent of `EDITION_SESSION_SECRET` and always available even when `EDITION_AUTH_DISABLED=true`). Refresh proactively via `com.atproto.server.refreshSession` on expiry or `401 ExpiredToken`, re-creating a session via stored App Password only if refresh fails.
- **OAuth upgrade path (v2):** `auth_mode = 'oauth'` column is reserved so ATProto DPoP OAuth can replace App Passwords later with no schema change.

### 5.2 Polling `app.bsky.feed.getTimeline` & `app.bsky.graph.getFollows`
- **Timeline poll (`social_timeline_poll` job, every 10 minutes by default):**
  - Calls `GET {pds}/xrpc/app.bsky.feed.getTimeline?limit=100`, paginating backward until reaching `last_post_at` (or max 5 pages / 500 posts per cycle, 24h lookback on initial connect).
  - **Repost collapsing:** When `feed[].reason.$type === "app.bsky.feed.defs#reasonRepost"`, store the underlying original post once (keyed by original post's AT URI) and append the reposter's handle to `reposted_by_json`. This prevents 8 follows reposting the same link from creating 8 duplicate voice rows.
  - **Reply handling:** Configurable (`include_replies`, default `false` for bare replies to unfollowed accounts; self-threads where author replies to themselves and replies to followed root posts are preserved).
  - **Outbound link extraction (zero URL shortener hops):**
    1. `post.embed.external.uri` when `embed.$type === "app.bsky.embed.external#view"` (plus card `title`, `description`, `thumb`).
    2. `post.embed.media.external.uri` when `embed.$type === "app.bsky.embed.recordWithMedia#view"`.
    3. `post.record.facets[].features[]` where `$type === "app.bsky.richtext.facet#link"`.
    4. Quoted record embeds (`app.bsky.embed.record#view` / `recordWithMedia#view`) whose embedded post contains an external link card or link facet (`match_kind = 'quote_link'`).
    5. Ignore self-referential Bluesky links (`bsky.app`, `bsky.social`, `cdn.bsky.app`) and non-HTTP schemes.
- **Follow graph sync (`social_follows_sync` job, every 12 hours + on connect):**
  - Calls `GET {pds}/xrpc/app.bsky.graph.getFollows?actor={did}&limit=100` across cursors, upserts `social_accounts` and `social_follows`, and refreshes `social_accounts.is_followed` transactionally.

### 5.3 NerdTicker-Style Link Backlinks (`app.bsky.feed.searchPosts`)
- **Verified lexicon contract (`packages/api/lexicons/app/bsky/feed/searchPosts.json`):**
  - Authenticated endpoint `GET {pds}/xrpc/app.bsky.feed.searchPosts` (`3,000 req / 5 min`).
  - Accepts `q` (required), `url` (filters posts with facet links or embeds pointing to this URL with server-side URL normalization), `sort=top`, `limit=25`. Returns `{ posts, hitsTotal, cursor }`.
  - **Required pre-implementation live smoke check:** Because unauthenticated `public.api.bsky.app` returns `403` on `searchPosts`, Wave 1 will begin with one live authenticated smoke check against `bsky.social` confirming the exact `q` + `url` query shape (`q=<canonical_url>` vs `q=*&url=<canonical_url>`) and verifying UTM/redirect normalization behavior before locking the query builder.
- **When backlinks are fetched (bounded, cached, never hammers Bluesky):**
  1. **Background enrichment (`social_backlink_fetch` job):** Automatically enqueued for new multi-source `StoryCluster`s and Front Page edition stories (max 15 URL lookups per 5-minute tick, skipping anything still fresh in `social_backlink_cache`).
  2. **On-demand lookup (`GET /api/stories/{kind}/{id}/voices?refresh=1`):** When a user opens a story or taps "Check Bluesky voices" and cache is stale/missing (`TTL = 45 minutes` for stories <72h old, `24 hours` for older stories), fetches up to 3 canonical URLs in the cluster (primary article + top distinct sources), merges results, deduplicates by AT URI, and caches `hits_total`.
  3. **Respects user scope:** When `voice_scope === 'follows_only'`, Edition skips network-wide `searchPosts` calls completely and serves voices exclusively from your local `getTimeline` + `social_follows` index!

---

## 6. Commentary Filtering, Deduplication & Ranking

### 6.1 URL Deduplication & Article Promotion
When a followed account shares an outbound link:
1. Run `feeds.CleanURL` (strips UTM/tracking params, normalizes host/scheme) and SSRF validation (`feeds.NewSafeHTTPClient` rules).
2. Look up existing articles by `canonical_url` across **all feeds** (preferring subscribed RSS feeds over `edition://social-links` and `edition://saved-urls`, mirroring `SavedService`'s preference order in `internal/service/saved.go:267`).
3. **If the article already exists (e.g. from Techmeme, Ars Technica, or Techdirt RSS):** Attach the `social_post` directly to that `article_id` and its `cluster_id` (if clustered) via `social_post_attachments`. Zero duplicate articles, zero redundant extraction!
4. **If the URL is new:** Insert one `articles` row into `edition://social-links` (`kind = 'social'`, storing Bluesky link-card `title`, `description`, `thumb`, `domain`, and `site_name` inside `source_meta` so it renders cleanly immediately), enqueue Edition's existing `hydrate_article` -> `embed_article` -> `cluster_story` -> `assign_topics` pipeline, and attach the `social_post`.

### 6.2 Substantive Commentary Filter (Deterministic Go, Zero LLM Cost)
To avoid NerdTicker's occasional publisher-deck echo (e.g., an outlet account just repeating its own subheadline) and bare URL shares, `classifyVoice(post, articleTitle, articleSnippet)` computes `is_substantive`:
- Strip all URLs, `#hashtags` at the end, and `"via @handle"` suffixes from `post.text`.
- Mark `is_substantive = 0` (demote to the `"Also on Bluesky"` avatar bar) if:
  - Remaining text is shorter than **24 runes**, OR
  - Author is muted (`social_accounts.muted = 1`, hidden completely), OR
  - Normalized text has **>= 80% token overlap** with `articleTitle` or `articleSnippet` (catches automated publisher RSS-to-Bluesky cross-posters and copy-pasted headlines), OR
  - Text is pure emoji/punctuation.
- Otherwise mark `is_substantive = 1`.

### 6.3 Voice Display Ranking (Per Story / Article)
For any `StoryCluster`, Edition loads voices by unioning `social_post_attachments` matching `spa.cluster_id = ?` **or** `spa.article_id IN (SELECT article_id FROM story_cluster_articles WHERE cluster_id = ?)` (deduplicated by `social_post_id`), so voices attached while an article was standalone automatically surface the moment it joins a cluster. For any standalone `Article`, Edition loads attachments matching `spa.article_id = ?`. Edition then selects voices as:
1. **Inline Voices (top 3 shown by default, expandable to all):**
   - **Tier 1 (always first):** Substantive posts (`is_substantive = 1`) from **followed accounts** (`is_followed = 1`), ordered by `(reposted_by_follows_count * 2 + log1p(like_count + 2*quote_count))` then `posted_at DESC`.
   - **Tier 2 (only when `voice_scope === 'follows_and_network'`):** Substantive posts from non-followed Bluesky accounts, ordered by `like_count + 2*quote_count + repost_count` (requiring `like_count >= 2` or `quote_count >= 1` or `reply_count >= 2` to filter zero-signal spam).
   - Cap at **1 post per author per story** (keeping their best/root post).
2. **"Also on Bluesky" Compact Footer:**
   - All remaining posts (non-substantive link-shares, publisher echoes, reposters, and voices beyond the first 3), ordered followed-first then engagement, returned as `{ avatar_url, handle, display_name, post_url, is_followed }` plus `total_voices = max(local_unique_authors, cached_hits_total)`.

### 6.4 Story Corroboration Boost (`internal/ranking/ranker.go`)
Extend `Ranker.ComputeRankScore` (`internal/ranking/ranker.go:45-49`) with a bounded logarithmic boost strictly from **followed** sharers (never letting viral network spam hijack your personal attention firewall):
```go
const rankSocialCorroborationCoef = 0.25

// Added term inside ComputeRankScore:
+ rankSocialCorroborationCoef * math.Log1p(float64(followedVoiceCount))
```
- 0 followed sharers -> `+0.00`
- 1 followed sharer -> `+0.17`
- 3 followed sharers -> `+0.35` (comparable to 2–3 RSS outlets covering the same story)
- 10 followed sharers -> `+0.60` (capped naturally by `ln`)

---

## 7. Phase 2: Clustering Linkless Social Posts onto Stories & Topics

Once Phase 1 (Following links + NerdTicker link-based Voices) is solid, Phase 2 extends the exact same Voices tray to **linkless posts from people you follow** (e.g., someone commenting on a breaking Nvidia/FTC story without pasting a link):

1. **Noise pre-filter (before any embedding call):**
   - Only consider posts where `author.is_followed = 1` and `author.muted = 0`.
   - Skip bare replies to unfollowed users (`is_reply = 1` without a followed root).
   - Require `len(cleanedText + quotedText) >= 50 runes` (drops `"lol"`, `"this!"`, `"good morning"`).
2. **Embedding (`social_embed_post` job):**
   - Embed `"Author: {display_name}\nPost: {text}\nQuoted: {quoted_text}"` with `emb-qwen3` into `social_post_embeddings` (kept separate from `article_embeddings` so social posts never distort RSS k-means topic discovery).
3. **Story attachment (`social_cluster_post` job):**
   - Search `VectorIndex` for active `StoryCluster` centroids and recent articles within `±72 hours` (cosine similarity floor `>= 0.62`, top 5 candidates; slightly looser recall than article-to-article `0.72` because social reactions use informal phrasing).
   - Confirm top candidates with LunaRoute's `djev` decider using a dedicated customizable prompt (`PromptSocialStoryMatch`, editable in Settings -> Prompts!):
     > *"Given a news story headline/summary and a short social media post, return true if the post is directly discussing, reacting to, or adding context to this specific story."* (threshold `0.72`).
   - Confirmed matches insert into `social_post_attachments` with `match_kind = 'semantic'` and appear in the story's Voices sub-block with a subtle `"Discussing"` badge (distinguishing them cleanly from direct link shares).
4. **Topic attachment:**
   - Match surviving linkless posts against active topics via `TopicManager`'s existing `djev` flow into `social_post_topics` (never letting social posts rewrite RSS topic centroids or overwrite Front Page summaries unless opted in).
5. **Optional Social Discussion Clusters (stretch):**
   - If `>= 3` distinct followed accounts post semantically similar linkless takes within 24h that do not match any RSS story, surface a lightweight `"Discussion on Bluesky"` card inside the matching Topic stream.

---

## 8. HTTP API Contracts & Security

### Session-Only Management Endpoints (`RequireSession` -> `403` for Bearer tokens)
- `GET /api/social/sources`: lists connected sources (handle, platform, `service_url`, `config`, `enabled`, `follows_count`, `last_synced_at`, `last_error`, and **never** returns `credentials_enc` or App Password!).
- `POST /api/social/sources/bluesky`: `{ handle, app_password, voice_scope?, include_reposts?, include_replies? }` -> validates credentials via live `createSession`, resolves PDS, encrypts credentials at rest, triggers initial `SyncFollows` + `PollTimeline`, returns source summary (`201`).
- `PATCH /api/social/sources/{id}`: updates `enabled` or `config` (`voice_scope`, `include_reposts`, `include_replies`).
- `DELETE /api/social/sources/{id}`: disconnects source, wipes encrypted credentials and `social_follows` (preserves already-imported/saved articles just like non-destructive unsubscribe!).
- `POST /api/social/sources/{id}/sync`: triggers immediate manual timeline + follow sync (`202`).
- `POST /api/social/accounts/{id}/mute`: `{ muted: true | false }` -> hides/unhides an account's voices and link promotions inside Edition without unfollowing upstream.

### Reader & Ingest Endpoints (`RequireAuth` -> session cookie OR Bearer token)
- `GET /api/stream?scope=social&filter=unread|all&sort=ranked|chrono`: dedicated **Social Links** stream of articles shared by your follows (reuses existing cursor pagination and `StreamItem` shape).
- `GET /api/stories/{kind}/{id}/voices?refresh=0|1`: returns full ranked voices payload for a story cluster or article (`{ total_voices, followed_count, inline_voices: SocialVoice[], also_voices: SocialVoiceRef[], fetched_at }`), optionally triggering a fresh `searchPosts` backlink check.
- `StreamItem` enrichment (`internal/model/model.go`): add optional `Voices *StoryVoicesSummary` (`json:"voices,omitempty"`) populated in batch by `StreamService` (1 SQL query per stream page, zero N+1!) carrying `{ total_voices, followed_count, inline_voices (max 3), also_voices (max 6) }`, plus included in `/api/sync` snapshots so voices render offline in IndexedDB!
- `POST /api/social/ingest`: provider-agnostic batch ingest endpoint (`<= 100` posts per request) for future Mastodon/X/Threads/WhatsApp collectors.

### Security & Privacy Hygiene
- **Encrypted credentials at rest:** App Passwords and refresh JWTs encrypted with AES-256-GCM; redacted from all logs and errors.
- **No XSS:** Social post text and display names are rendered as React text nodes (never `dangerouslySetInnerHTML`); all `post_url`, `profile_url`, and `avatar_url` values validated via `safeExternalUrl` (`http:`/`https:` only).
- **Service Worker (`web/public/sw.js`):** Exclude `/api/social/sources` from `API_CACHE`, bump `API_CACHE` to `edition-api-v4`, and add `'edition-api-v4'` alongside legacy caches in `web/src/lib/syncClient.ts` `clearRuntimeCaches()` (same hygiene rule as `/api/settings/`).
- **Schema test registries:** Add all 8 new SQLite-only tables (`social_sources`, `social_accounts`, `social_follows`, `social_posts`, `social_post_attachments`, `social_backlink_cache`, `social_post_embeddings`, `social_post_topics`) to `internal/db/migrate_test.go` and `cmd/pg2sqlite/main_test.go` (`derivedSQLiteTables`).

---

## 9. UI & UX Design (Desktop, Dark Mode & iPhone Duo `466px`)

### 9.1 Indented NerdTicker-Style Voices Sub-Block on `StoryCard`
Rendered directly beneath the story summary (and above or alongside collapsed sources), using 100% semantic light/dark CSS tokens (`border-cobalt/40`, `bg-surface/50`, `text-ink`, `text-prose`, `text-cobalt`, `text-muted`, `border-border`):

1. **Top Meta Pill (always visible when `total_voices > 0`):**
   - Stacked 18px circular avatars (up to 3, `ring-2 ring-canvas`) + crisp count label:
     - `"3 from follows · 37 voices"` (when both follows and network voices exist)
     - `"4 voices"` (when follows-only)
2. **Indented Voices Tray (`border-l-2 border-cobalt/40 bg-surface/50 rounded-r-lg px-3 py-2.5`):**
   - **Desktop default (configurable):** Expanded with up to **3 inline voice rows**:
     - `[20px avatar] Display Name` (`font-semibold text-ink`) + `@handle` (`text-cobalt`) + subtle `"Following"` dot or `"Discussing"` badge (Phase 2) + `: "commentary text..."` (`text-prose`, clamped to 2 lines with hover/tap link to the Bluesky post) + quiet hover/overflow `"Mute"` action.
   - **Footer line (when remaining voices > 0):**
     - `Also on Bluesky:` `[up to 5 overlapping 18px avatars]` `@handle1 · @handle2 · @handle3 +N more` + `"All N voices"` toggle button expanding the full list inline.
   - **Mobile & iPhone Duo (`466px`) default:**
     - Collapsed to a single 44px-tall tap bar (`[avatars] 3 from follows · 37 voices ▾`) so compact 3-story density and zero-horizontal-overflow guarantees stay completely intact; tapping expands the exact same indented tray smoothly.
   - **Reading UX preference (`web/src/lib/uxSettings.ts`):** Add `collapseVoices: 'mobile' | 'always' | 'never'` (default `'mobile'`, matching `collapseSources` right beside it in **Settings -> Reading**!).

### 9.2 Where Social Sources Live (Without Crowding Settings Tabs!)
Settings already holds 5 tabs (`Reading | Prompts | Capture | Account | Releases`), which fit snugly at `375px` and `466px`. Instead of squeezing a 6th tab into Settings:
- Place **Social Sources** cleanly inside **Manage Feeds** (a segmented switcher in the Manage Feeds header: `RSS Feeds` | `Social`), where all content ingestion sources already live!
- Inside the **Social** pane:
  - **Connect Bluesky** card: Handle input (`e.g. jesse.bsky.social`), App Password input (with link to `bsky.app/settings/app-passwords`), **Voice scope** selector (`People I follow + top Bluesky voices` vs `People I follow only`), repost/reply toggles, `Connect` / `Sync now` / `Disconnect` buttons, and live status (`Connected · 412 follows · synced 4m ago`).
  - **Muted social accounts** list with one-tap `Unmute`.
  - Future platform slots (Mastodon, X, Threads) naturally appear as additional cards in this same pane when built later.
- In the **Sidebar** (and mobile Library sheet): when at least one social source is connected, add a **Social Links** row right under **Saved** (with unread count badge) opening `scope = 'social'`.

---

## 10. Phased Delivery Plan & Size Budgets

### Phase 1: Bluesky Following Links + NerdTicker Voices (~2,000 to 2,600 prod LOC)
- **Wave 1A (DB, Encryption & Models, ~350 LOC):** Migration `008_social_voices_and_links.sql`, `internal/db/migrate_test.go` + `cmd/pg2sqlite/main_test.go` updates, `kind = 'social'` isolation in `poller.go`/`opml.go`/`feeds.go`/`stream.go`, AES-256-GCM credential cipher helper, model structs.
- **Wave 1B (ATProto Client & Live Smoke Test, ~500 LOC):** Pure-Go `internal/social/bluesky.go` (DID/PDS resolution, `createSession`/`refreshSession`, `getTimeline`, `getFollows`, `searchPosts?url=`, outbound link extractor, repost collapser) + live smoke verification of `searchPosts` query syntax + stub-server unit tests.
- **Wave 1C (SocialService, Voice Ranker, Corroboration Boost & HTTP API, ~650 LOC):** `internal/service/social.go`, deterministic `classifyVoice` commentary filter, `Ranker` followed-sharer boost, background jobs (`social_timeline_poll`, `social_follows_sync`, `social_backlink_fetch`), `StreamService` batch voice hydration, `/api/social/*` handlers, `RequireSession` wiring, `/api/sync` support.
- **Wave 1D (Frontend Voices Tray, Social Stream & Manage Feeds -> Social, ~700 LOC):** `StoryVoicesPanel.tsx` (light + dark + 466px Duo collapsible pill), `StoryCard` + `FrontPage` + `ExpandedArticle` wiring, `SocialSourcesPanel` in `FeedManagerModal`, Sidebar `Social Links` scope, `SettingsModal` `collapseVoices` preference, `sw.js` exclusion.

### Phase 2: Linkless Social Reactions Clustered onto Stories & Topics (~1,000 to 1,400 prod LOC)
- **Wave 2A (Social Embeddings & Story/Topic Matcher, ~700 LOC):** Noise pre-filter, `social_post_embeddings`, `VectorIndex` query integration, `PromptSocialStoryMatch` customizable prompt, `djev` confirmation worker, `social_post_topics` assignment.
- **Wave 2B (UI Provenance Badges & Optional Discussion Cards, ~350 LOC):** `"Discussing"` badge on semantic voices in `StoryVoicesPanel`, topic-level social discussion cards when `>= 3` followed accounts converge without a link, Settings -> Prompts entry for `social_story_match`.

---

## 11. Testing Matrix

1. **Migration 008 safety:** Verified on empty and pre-populated SQLite DBs (`migrate_test.go`), confirming `edition://social-links` is seeded once, excluded from RSS `Poller`/`OPML`/`Manage Feeds`/`feed_count`, and included in clustering/ranking/streams.
2. **Credential encryption:** App Password + JWT round-trip via AES-256-GCM; verify raw secret bytes never appear in SQLite text columns, `GET /api/social/sources`, or logs.
3. **ATProto link extraction & repost collapsing:** Real JSON fixtures covering `embed.external`, `embed.recordWithMedia`, `richtext.facet#link`, quoted post links, self-link filtering (`bsky.app`), and 5 follows reposting the same post collapsing to 1 row with 5 `reposted_by` handles.
4. **URL dedup & promotion:** Followed account shares a URL already in an RSS feed -> attaches voice to existing RSS article without creating a duplicate; shares a brand-new URL -> creates `edition://social-links` article, extracts publisher name in `source_meta`, enqueues hydration/embedding.
5. **Commentary filter & voice ranking:** Bare link-drops and publisher title echoes get `is_substantive = 0` and drop to `Also on Bluesky`; followed accounts always outrank viral non-followed accounts; muted accounts disappear completely; `follows_only` scope skips `searchPosts` completely.
6. **Privilege separation & offline hygiene:** Bearer token returns `403` on `/api/social/sources*` and `/api/social/accounts/*/mute`, returns `200` on `POST /api/social/ingest` and `GET /api/stream?scope=social`; `sw.js` never caches `/api/social/sources`.
7. **Frontend visual & a11y checks:** `StoryVoicesPanel` renders cleanly in both Light and Dark mode (`darkModeAudit.test.ts` green), collapses to a single 44px pill at `466px` iPhone Duo with `overflowX: 0`, expands inline on click, and passes `safeExternalUrl` validation on all links/avatars.
8. **Live ATProto verification:** Authenticated smoke test against `bsky.social` confirming `createSession`, `getTimeline`, `getFollows`, and exact `searchPosts` (`q` + `url`) matching against a real canonical article URL.
