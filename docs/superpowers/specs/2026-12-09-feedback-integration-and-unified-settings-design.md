# Explicit Feedback Integration, First-Class Social Link Feeds, and Unified Settings

**Date:** 2026-12-09
**Repos:** `obra/edition` (`/home/jesse/git/new-feed-reader`) and `obra/feedback` (`/home/jesse/git/feedback`)
**Status:** Ready for partner approval (builder-checked)

## Intent and Why

Today connecting **Feedback** (our standalone browser-capture daemon for X, Threads, and LinkedIn) to **Edition** requires pasting individual JSON Feed URLs one by one (currently 9 separate sources across X, Threads, and LinkedIn), re-pasting whenever a new Feedback search or profile is added, and manually deciding `Treat authors as people I follow` on each URL. Inside Edition, all outbound links shared on social platforms land in a single hidden `Social Links` bucket rather than first-class feeds per platform, and feed/social management is split from app settings across two separate modals (`Manage feeds` and `Settings`) and two separate sidebar buttons.

This design solves all three problems together:

1. **One-step Feedback connection:** Paste a single Feedback link (base URL + feed token, or any Feedback feed/OPML URL) in Edition. Edition auto-discovers every enabled Feedback source (including future searches, profiles, replies, and comments) and keeps syncing automatically.
2. **Platform-wide social commentary and first-class link feeds:** Every captured social post powers commentary across Edition's articles and story clusters (via shared URLs and semantic topic clustering), and every shared web link promotes into a first-class readable feed per platform (`X Links`, `Threads Links`, `LinkedIn Links`, `Bluesky Links`) in the sidebar.
3. **Unified Settings workspace:** Merge `Manage feeds` (`Feeds` and `Social`) into `Settings` so Edition has one settings dialog and one `Settings` button in the sidebar footer.

## Goals, Non-Goals, and Anti-Goals

### Goals
- Connect a Feedback instance in Edition with one input (either `base_url` + `feed_token` or any Feedback URL containing `/feeds/<token>/...`).
- Auto-discover enabled Feedback sources on every sync via a standalone token-gated manifest endpoint on Feedback (`GET /feeds/{token}/sources.json`).
- Preserve Feedback's `kind` semantics (`following`, `mentions`, `replies`, `bookmarks`, `profile`, `search`) when ingesting into Edition:
  - `following` sources mark authors as followed (`is_followed = 1`) for solid cobalt commentary indicators and follow-graph filtering.
  - `mentions`, `replies`, `bookmarks`, `profile`, and `search` sources ingest into `social_posts` so they attach commentary to matching Edition articles/clusters and promote shared links into first-class link feeds without silently marking every commenter/search author as someone the user follows.
  - Items from explicit `replies` and `mentions` Feedback sources are not discarded by the global `IncludeReplies` timeline toggle.
- Surface shared social links as first-class feeds in Edition's sidebar (`X Links`, `Threads Links`, `LinkedIn Links`, `Bluesky Links`) grouped under a `Social Links` category:
  - Each platform link feed shows both brand-new web articles promoted from that platform and existing RSS articles linked to by non-muted posts from that platform.
  - Each platform link feed supports unread counts, chronological/ranked sorting, mark-all-as-read (marking articles read everywhere), clustering, ranking, and offline PWA reading (`localStream.ts`).
  - Keep the top-level `Social Links` scope as the combined cross-platform stream.
- Merge `Manage feeds` into `Settings` with 7 sections (`Feeds`, `Social`, `Reading`, `Prompts`, `Capture`, `Account`, `Releases`), responsive across desktop, tablet, mobile, and iPhone Duo cover screen (`466px`), in both light and dark mode.

### Non-Goals
- No notification APIs or push alerts (standing constraint).
- No deletion of old or unsubscribed posts on disconnect or unsubscribe (standing constraint).
- No coupling Feedback to Edition's schema or auth (Feedback remains 100% standalone; `/feeds/{token}/sources.json` is a generic token-gated source manifest usable by any client).
- No per-post raw microblog reader inside Edition's `articles` table (raw posts without outbound links stay in `social_posts` and appear as commentary on articles/clusters; only linked web pages become `articles`).
- No new social platforms beyond X, Threads, LinkedIn (via Feedback) and Bluesky.

### Anti-Goals
- Never leak Feedback's secret `feed_token` in `social_sources.service_url`, API responses, UI strings, logs, or error messages.
- Never let `edition://social-links/...` pseudo-feeds enter the RSS HTTP poller, OPML export, RSS `Manage Feeds` editor, or `health.feed_count`.
- Never require horizontal scrolling of the whole modal or crush tab buttons below 44px touch targets on iPhone Duo (`466px`).
- Never use emdashes (`—`) or contrastive negation in user-facing copy.

## Constraints

- **Stack:** Go 1.26, SQLite (WAL, single write connection, no deadlock between tx and job queue), React + TypeScript + Tailwind in Edition; pure Go (`CGO_ENABLED=0`) in Feedback.
- **Networking:** Edition runs with `EDITION_ALLOW_PRIVATE_FEEDS=true` on the tailnet (`magic-kingdom.trout-rigel.ts.net`), so private/Tailscale Feedback URLs are permitted when configured while keeping SSRF protections intact when disabled.
- **Offline PWA:** Service Worker and IndexedDB sync (`internal/service/sync.go`, `web/src/lib/localStream.ts`) must keep per-platform social link feeds readable and accurate offline.
- **Zero regressions:** Existing Bluesky connections, standalone `Connect JSON Feed` connections, legacy `edition://social-links` articles, passkeys, and all existing feeds/articles remain intact across upgrades.

## Approaches Considered

1. **Approach 1 (Chosen): Native `feedback` connector in Edition + token-gated `/feeds/{token}/sources.json` manifest on Feedback + per-platform first-class link feeds.**
   - *Pros:* One Feedback connection in Edition automatically tracks every source added, renamed, or removed in Feedback; preserves exact `kind` (`following` vs `replies` vs `mentions` vs `search`); polls each source independently with conditional ETag/304 so high-volume feeds (`X Following`) never crowd out quieter ones (`LinkedIn Comments`); allows per-source toggles right inside the single Feedback card.
   - *Trade-off:* Adds one small ~40-line read-only endpoint to Feedback alongside Edition backend and UI changes.
2. **Approach 2 (Rejected): Parse Feedback's existing `/feeds/{token}/all.opml` into separate `jsonfeed` sources.**
   - *Why rejected:* OPML does not carry `kind` metadata (forcing fragile slug guessing), clutters `Settings -> Social` with 9+ separate source cards to manage, and fails to auto-discover new Feedback sources later without re-importing.
3. **Approach 3 (Rejected): Poll only `/feeds/{token}/all.json` as one combined feed.**
   - *Why rejected:* Combined feed limits allow busy streams (`X Following`) to crowd out quieter streams (`LinkedIn Recent`, `LinkedIn Comments`), loses per-source controls, and mixes `following` with `search`/`mentions` semantics.

## Architecture and Detailed Design

### 1. Feedback: Standalone Source Manifest (`obra/feedback`)

Add one read-only, token-gated route in `internal/server/server.go`:

- **Route:** `GET /feeds/{token}/sources.json` (wrapped in existing constant-time `s.withFeedToken`).
- **Response (`200 OK`, `Content-Type: application/json; charset=utf-8`, `Cache-Control: no-store`):**
  ```json
  {
    "version": 1,
    "generator": "Feedback",
    "base_url": "https://magic-kingdom.trout-rigel.ts.net:8444",
    "sources": [
      {
        "id": 1,
        "platform": "x",
        "kind": "following",
        "title": "X Following",
        "slug": "following",
        "enabled": true,
        "stored_item_count": 553,
        "last_polled_at": "2026-12-09T18:38:55Z",
        "json_url": "https://magic-kingdom.trout-rigel.ts.net:8444/feeds/<token>/x/following.json",
        "atom_url": "https://magic-kingdom.trout-rigel.ts.net:8444/feeds/<token>/x/following.atom"
      }
    ]
  }
  ```
- **Filtering:** Includes only sources where BOTH the source and its parent platform are enabled (`src.Enabled && platform.Enabled`), ordered deterministically (`platform ASC, id ASC`).
- **URL construction:** Uses `s.requestBaseURL(r)` (consistent with `/feeds/{token}/all.opml` and `/api/preview`) and `url.PathEscape` for token, platform, and slug.
- **Standalone guarantee:** Contains zero Edition-specific fields; any feed reader or client can discover Feedback's JSON and Atom feeds from it.

### 2. Edition: Native Feedback Social Connector (`obra/edition`)

#### 2.1 Data Model, Migration 009, and Storage
- Reuse existing `social_sources` table (`platform = 'feedback'`, `auth_mode = 'token'`, `UNIQUE (platform, account_id)` covers one row per normalized Feedback `base_url`).
- **Additive SQLite migration `009_feedback_social_integration.sql`** (preserves all existing rows; zero destructive changes):
  1. `ALTER TABLE social_posts ADD COLUMN source_kind TEXT NOT NULL DEFAULT '';`
     - Stores the originating Feedback source kind (`'following'`, `'list'`, `'mentions'`, `'replies'`, `'bookmarks'`, `'profile'`, `'search'`; `''` for Bluesky, generic JSON Feed, and push ingest).
     - Allows semantic clustering, inline commentary ranking, and reply-root filtering to treat user-curated Feedback sources accurately without inflating `social_accounts.is_followed` or leaking noisy Bluesky backlinks.
  2. Recreate `social_follows` with a `source_key TEXT NOT NULL DEFAULT ''` column in its composite primary key `(source_id, source_key, account_id)` (migrating existing rows with `source_key = ''`).
     - Lets each Feedback `following` sub-source (`"x/following"`, `"threads/following"`, `"linkedin/following"`) own its follow-graph rows independently, so disabling `x/following` in `disabled_sources` cleanly recomputes `is_followed` for X authors without disturbing Threads or LinkedIn follows.
- **`account_id`:** Canonical normalized Feedback origin + base path without trailing slash (e.g., `https://magic-kingdom.trout-rigel.ts.net:8444`). Reconnecting the same Feedback instance updates its encrypted token cleanly rather than creating duplicates.
- **`service_url`:** Redacted public base URL (`https://magic-kingdom.trout-rigel.ts.net:8444`, never containing the feed token).
- **`handle`:** User-supplied label, defaulting to `Feedback (<hostname>)` (e.g., `Feedback (magic-kingdom.trout-rigel.ts.net)`).
- **Encrypted credentials (`credentials_enc`, AES-256-GCM via existing `social_credentials_key`):**
  ```go
  type FeedbackCredentials struct {
      BaseURL     string                       `json:"base_url"`
      FeedToken   string                       `json:"feed_token"`
      SourceETags map[string]FeedbackSyncState `json:"source_etags,omitempty"` // key: "<platform>/<slug>"
  }
  type FeedbackSyncState struct {
      ETag         string `json:"etag,omitempty"`
      LastModified string `json:"last_modified,omitempty"`
      LastSyncedAt string `json:"last_synced_at,omitempty"`
      LastPostAt   string `json:"last_post_at,omitempty"` // per-sub-source newest post watermark
  }
  ```
- **Public config (`config_json` in `model.SocialSourceConfig`, zero secrets):**
  - Existing fields: `VoiceScope`, `IncludeReposts`, `IncludeReplies`, `ShowInlineDesktop` (retained for API backward compatibility; `ShowInlineDesktop` is not rendered as a UI toggle because `Settings -> Reading -> Collapse articles & social` governs card expansion globally).
  - New optional fields (omitted for Bluesky/JSON Feed):
    - `DisabledSources []string` (`json:"disabled_sources,omitempty"`, keys like `"x/bookmarks"`).
    - `DiscoveredSources []model.FeedbackDiscoveredSource` (`json:"discovered_sources,omitempty"`, redacted metadata cached on connect & each poll: `platform`, `kind`, `title`, `slug`, `stored_item_count`, `last_error`). Never stores `feed_token` or tokenized URLs.

#### 2.2 One-Step Connection Input Parsing (`POST /api/social/sources/feedback`)
Request payload:
```json
{
  "url": "https://magic-kingdom.trout-rigel.ts.net:8444/feeds/<token>/all.opml",
  "token": "",
  "label": "",
  "include_reposts": true,
  "include_replies": false
}
```
Input normalization (`ParseFeedbackInput(rawURL, rawToken)`):
1. Accept **either**:
   - Any tokenized Feedback URL (`/feeds/<token>/...`, such as `/feeds/<token>/all.opml`, `/feeds/<token>/all.json`, `/feeds/<token>/sources.json`, or `/feeds/<token>/x/following.json`): automatically splits into `base_url` (everything before `/feeds/<token>`) and `feed_token` (`<token>`), ignoring any trailing feed path or query params. If `token` is also explicitly provided and differs, reject mismatched token with `400`.
   - A bare Feedback base URL (e.g. `https://magic-kingdom.trout-rigel.ts.net:8444`) paired with an explicit `token` field.
2. Validate `http`/`https` scheme and non-empty host; honor `httpClient` SSRF/private-feed policy (`EDITION_ALLOW_PRIVATE_FEEDS`).
3. Immediately call `GET <base_url>/feeds/<token>/sources.json` to validate reachability, token validity, and discover the initial source list. Any error message redacts both `feed_token` and tokenized URLs via `RedactFeedURL`.
4. Upsert the `social_sources` row (`platform = "feedback"`), lazily provision per-platform link feeds for discovered platforms, and enqueue `JobKindSocialTimelinePoll` so the initial sync begins immediately.

#### 2.3 Feedback Polling, Backfill Window, Commentary Matching, and Link Promotion
When `SocialService.RunPollTimeline` runs for a `platform == "feedback"` source:
1. Fetch `<base_url>/feeds/<token>/sources.json` (timeout bounded, 8 MiB response cap). Refresh `config.DiscoveredSources` (clearing stale entries removed from Feedback while preserving `config.DisabledSources`).
2. Iterate enabled discovered sources not in `config.DisabledSources`:
   - Fetch `<base_url>/feeds/<token>/<platform>/<slug>.json?limit=100`, sending per-source `If-None-Match` / `If-Modified-Since` from `FeedbackCredentials.SourceETags["<platform>/<slug>"]`.
   - On `304 Not Modified`, skip parsing cleanly.
   - On individual source fetch error, record redacted `last_error` on that `DiscoveredSource` entry and continue polling the remaining sources; only fail the whole job if the manifest fetch itself failed OR every attempted source failed.
   - Parse items using Edition's existing `JSONFeedConnector` item normalizer (`normalizeJSONFeedItem`), setting `Platform` from `_feedback.platform` or the manifest source's `platform` (`x`, `threads`, `linkedin`) and tagging each normalized post with `SourceKind = src.Kind`.
3. **Per-sub-source watermarks and initial backfill safety (no global `last_post_at` cutoff):**
   - Do **not** filter Feedback sub-sources with a single shared `social_sources.last_post_at` (which would cause busy `X Following` posts to skip quieter `LinkedIn Comments` or older `X Bookmarks`).
   - **Initial poll of a sub-source** (`state.LastSyncedAt == ""`):
     - For `following`, `list`, `mentions`, `replies`, `profile`, `search`: ingest posts published within the last **7 days** (`now - 7d`) so the user immediately gets recent commentary and links (including quiet sources like LinkedIn Comments) without flooding `All Unread` with stale history.
     - For `bookmarks`: skip the 7-day publish-date drop (bookmarks are frequently older posts saved today), rely on `social_posts (platform, remote_id)` deduplication, and mark newly promoted articles from initial-backfill bookmarks older than 7 days as **read** so old archive bookmarks do not flood `All Unread` (while future newly bookmarked links arrive unread).
   - **Subsequent polls** (`state.LastSyncedAt != ""`): rely on per-source ETag/304 and `social_posts (platform, remote_id)` deduplication without discarding older posts newly captured into a source (such as newly bookmarked posts).
4. **Kind-aware ingestion semantics across all 7 Feedback kinds (`following`, `list`, `mentions`, `replies`, `bookmarks`, `profile`, `search`):**
   - **`following`:**
     - Marks authors `is_followed = 1` in `social_accounts` and links them in `social_follows` under `(source_id, "<platform>/<slug>", account_id)`.
     - Respects `sc.IncludeReposts` and `sc.IncludeReplies`.
     - Eligible for URL commentary attachment, Phase 2 semantic commentary embedding/clustering, inline commentary (solid cobalt dot), and first-class link promotion.
   - **`mentions`, `replies`:**
     - Keeps `is_followed = 0` (unless already followed elsewhere), bypassing `sc.IncludeReplies == false` since these sources specifically capture replies and mentions.
     - Promotes every outbound web URL into `<platform> Links`.
     - Eligible for URL commentary attachment, Phase 2 semantic embedding/clustering (bypassing the `reply_root_remote_id` followed-root guard in both `shouldEmbedLinklessPostTx` and `SocialClusterer.EmbedPost`), and inline story commentary (hollow dot, without requiring `LikeCount >= 2` since LinkedIn DOM capture carries `0` likes).
   - **`bookmarks`, `profile`, `list`:**
     - Curated non-following sources: keeps `is_followed = 0` (unless followed elsewhere), respects `sc.IncludeReposts` and `sc.IncludeReplies`.
     - Promotes every outbound web URL into `<platform> Links`.
     - Eligible for URL commentary attachment, Phase 2 semantic embedding/clustering (when non-reply or following reply-root rules), and inline story commentary (hollow dot, without requiring `LikeCount >= 2`).
   - **`search`:**
     - Wider-network keyword monitor: keeps `is_followed = 0`, respects `sc.IncludeReposts` and `sc.IncludeReplies`.
     - Promotes every outbound web URL into `<platform> Links` and attaches URL commentary to matching articles (`social_post_attachments`).
     - Does **not** enqueue linkless Phase 2 semantic embedding (prevents noisy keyword-search chatter from flooding unrelated story clusters); URL-matched commentary follows standard network voice ranking.
5. **Alignment of existing social clustering and voice guards:**
   - `SocialClusterer.loadPost` (`internal/clustering/social.go`): admit posts where `sa.is_followed = 1 OR sp.source_kind IN ('following', 'list', 'mentions', 'replies', 'bookmarks', 'profile')` (always rejecting `sa.muted = 1`).
   - `SocialClusterer.EmbedPost` and `shouldEmbedLinklessPostTx`: bypass the followed-reply-root requirement when `source_kind IN ('mentions', 'replies')`.
   - `buildStoryVoicesSummary` (`internal/service/social.go`): admit posts with `source_kind IN ('list', 'mentions', 'replies', 'bookmarks', 'profile')` into inline commentary (`Voices`) alongside `is_followed == 1` posts (ordered after followed voices, rendered with hollow dot), keeping Bluesky backlink network voices gated on engagement (`LikeCount >= 2 || QuoteCount >= 1 || ReplyCount >= 2`).
   - `allowNetworkVoices` / `findBacklinkSource` (`internal/service/social.go`): scope Bluesky backlink network-voice lookup strictly to enabled `platform = 'bluesky'` sources (`VoiceScope == "follows_and_network"`), so connecting Feedback never overrides a `follows_only` Bluesky preference.
6. Persist updated per-source ETags/watermarks into encrypted `credentials_enc` and updated `DiscoveredSources` metadata into `config_json`.

#### 2.4 Updating Feedback Source Toggles (`PATCH /api/social/sources/{id}`)
Extend `SocialSourcePatch` with `DisabledSources *[]string` (`json:"disabled_sources,omitempty"`). Toggling an individual Feedback source updates `config_json.disabled_sources` cleanly without disconnecting Feedback or deleting previously imported articles. When a `following` sub-source key is added to `disabled_sources`, delete its rows from `social_follows` (`WHERE source_id = ? AND source_key = ?`) and recompute `social_accounts.is_followed` cleanly.

### 3. First-Class Per-Platform Link Feeds (`obra/edition`)

#### 3.1 Provisioning and Naming
Whenever a social platform is connected or promotes an outbound link, Edition lazily ensures a dedicated `feeds` row exists:
- **URL pattern:** `edition://social-links/<platform>` where `<platform>` is normalized lowercase (`x`, `threads`, `linkedin`, `bluesky`, or `jsonfeed` for generic non-Feedback JSON feeds).
- **Title mapping:**
  - `x` -> `X Links`
  - `threads` -> `Threads Links`
  - `linkedin` -> `LinkedIn Links`
  - `bluesky` -> `Bluesky Links`
  - `jsonfeed` -> `Social Feed Links`
- **Feed attributes:** `kind = 'social'`, `paused = 1`, `poll_interval_sec = 86400`, assigned to category **`Social Links`** (created idempotently via `INSERT OR IGNORE INTO categories (name) VALUES ('Social Links')` only when a per-platform link feed is provisioned, so fresh installations without social sources stay untouched!).
- **Backward compatibility:** Keep the legacy `edition://social-links` row untouched (existing promoted articles stay readable under `Social Links`, and existing migration/isolation tests stay valid or cleanly scoped to `edition://social-links`).

#### 3.2 Article Promotion and Deduplication
When `ingestPosts` processes an outbound URL (`safe`, `canonical`) on platform `plat`:
1. Look up existing `articles` row by `canonical_url` / `url` across all feeds (preferring subscribed RSS feeds over `kind = 'social'` and `kind = 'manual'`).
2. **If already in an RSS feed (or another platform's link feed):** do NOT duplicate the article row! Simply insert the `social_post_attachments` row (`match_kind = 'link'` or `'quote_link'`), which makes the existing article automatically appear in `<plat> Links` AND attaches the social commentary under it!
3. **If brand new:** insert one `articles` row into `edition://social-links/<plat>` (with publisher `site_name`/`domain` in `source_meta` so cards display the real publisher like `Ars Technica` or `Techdirt`), enqueue `hydrate_article` -> `embed_article` -> `cluster_story` -> `assign_topics`, and insert the `social_post_attachments` row.
4. **Eligibility for promotion:** Promoted when `authorFollowed == true` OR `origin == "push"` OR `promoteLinks == true` (true for all enabled Feedback sources, including `mentions`, `replies`, `bookmarks`, `profile`, `search`, honoring Jesse's rule: "anytime that they mention links, we want those as first class feeds on their own"). Muted authors are never promoted.

#### 3.3 Sidebar, Streams, Unread Counts, Mark-All-Read, Lifecycle, and Offline Sync
Let `socialLinkPlatformFromFeedURL(feedURL)` extract `<plat>` when `strings.HasPrefix(feedURL, "edition://social-links/")`.
- **Sidebar & Lifecycle (`internal/service/stream.go`):**
  - `sidebarFeedsSQL` returns regular subscribed feeds (`f.kind NOT IN ('manual', 'social')`) **PLUS** visible per-platform social link feeds (`f.kind = 'social' AND f.url LIKE 'edition://social-links/%'`), all with `f.unsubscribed_at IS NULL`. The legacy `edition://social-links` row stays hidden from the `Feeds` list.
  - A per-platform link feed `edition://social-links/<plat>` is visible in the sidebar when **either** that platform currently has an active enabled source (an enabled `social_sources` row for `<plat>`, OR an enabled `feedback` source with at least one non-disabled discovered source for `<plat>`) **OR** its unread count is `> 0`. Disconnecting or disabling a platform never deletes old posts and cleanly hides empty disconnected platform feeds once caught up.
  - Unread count for a per-platform social link feed (`edition://social-links/<plat>`) counts unread articles where:
    `a.feed_id = f.id OR EXISTS (SELECT 1 FROM social_post_attachments spa JOIN social_posts sp ON sp.id = spa.social_post_id JOIN social_accounts sa ON sa.id = sp.author_id WHERE spa.article_id = a.id AND sp.platform = <plat> AND spa.match_kind IN ('link', 'quote_link') AND sp.ingest_origin != 'backlink' AND sa.muted = 0)` (excluding `manual` feeds).
  - Top-level **`Social Links` (`scope=social` and `sidebarSocialUnreadSQL`)** is widened to be the exact consistent union across platforms: matches `f.kind = 'social'` OR followed-author attachments (`sa.is_followed = 1 AND sa.muted = 0`) OR non-muted timeline/push `link`/`quote_link` attachments (`spa.match_kind IN ('link', 'quote_link') AND sp.ingest_origin != 'backlink' AND sa.muted = 0`), while still excluding Bluesky `backlink` search results and muted authors.
- **Stream (`GetStream`, `scope=feed&id=<feed_id>`):**
  - When `feed_id` resolves to a per-platform social link feed (`edition://social-links/<plat>`), both ranked and chronological queries match the exact same predicate (`a.feed_id = ? OR EXISTS (non-muted non-backlink link/quote_link attachment from <plat>)`), excluding `manual` feeds.
  - Regular RSS feeds continue matching strictly `a.feed_id = ?` with zero query-plan overhead.
- **Mark-All-Read (`MutationService.MarkStreamRead`):**
  - When `scope == "feed"` and `scopeID` is a per-platform social link feed (`edition://social-links/<plat>`), marks all matching unread articles read (propagating read state globally across Edition, including if the article originally came from an RSS feed).
- **Offline PWA Sync (`internal/service/sync.go` and `web/src/lib/localStream.ts`):**
  - `sync.go` exports visible `edition://social-links/%` feeds in `SyncResponse.Feeds` (still excluding `edition://social-links` and `manual`) and includes `social_link_platforms?: string[]` on each `SyncArticle` (populated via non-muted non-backlink `link`/`quote_link` attachments).
  - `localStream.ts` checks: when `query.scope === 'feed'` targets a feed with `url` starting with `edition://social-links/<plat>`, match articles where `article.feed_id === query.id || article.social_link_platforms?.includes(plat)`. For `query.scope === 'social'`, match `article.feed_kind === 'social' || (article.social_link_platforms?.length ?? 0) > 0`. Unread-count optimistic updates in `readerStore` also update matching per-platform social feed counts cleanly.
- **Safety boundaries preserved:**
  - `Poller` (`kind NOT IN ('manual', 'social')`): never polls `edition://social-links/*`.
  - `OPML` (`kind NOT IN ('manual', 'social')`): never exports `edition://social-links/*`.
  - `FeedService` (`ListFeeds`, `UpdateFeed`, `DeleteFeed`, `health.feed_count`): keeps `kind NOT IN ('manual', 'social')`, so per-platform link feeds are never brokenly edited or deleted via RSS endpoints.
  - In `App.tsx`, when viewing a `kind === 'social'` feed (`X Links`, `Threads Links`, etc.), hide the RSS `Edit` and `Unsubscribe` buttons in the stream header and show a **`Social settings`** button opening `Settings -> Social` instead.

### 4. Unified `Settings` Modal (Merging `Manage feeds` and `Settings`)

#### 4.1 Layout and Navigation
Replace the two separate modals (`FeedManagerModal` and `SettingsModal`) with ONE unified `SettingsModal` (`aria-label="Settings"`):
- **Sections (7 tabs in order):**
  1. `Feeds` (RSS subscriptions, categories, drag-to-categorize, Add feed, inline Edit, Pause, Unsubscribe, Import/Export OPML)
  2. `Social` (Connected Feedback instance with per-source toggles, Bluesky accounts, generic JSON Feed fallback, Muted accounts)
  3. `Reading` (Appearance/Theme, Card density, Collapse articles & social, Mobile controls, Auto-mark-as-read, Text size, Reset defaults)
  4. `Prompts` (AI summary/overview prompts with unsaved-draft guard)
  5. `Capture` (Read-it-Later API tokens and iOS Shortcut)
  6. `Account` (Passkeys, Password, Sign out)
  7. `Releases` (In-app Release Notes)
- **Responsive Shell:**
  - **Desktop (`md:` >= 768px):** Wide calm modal (`sm:h-[88dvh] sm:max-h-[820px] sm:max-w-5xl`) with a **left navigation rail** (`w-44` on `md`, `w-48` on `lg`) listing the 7 sections vertically (with subtle issue dot on `Feeds` when `issueCount > 0`), and a generous right content pane.
  - **Mobile / iPhone Duo (`< 768px`, 375px–466px):** Full-screen safe-area sheet (`safe-modal-sheet`) with a clean **horizontally scrollable single-row tab strip** (`overflow-x-auto no-scrollbar`, `min-h-[44px]` touch targets, zero horizontal page overflow).
- **Entry Points & Initial Tab Routing:**
  - **Sidebar footer:** Remove the separate `Manage feeds` button. Show **one `Settings` button** (plus keep the quick `+` button next to the `Feeds` section header in the sidebar, opening `Settings` straight to `Feeds` with Add feed open!).
  - **Mobile header / Duo cover gear button:** Opens `Settings` to `Reading` (or last-requested tab).
  - **Active RSS feed `Edit` button in stream header:** Opens `Settings` straight to `Feeds` with `initialEditFeedId` focused and expanded in edit mode.
  - **Active Social Link feed manage shortcut (when viewing `X Links`, etc.):** Opens `Settings` straight to `Social`.
  - **Unsaved-draft protection:** Switching away from `Prompts` or closing `Settings` with unsaved prompt edits preserves the existing Discard/Keep confirmation; Escape key respects nested states in `Feeds` (cancel confirm-delete -> cancel inline edit -> close add panel -> close modal) and `Social` (cancel confirm-disconnect -> close modal).

#### 4.2 `Settings -> Social` Feedback UX
Inside `SocialSettingsPane.tsx`:
- **Connected Feedback card (`platform === 'feedback'`):**
  - Header: label (e.g. `Feedback`), redacted host (`magic-kingdom.trout-rigel.ts.net:8444`), status (`Connected · 9 sources · synced 2m ago`), **`Sync now`** button, **`Disconnect`** (with confirm) button.
  - **Discovered Sources checklist:** Grouped compactly by platform (`X`, `Threads`, `LinkedIn`), showing each source title, kind pill (`following`, `replies`, `mentions`, `bookmarks`, `search`), stored count, and an on/off toggle (`disabled_sources`) that saves via `PATCH /api/social/sources/{id}`.
  - Shared voice options (`Include reposts`, `Include replies`). Card expansion continues to be governed globally by `Settings -> Reading -> Collapse articles & social`.
- **`Connect Feedback` form (prominent, one input!):**
  - Single primary URL field: **"Feedback URL"** (placeholder `https://your-feedback-host/feeds/<token>/all.opml` or base URL), with helper copy: *"Paste any Feedback feed or OPML URL (or enter a base URL and feed token separately)."*
  - Optional collapsible **"Enter feed token separately"** field (auto-shown only if the user types a bare URL without `/feeds/<token>/` or expands it) + optional Label field.
  - One **"Connect Feedback"** button.
- **`Connect Bluesky` form:** Unchanged.
- **Generic `Connect JSON Feed` form:** Moved into a compact collapsible `<details>` disclosure ("Connect another JSON Feed 1.1 URL") so `Settings -> Social` stays clean and uncluttered now that Feedback has first-class support.
- **`Muted accounts` section:** Unchanged.

#### 4.3 Component Decomposition (Maintainability)
Keep `SettingsModal.tsx` clean and modular rather than creating a 2,500-line monolith:
- `web/src/components/SettingsModal.tsx`: Unified modal shell, responsive nav rail / mobile tab strip, focus trap, Escape handling, and routing between panes (`initialTab`, `initialEditFeedId`, `initialAddFeedOpen`).
- `web/src/components/FeedsSettingsPane.tsx`: Extracted RSS feed directory, category rail, drag-and-drop categorization, Add feed, Edit/Pause/Unsubscribe, OPML import/export (replacing `FeedManagerModal.tsx`).
- `web/src/components/SocialSettingsPane.tsx`: Extracted Social sources panel with native Feedback card + per-source toggles, `Connect Feedback` form, `Connect Bluesky` form, collapsible generic JSON Feed form, and Muted accounts.
- Remove `web/src/components/FeedManagerModal.tsx` once all callers and tests migrate to `SettingsModal`.

## Explicit Calls Made (Not Specified by Partner, Reviewable)

1. **Per-platform link feeds (`X Links`, `Threads Links`, `LinkedIn Links`, `Bluesky Links`)** rather than per-Feedback-source feeds (keeps the sidebar clean with 3-4 high-signal link feeds instead of 9+ sparse ones; `Social Links` remains the combined union view).
2. **`Social Links` category** created lazily on demand for per-platform link feeds so they stay neatly grouped in the sidebar; disconnecting or disabling a platform hides its empty link feed once unread items hit zero without deleting old posts.
3. **Sidebar `Feeds` section `+` shortcut** next to the `Feeds` heading opening `Settings -> Feeds` directly (so merging `Manage feeds` into `Settings` adds zero friction when subscribing to an RSS feed). On `kind === 'social'` link feeds, the stream header shows `Social settings` instead of RSS `Edit` / `Unsubscribe`.
4. **Initial 7-day backfill window per Feedback sub-source** (with per-sub-source ETags and watermarks so busy `X Following` never blocks `LinkedIn Comments`), plus initial-backfill `bookmarks` older than 7 days marked already read so historical bookmarks do not flood `All Unread` while future bookmarks arrive unread.
5. **Curated non-following Feedback kinds (`mentions`, `replies`, `bookmarks`, `profile`, `list`)** surface inline in story Social commentary (hollow dot, no engagement threshold required) and participate in Phase 2 semantic clustering (with `mentions`/`replies` bypassing the reply-root guard), while `search` attaches URL commentary and promotes links without noisy linkless semantic clustering.
6. **Generic `Connect JSON Feed` kept inside a collapsible disclosure** under `Settings -> Social`, and dead `show_inline_desktop` UI toggle omitted (global `Settings -> Reading -> Collapse articles & social` remains the single source of truth).
7. **Per-source `disabled_sources` toggle** inside the single Feedback connection card, backed by `(source_id, source_key, account_id)` in `social_follows` so disabling a `following` sub-source clears `is_followed` only for that platform cleanly.

## Left to the Builder

- Exact Go struct/helper naming inside `internal/social/feedback.go`, `internal/service/social.go`, and `internal/api/handlers_social.go`.
- Exact Tailwind spacing/border classes in `SettingsModal.tsx`, `FeedsSettingsPane.tsx`, and `SocialSettingsPane.tsx` (must pass `darkModeAudit.test.ts` and preserve 44px mobile touch targets).
- Exact test file organization (extending existing `social_test.go`, `stream_test.go`, `sync_test.go`, `handlers_social_test.go`, `SettingsModal.test.tsx`, `Sidebar.test.tsx`, `SocialSourcesPanel.test.tsx`, `App.test.tsx`, and `feedback/internal/server/server_test.go`).

## Verification Criteria

1. **Feedback (`obra/feedback`):** `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0 go build ./...`. Includes unit tests for `GET /feeds/{token}/sources.json` (token auth, 404 on wrong token, excludes disabled platforms/sources, valid JSON URLs).
2. **Edition backend (`obra/edition`):** `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0 go build ./...`. Includes unit & integration tests covering:
   - `ParseFeedbackInput` (tokenized OPML/JSON/source URLs, base URL + token, invalid schemes, token redaction in errors).
   - `ConnectFeedback` + `RunPollTimeline` (manifest discovery, ETag/304 per source, partial source error tolerance, `following` vs `mentions`/`replies`/`search` follow-graph separation, `replies` bypassing `IncludeReplies=false`, `disabled_sources` skipping, link promotion for all enabled Feedback sources, zero token leakage).
   - First-class per-platform link feeds (`edition://social-links/<plat>`): lazy provisioning + `Social Links` category, RSS-deduped articles appearing in `<plat> Links` via `social_post_attachments`, unread counts, `MarkStreamRead`, offline `Sync` `social_link_platforms`, and strict isolation from RSS Poller, OPML export, RSS `Manage Feeds`, and `health.feed_count`.
3. **Edition frontend (`obra/edition/web`):** `npm test`, `npm run typecheck`, `npm run build`, `darkModeAudit.test.ts`. Covers unified `SettingsModal` 7-section nav, `FeedsSettingsPane`, `SocialSettingsPane` (`Connect Feedback` one-step flow + per-source toggles), `localStream.ts` offline per-platform link feed filtering, and single `Settings` sidebar button.
4. **Live end-to-end verification on `magic-kingdom`:**
   - Redeploy Feedback (`:8444`) and Edition (`:443`).
   - Verify `https://magic-kingdom.trout-rigel.ts.net:8444/feeds/<token>/sources.json` serves all 9 live sources.
   - Visually inspect merged `Settings` (`Feeds`, `Social`, `Reading`) in real Chrome on Desktop (`1280x900`) and iPhone Duo (`466x678`) in Light and Dark mode (`overflowX: 0`).
   - Confirm Jesse can connect his live Feedback instance in one step and immediately see X, Threads, and LinkedIn links and commentary flowing into Edition.
