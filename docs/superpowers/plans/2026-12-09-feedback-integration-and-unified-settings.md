# Explicit Feedback Integration, First-Class Social Link Feeds, and Unified Settings Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add one-step Feedback integration into Edition (`GET /feeds/{token}/sources.json` on Feedback + native `feedback` connector in Edition), promote shared social links into first-class per-platform sidebar feeds (`X Links`, `Threads Links`, `LinkedIn Links`, `Bluesky Links`), and merge `Manage feeds` into one unified `Settings` workspace.

**Architecture:** Feedback adds one standalone token-gated `sources.json` manifest listing enabled sources. Edition adds Migration 009 (`social_posts.source_kind` and `social_follows.source_key`), a `FeedbackConnector` that polls each discovered source independently with per-source ETags/watermarks, per-platform `edition://social-links/<platform>` feeds that match both promoted and RSS-deduplicated link attachments (online and offline), and a modular unified `SettingsModal` (`Feeds`, `Social`, `Reading`, `Prompts`, `Capture`, `Account`, `Releases`) replacing `FeedManagerModal`.

**Tech Stack:** Go 1.26 (`CGO_ENABLED=0`), SQLite (WAL, `modernc.org/sqlite`), React + TypeScript + Tailwind + Vitest (`web/`), embedded UI (`embed_ui` build tag).

**Spec:** `docs/superpowers/specs/2026-12-09-feedback-integration-and-unified-settings-design.md`

## Global Constraints

- Feedback (`/home/jesse/git/feedback`) remains 100% standalone; zero Edition-specific fields or auth coupling.
- Zero notification APIs or push alerts.
- Never delete old or unsubscribed posts on disconnect, sub-source disable, or unsubscribe.
- Never leak `feed_token` in `social_sources.service_url`, API JSON responses, UI strings, logs, or error messages.
- Keep `edition://social-links` and `edition://social-links/*` strictly excluded from RSS `Poller`, OPML export, RSS `FeedService` edit/delete, and `health.feed_count`.
- Zero emdashes (`—`) and zero contrastive negation in any user-facing UI copy or release notes.
- Mobile / iPhone Duo (`466px`) touch targets stay `>= 44px` with zero horizontal page overflow; all new/edited frontend files must pass `darkModeAudit.test.ts`.
- Never deadlock SQLite's single write connection (enqueue jobs only after `withTx` commits).

## Review Focus

1. **Token redaction on every failure path:** Passing a tokenized Feedback URL (`/feeds/secret-tok-123/all.opml`) whose host times out, returns HTTP 404/500, or fails TLS must never echo `secret-tok-123` in HTTP error JSON, `social_sources.last_error`, `discovered_sources[*].last_error`, or `service_url`. Pinned in Task 2 and Task 3 tests.
2. **Partial sub-source failure + per-sub-source watermarks:** If 1 of 9 Feedback sub-sources returns HTTP 500 while 8 succeed, the 8 still ingest and update their ETags, the failing sub-source records its redacted error in `discovered_sources`, and a busy `X Following` timestamp never causes quiet `LinkedIn Comments` (4d old) or newly bookmarked old posts to be skipped. Pinned in Task 3 tests.
3. **RSS-deduplicated links + global read sync across per-platform link feeds:** When an X post links to an URL already in a subscribed RSS feed, no duplicate `articles` row is created, the article appears in both the RSS feed and `X Links` (plus top-level `Social Links`), `X Links` unread count includes it, and `MarkStreamRead` on `X Links` marks the RSS article read globally (while excluding Bluesky `backlink` matches and muted authors). Pinned in Task 4 and Task 5 tests.
4. **Follow-graph recomputation on sub-source disable:** Disabling `x/following` inside `disabled_sources` removes `social_follows` rows for `source_key = "x/following"` and clears `is_followed` on X-only authors without clearing `is_followed` on Threads/LinkedIn authors or deleting any stored posts/articles. Pinned in Task 3 tests.
5. **Nested Escape + unsaved prompt drafts + social feed header in unified Settings:** Pressing Escape while editing a feed or confirming disconnect cancels the inner action without closing `Settings`; switching away from `Prompts` with unsaved drafts triggers the Discard/Keep dialog; viewing `X Links` hides RSS `Edit`/`Unsubscribe` and offers `Social settings` opening `Settings -> Social`. Pinned in Task 6 tests.

---

## File Map

**In `/home/jesse/git/feedback` (`obra/feedback`):**
- Modify: `internal/server/server.go`, `internal/server/server_test.go`

**In `/home/jesse/git/new-feed-reader` (`obra/edition`):**
- Create: `internal/db/migrations/009_feedback_social_integration.sql`
- Create: `internal/social/feedback.go`, `internal/social/feedback_test.go`
- Modify: `internal/db/migrate_test.go`, `internal/model/model.go`
- Modify: `internal/service/social.go`, `internal/service/social_test.go`
- Modify: `internal/clustering/social.go`, `internal/clustering/social_test.go`
- Modify: `internal/api/handlers_social.go`, `internal/api/router.go`, `internal/api/handlers_social_test.go`
- Modify: `internal/app/app.go`, `internal/app/app_social_test.go`
- Modify: `internal/service/stream.go`, `internal/service/stream_test.go`
- Modify: `internal/service/mutations.go`, `internal/service/mutations_test.go`
- Modify: `internal/service/sync.go`, `internal/service/sync_test.go`
- Modify: `web/src/api/types.ts`, `web/src/api/client.ts`, `web/src/api/client.test.ts`
- Modify: `web/src/lib/localStream.ts`, `web/src/lib/localStream.test.ts`, `web/src/lib/offlineStore.ts`, `web/src/state/readerStore.ts`, `web/src/state/readerStore.test.ts`
- Create: `web/src/components/FeedsSettingsPane.tsx`, `web/src/components/SocialSettingsPane.tsx`
- Modify: `web/src/components/SettingsModal.tsx`, `web/src/components/Sidebar.tsx`, `web/src/App.tsx`
- Delete: `web/src/components/FeedManagerModal.tsx`
- Modify: `web/src/components/SettingsModal.test.tsx`, `web/src/components/Sidebar.test.tsx`, `web/src/components/SocialSourcesPanel.test.tsx`, `web/src/App.test.tsx`, `web/src/components/darkModeAudit.test.ts`, `CHANGELOG.md`

---

### Task 1: Feedback Standalone Source Manifest (`GET /feeds/{token}/sources.json`)

**Repo:** `/home/jesse/git/feedback` (branch `feat/sources-manifest`)
**Files:**
- Modify: `internal/server/server.go:140-152` and handler section near `handleOPML`
- Test: `internal/server/server_test.go`

**Interfaces:**
- Produces HTTP endpoint `GET /feeds/{token}/sources.json` returning `200 OK` (`Content-Type: application/json; charset=utf-8`, `Cache-Control: no-store`) with JSON shape `{ version: 1, generator: "Feedback", base_url: string, sources: [{ id, platform, kind, title, slug, enabled, stored_item_count, last_polled_at?, json_url, atom_url }] }`, or `404` on invalid token.

- [ ] **Step 1: Write failing test `TestSourcesManifestEndpoint` in `internal/server/server_test.go`**
  - Verify wrong token returns `404`.
  - Disable one source and one platform; seed posts in one enabled source so `stored_item_count > 0`.
  - Request `GET /feeds/<valid-token>/sources.json`: assert `200`, `Cache-Control: no-store`, `version == 1`, `generator == "Feedback"`, only sources whose source AND platform are enabled appear, sorted deterministically (`platform ASC, id ASC`), with valid escaped `json_url` (`/feeds/<token>/<platform>/<slug>.json`), `atom_url`, `kind`, and accurate `stored_item_count`.
- [ ] **Step 2: Run test to verify RED**
  - Run: `go test -race -count=1 ./internal/server/... -run TestSourcesManifestEndpoint`
  - Expected: FAIL (`404` because route does not exist yet).
- [ ] **Step 3: Implement `handleSourcesManifest` and register `GET /feeds/{token}/sources.json` in `internal/server/server.go`**
  - Register inside `registerRoutes()` alongside `all.opml` wrapped in `s.withFeedToken(...)`.
  - Load enabled platforms via `s.store.ListPlatforms(ctx)` and sources via `s.store.ListSources(ctx, "")`, filter to `src.Enabled && enabledPlatforms[src.Platform]`, construct `base := strings.TrimRight(s.requestBaseURL(r), "/")` and URL-escaped `json_url` / `atom_url`.
- [ ] **Step 4: Run full Feedback verification suite**
  - Run: `go vet ./... && go test -race -count=1 ./... && CGO_ENABLED=0 go build ./...`
  - Expected: PASS (exit 0).
- [ ] **Step 5: Commit in `/home/jesse/git/feedback`**
  - Commit on `feat/sources-manifest` with message `Add token-gated /feeds/{token}/sources.json manifest endpoint`.

---

### Task 2: Edition Migration 009, Models & `FeedbackConnector`

**Repo:** `/home/jesse/git/new-feed-reader` (worktree/branch `feat/feedback-and-unified-settings`)
**Files:**
- Create: `internal/db/migrations/009_feedback_social_integration.sql`
- Create: `internal/social/feedback.go`
- Create: `internal/social/feedback_test.go`
- Modify: `internal/db/migrate_test.go`
- Modify: `internal/model/model.go`
- Modify: `internal/social/connector.go` (add `SourceKind string` to `NormalizedPost`)

**Interfaces:**
- Produces:
  - Migration 009 columns: `social_posts.source_kind TEXT NOT NULL DEFAULT ''`, recreated `social_follows (source_id, source_key, account_id, synced_at, PRIMARY KEY (source_id, source_key, account_id))` preserving all existing rows with `source_key = ''`.
  - `model.FeedbackDiscoveredSource`: `{ Platform, Kind, Title, Slug string; StoredItemCount int; LastError string }`.
  - `model.SocialSourceConfig` fields: `DisabledSources []string`, `DiscoveredSources []FeedbackDiscoveredSource`.
  - `model.SyncArticle` field: `SocialLinkPlatforms []string \`json:"social_link_platforms,omitempty"\``.
  - `social.NormalizedPost` field: `SourceKind string`.
  - `social.FeedbackSyncState`: `{ ETag, LastModified, LastSyncedAt, LastPostAt string }`.
  - `social.FeedbackCredentials`: `{ BaseURL, FeedToken string; SourceETags map[string]FeedbackSyncState }`.
  - `social.FeedbackManifestSource`: `{ ID int64; Platform, Kind, Title, Slug, JSONURL, AtomURL string; StoredItemCount int; LastPolledAt *time.Time }`.
  - `social.FeedbackManifest`: `{ Version int; Generator, BaseURL string; Sources []FeedbackManifestSource }`.
  - `social.ParseFeedbackInput(rawURL, rawToken string) (baseURL, feedToken string, err error)`.
  - `social.NewFeedbackConnector(opts JSONFeedOptions) *FeedbackConnector` implementing `SocialConnector` (`Platform() == "feedback"`, `Capabilities() == {HasTimeline: true}`) plus `FetchManifest(ctx, baseURL, token string) (FeedbackManifest, error)` and `PollSourceFeed(ctx, baseURL, token, platform, slug, kind string, limit int, state FeedbackSyncState) (posts []NormalizedPost, nextState FeedbackSyncState, notModified bool, err error)`.

- [ ] **Step 1: Write failing migration test in `internal/db/migrate_test.go` and failing unit tests in `internal/social/feedback_test.go`**
  - `TestMigrate009FeedbackIntegration`: apply migrations 001..008, insert sample `social_posts` and `social_follows` rows, run `db.Migrate`, verify `social_posts.source_kind` defaults to `''` and existing `social_follows` rows survive with `source_key = ''`, plus two rows with distinct `source_key`s (`x/following`, `threads/following`) for same `(source_id, account_id)` succeed.
  - `TestParseFeedbackInput`: covers tokenized `/feeds/<tok>/all.opml`, `/feeds/<tok>/all.json`, `/feeds/<tok>/sources.json`, `/feeds/<tok>/x/following.json`, subpath base URL `/sub/feeds/<tok>/all.opml`, bare base URL + explicit token, mismatched URL token vs explicit token (error), invalid schemes (`file://`, `javascript:`), missing token (error), and verifies returned error NEVER leaks raw token.
  - `TestFeedbackConnectorFetchManifestAndPollSourceFeed`: uses `httptest.Server` testing manifest fetch, 404/500 error token redaction (Review Focus #1), conditional `If-None-Match` -> `304 Not Modified`, JSON Feed item normalization tagging `SourceKind = kind` and falling back `Platform` to manifest `platform`, and 8 MiB size limit.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -race -count=1 ./internal/db/... ./internal/social/...`
  - Expected: FAIL (missing migration 009 and undefined `ParseFeedbackInput` / `FeedbackConnector`).
- [ ] **Step 3: Create `009_feedback_social_integration.sql`, update `internal/model/model.go` & `internal/social/connector.go`, and implement `internal/social/feedback.go`**
  - Reuse `normalizeJSONFeedItem`, `RedactFeedURL`, `extractFeedSecrets`, `redactFeedError`, and `fetchJSONFeed` from `internal/social/jsonfeed.go` (do not duplicate JSON Feed parsing!).
  - In `PollSourceFeed`, always construct request URL strictly from `baseURL + "/feeds/" + url.PathEscape(token) + "/" + url.PathEscape(platform) + "/" + url.PathEscape(slug) + ".json?limit=" + strconv.Itoa(limit)` (do not trust arbitrary cross-origin `json_url` hosts returned inside a manifest).
- [ ] **Step 4: Run tests to verify GREEN**
  - Run: `go vet ./... && go test -race -count=1 ./internal/db/... ./internal/social/... ./cmd/pg2sqlite/...`
  - Expected: PASS (exit 0).
- [ ] **Step 5: Commit Task 2**
  - Commit with message `Add migration 009, Feedback models, and FeedbackConnector`.

---

### Task 3: Edition SocialService Feedback Sync, Clustering Guards, API & App Wiring

**Repo:** `/home/jesse/git/new-feed-reader`
**Files:**
- Modify: `internal/service/social.go`, `internal/service/social_test.go`
- Modify: `internal/clustering/social.go`, `internal/clustering/social_test.go`
- Modify: `internal/api/handlers_social.go`, `internal/api/router.go`, `internal/api/handlers_social_test.go`
- Modify: `internal/app/app.go`, `internal/app/app_social_test.go`

**Interfaces:**
- Consumes: Task 2 `FeedbackConnector`, `ParseFeedbackInput`, `FeedbackCredentials`, `FeedbackSyncState`, `model.FeedbackDiscoveredSource`, `social_posts.source_kind`, `social_follows.source_key`.
- Produces:
  - `service.ConnectFeedbackInput`: `{ URL, Token, Label string; IncludeReposts, IncludeReplies *bool }`.
  - `service.SocialSourcePatch` field: `DisabledSources *[]string`.
  - `(s *SocialService) ConnectFeedback(ctx context.Context, in ConnectFeedbackInput) (model.SocialSource, error)`.
  - `(s *SocialService) EnsurePlatformLinkFeedTx(ctx context.Context, tx *db.Tx, platform string) (int64, error)` creating `edition://social-links/<plat>` (`kind='social'`, `paused=1`, assigned to `Social Links` category).
  - HTTP route `POST /api/social/sources/feedback` (session-gated via `auth.RequireSession`).
  - `SocialClusterer` admitting `source_kind IN ('following','list','mentions','replies','bookmarks','profile')` and bypassing reply-root guard for `mentions`/`replies`.

- [ ] **Step 1: Write failing tests across `internal/service/social_test.go`, `internal/clustering/social_test.go`, `internal/api/handlers_social_test.go`, and `internal/app/app_social_test.go`**
  - `TestConnectFeedbackAndPoll`:
    - Connects via tokenized `/feeds/<tok>/all.opml`, verifies `service_url` has zero token, `account_id` is normalized base URL, reconnecting updates token without creating duplicate rows, and per-platform link feeds (`X Links`, `Threads Links`, `LinkedIn Links`) + `Social Links` category are lazily provisioned.
    - Runs `RunPollTimeline`: verifies all 7 kinds (`following`, `list`, `mentions`, `replies`, `bookmarks`, `profile`, `search`):
      - `following` marks authors `is_followed=1` with `source_key="x/following"`, promotes links into `edition://social-links/x`.
      - `mentions` and `replies` bypass `IncludeReplies=false`, keep `is_followed=0`, promote links into `<plat> Links`, enqueue `JobKindSocialEmbedPost` for linkless posts, and surface inline in `GetVoices` even with `0` likes!
      - `bookmarks` skips 7-day publish-date cutoff; initial-backfill bookmarks >7d promote articles marked `is_read = true`, while subsequent newly captured bookmarks arrive `is_read = false`.
      - `search` promotes links and attaches URL matches, does NOT enqueue linkless `JobKindSocialEmbedPost`.
      - Partial failure (Review Focus #2): 1 sub-source returns 500 -> remaining sources still succeed, failing source's `last_error` in `discovered_sources` is redacted, no token leak.
      - Busy `X Following` timestamp does NOT drop a 4-day-old `LinkedIn Comments` item on initial poll (7-day per-source window) or subsequent polls.
    - Disabling `x/following` via `UpdateSource` with `DisabledSources` clears `is_followed` ONLY for X-only authors while keeping Threads/LinkedIn follows and all stored posts intact (Review Focus #4).
    - `allowNetworkVoices` stays `false` when Bluesky is `follows_only` even if Feedback is connected.
  - `TestSocialClustererCuratedFeedbackKinds` in `internal/clustering/social_test.go`: proves `loadPost` and `EmbedPost` admit non-followed `mentions`/`replies`/`bookmarks`/`profile`/`list` posts, bypass reply-root check for `mentions`/`replies`, and still reject `search` and muted authors.
  - `TestFeedbackSocialAPI` in `internal/api/handlers_social_test.go`: tests `POST /api/social/sources/feedback` (201, 400 on bad input, token redacted on upstream error), `PATCH /api/social/sources/{id}` with `disabled_sources`, and `GET /api/social/sources` returning `discovered_sources` without any token.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -race -count=1 ./internal/service/... ./internal/clustering/... ./internal/api/... ./internal/app/...`
  - Expected: FAIL (undefined `ConnectFeedback`, missing `source_kind` logic, 404 on `/api/social/sources/feedback`).
- [ ] **Step 3: Implement Task 3 changes across `service/social.go`, `clustering/social.go`, `api/handlers_social.go`, `api/router.go`, and `app/app.go`**
  - Keep `RunPollTimeline` clean by decomposing `runFeedbackPollTimeline` as a focused helper in `internal/service/social.go` (or `internal/service/social_feedback.go` so `social.go` stays manageable!).
  - In `ingestPosts`, promote new URLs into `EnsurePlatformLinkFeedTx(ctx, tx, plat)` (falling back to `edition://social-links` only if platform is empty), store `source_kind` in `social_posts`, and support optional `initialRead bool` for >7d initial-backfill bookmarks.
  - In `SocialService.DisconnectSource` and `UpdateSource`, use `source_key` in `social_follows` for accurate per-sub-source `recomputeFollowedTx`.
  - In `buildStoryVoicesSummary`, treat `source_kind IN ('list','mentions','replies','bookmarks','profile')` as inline-eligible (sorted after `is_followed=1` voices) without requiring `LikeCount >= 2`.
  - Register `"feedback": social.NewFeedbackConnector(...)` in `internal/app/app.go`.
- [ ] **Step 4: Run full backend verification**
  - Run: `go vet ./... && go test -race -count=1 ./internal/... ./cmd/...`
  - Expected: PASS (exit 0).
- [ ] **Step 5: Commit Task 3**
  - Commit with message `Add Feedback SocialService polling, clustering support, and API endpoint`.

---

### Task 4: First-Class Per-Platform Link Feeds in Streams, Mutations & Offline Sync

**Repo:** `/home/jesse/git/new-feed-reader`
**Files:**
- Modify: `internal/service/stream.go`, `internal/service/stream_test.go`
- Modify: `internal/service/mutations.go`, `internal/service/mutations_test.go`
- Modify: `internal/service/sync.go`, `internal/service/sync_test.go`

**Interfaces:**
- Consumes: Task 3 per-platform `feeds` rows (`kind = 'social'`, `url = 'edition://social-links/<plat>'`), `social_post_attachments`, `social_posts.ingest_origin`.
- Produces:
  - `service.SocialLinkPlatform(feedURL string) (string, bool)` helper (returns `<plat>, true` for `edition://social-links/<plat>`, `"", false` for legacy `edition://social-links` or HTTP URLs).
  - `GetSidebar`: returns visible `edition://social-links/<plat>` feeds (when platform has an active enabled source OR unread > 0) with accurate combined promoted + RSS-deduped non-backlink link unread counts; excludes legacy `edition://social-links`.
  - `GetStream(scope="feed", id=<plat_feed_id>)`: returns both promoted articles (`a.feed_id = id`) and RSS-deduped articles linked by non-muted non-backlink `<plat>` posts (both ranked and chrono).
  - `GetStream(scope="social")` and `sidebarSocialUnreadSQL`: consistent union across all platforms (excludes `backlink` and muted authors).
  - `MarkStreamRead(scope="feed", id=<plat_feed_id>)`: marks all matching promoted + RSS-deduped articles read globally.
  - `SyncSnapshot`: exports visible `edition://social-links/<plat>` feeds in `SyncResponse.Feeds` and populates `SyncArticle.SocialLinkPlatforms` for offline parity.

- [ ] **Step 1: Write failing tests in `stream_test.go`, `mutations_test.go`, and `sync_test.go`**
  - `TestStreamPerPlatformSocialLinkFeeds` (`stream_test.go`, Review Focus #3):
    - Create `edition://social-links/x` (`X Links`) and an RSS feed (`Techmeme`).
    - Attach an X `link` post to an existing Techmeme RSS article + promote a brand-new URL into `edition://social-links/x` + attach a Bluesky `backlink` post and a muted X author post to other RSS articles.
    - Assert `GetSidebar` includes `X Links` with `unread_count == 2` (NOT including the muted post or Bluesky backlink), hides legacy `edition://social-links`, and hides an empty disconnected `edition://social-links/linkedin` feed (while showing it if it still has unread > 0).
    - Assert `GetStream(scope="feed", id=xFeedID)` in both `ranked` and `chrono` returns BOTH the promoted article and the Techmeme RSS article.
    - Assert `GetStream(scope="social")` and `sidebar.SocialUnread` include RSS-deduped links from non-followed Feedback sources (`bookmarks`/`search`) while excluding Bluesky `backlink` matches.
  - `TestMarkStreamReadPerPlatformSocialLinkFeed` (`mutations_test.go`): calling `MarkStreamRead(ctx, "feed", xFeedID, ...)` marks both the promoted `edition://social-links/x` article AND the X-linked Techmeme RSS article read globally.
  - `TestSyncSnapshotPerPlatformSocialLinkFeeds` (`sync_test.go`): verifies `SyncResponse.Feeds` includes active `edition://social-links/x` (excluding legacy `edition://social-links`), and `SyncArticle.SocialLinkPlatforms` contains `["x"]` on the X-linked RSS article (excluding muted authors and `backlink` origin).
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -race -count=1 ./internal/service/... -run "TestStreamPerPlatformSocialLinkFeeds|TestMarkStreamReadPerPlatformSocialLinkFeed|TestSyncSnapshotPerPlatformSocialLinkFeeds"`
  - Expected: FAIL.
- [ ] **Step 3: Implement changes in `stream.go`, `mutations.go`, and `sync.go`**
  - Preserve all existing RSS isolation guarantees (`Poller`, `OPML`, `FeedService`, `health.feed_count` unchanged and verified by existing tests).
- [ ] **Step 4: Run full backend verification**
  - Run: `go vet ./... && go test -race -count=1 ./...`
  - Expected: PASS (exit 0).
- [ ] **Step 5: Commit Task 4**
  - Commit with message `Support first-class per-platform social link feeds in streams, mutations, and sync`.

---

### Task 5: Frontend API Client, Offline `localStream`, `FeedsSettingsPane` & `SocialSettingsPane`

**Repo:** `/home/jesse/git/new-feed-reader/web`
**Files:**
- Modify: `web/src/api/types.ts`, `web/src/api/client.ts`, `web/src/api/client.test.ts`
- Modify: `web/src/lib/localStream.ts`, `web/src/lib/localStream.test.ts`, `web/src/lib/offlineStore.ts`, `web/src/state/readerStore.ts`, `web/src/state/readerStore.test.ts`
- Create: `web/src/components/FeedsSettingsPane.tsx`
- Create: `web/src/components/SocialSettingsPane.tsx`

**Interfaces:**
- Consumes: Task 3/4 API routes (`POST /api/social/sources/feedback`, `PATCH /api/social/sources/{id}` with `disabled_sources`, `SyncArticle.social_link_platforms`).
- Produces:
  - `ConnectFeedbackInput`, `FeedbackDiscoveredSource`, `apiClient.connectFeedback(input)`.
  - `FeedsSettingsPaneProps` / `FeedsSettingsPane` component (RSS directory, category rail, drag-to-categorize, Add feed, inline Edit, Pause, Unsubscribe, OPML import/export, exposing `onRequestClose` / `hasNestedEscape` or imperative Escape hook).
  - `SocialSettingsPaneProps` / `SocialSettingsPane` component (Connected Feedback card with platform-grouped discovered-source checkboxes updating `disabled_sources`, one-step `Connect Feedback` form with auto-detected token or optional separate token disclosure, `Connect Bluesky`, collapsible `Connect another JSON Feed 1.1 URL`, Muted accounts; NO dead `Show inline on desktop` control).
  - Offline `localStream.ts` matching `edition://social-links/<plat>` feeds via `article.feed_id === query.id || article.social_link_platforms?.includes(plat)` and consistent offline `scope === 'social'`.

- [ ] **Step 1: Write failing tests in `web/src/api/client.test.ts`, `web/src/lib/localStream.test.ts`, and `web/src/state/readerStore.test.ts`**
  - `client.test.ts`: tests `apiClient.connectFeedback(...)` hitting `POST /api/social/sources/feedback` and `apiClient.updateSocialSource(id, { disabled_sources: ['x/bookmarks'] })`.
  - `localStream.test.ts`: tests offline `scope: 'feed'` targeting an `edition://social-links/x` feed matches BOTH promoted articles and RSS articles with `social_link_platforms: ['x']`, and offline `scope: 'social'` matches `social_link_platforms.length > 0`; verifies marking read decrements both RSS and `X Links` unread counts cleanly.
- [ ] **Step 2: Run targeted vitest to verify RED**
  - Run: `npm test -- src/api/client.test.ts src/lib/localStream.test.ts`
  - Expected: FAIL.
- [ ] **Step 3: Implement API client/types, offline `localStream.ts`/`offlineStore.ts`/`readerStore.ts`, `FeedsSettingsPane.tsx`, and `SocialSettingsPane.tsx`**
  - Use strictly semantic design tokens (`bg-canvas`, `bg-surface`, `text-ink`, `text-muted`, `border-border`, `bg-cobalt-fill`, etc.) so `darkModeAudit.test.ts` passes with zero violations.
  - Ensure all buttons/inputs/toggles keep `min-h-[44px]` on mobile and zero emdashes in UI text.
- [ ] **Step 4: Run vitest + typecheck**
  - Run: `npm run typecheck && npm test -- src/api/client.test.ts src/lib/localStream.test.ts src/state/readerStore.test.ts`
  - Expected: PASS (exit 0).
- [ ] **Step 5: Commit Task 5**
  - Commit with message `Add Feedback client, offline social link feeds, and Feeds/Social settings panes`.

---

### Task 6: Unified `SettingsModal`, Sidebar & App Integration, Tests & Changelog

**Repo:** `/home/jesse/git/new-feed-reader`
**Files:**
- Modify: `web/src/components/SettingsModal.tsx`
- Modify: `web/src/components/Sidebar.tsx`
- Modify: `web/src/App.tsx`
- Delete: `web/src/components/FeedManagerModal.tsx`
- Modify: `web/src/components/SettingsModal.test.tsx`, `web/src/components/Sidebar.test.tsx`, `web/src/components/SocialSourcesPanel.test.tsx`, `web/src/App.test.tsx`, `web/src/components/darkModeAudit.test.ts`
- Modify: `CHANGELOG.md`

**Interfaces:**
- Consumes: Task 5 `FeedsSettingsPane`, `SocialSettingsPane`, `apiClient.connectFeedback`.
- Produces:
  - Unified `SettingsModal` (`aria-label="Settings"`) with 7 tabs (`feeds`, `social`, `ux` ("Reading"), `prompts`, `capture`, `account`, `releases`), `initialTab?: SettingsTab`, `initialEditFeedId?: number | null`, `initialAddFeedOpen?: boolean`.
  - Desktop (`md:`) left vertical navigation rail + mobile/Duo (`< md`) horizontally scrollable single-row tab strip (`overflow-x-auto no-scrollbar`, `min-h-[44px]`).
  - `Sidebar`: single `Settings` button in footer (removes separate `Manage feeds` button); quick `+` button next to `Feeds` heading opening `Settings -> Feeds` with Add feed open.
  - `App.tsx`: single `settingsOpen` state replacing `feedManagerOpen` + `settingsOpen`; active RSS feed `Edit` opens `Settings` to `'feeds'` with `initialEditFeedId`; active `kind === 'social'` feed hides RSS `Edit`/`Unsubscribe` and renders `Social settings` opening `Settings` to `'social'`.

- [ ] **Step 1: Write/migrate failing tests in `SettingsModal.test.tsx`, `Sidebar.test.tsx`, `SocialSourcesPanel.test.tsx`, `App.test.tsx`, and `darkModeAudit.test.ts`**
  - Add `components/FeedsSettingsPane.tsx` and `components/SocialSettingsPane.tsx` to `darkModeAudit.test.ts` (and remove `FeedManagerModal.tsx`).
  - Verify `SettingsModal` renders all 7 tabs (`Feeds`, `Social`, `Reading`, `Prompts`, `Capture`, `Account`, `Releases`), opens directly to `Feeds` when `initialTab="feeds"` / `initialEditFeedId` is set, opens directly to `Social` when `initialTab="social"`, preserves nested Escape behavior in `Feeds` and `Social`, and guards unsaved prompt drafts when switching away from `Prompts` (Review Focus #5).
  - Verify `SocialSourcesPanel.test.tsx` tests one-step `Connect Feedback` (tokenized URL and separate token flow), discovered sources per-platform toggle (`disabled_sources`), collapsible generic JSON Feed disclosure, and absence of dead `Show inline on desktop` checkbox.
  - Verify `Sidebar.test.tsx` confirms ONE `Settings` button in the sidebar footer (no duplicate `Manage feeds` button), `+` button next to `Feeds` heading triggers feed add in Settings, and per-platform social link feeds render inside the `Social Links` category with unread counts.
  - Verify `App.test.tsx` confirms quick `Edit` on an RSS feed opens `Settings` to `Feeds` in edit mode, viewing a `kind === 'social'` feed (`X Links`) hides `Edit`/`Unsubscribe` and shows `Social settings` opening `Settings` to `Social`, and reader hotkeys stay inert while `Settings` is open.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `npm test`
  - Expected: FAIL.
- [ ] **Step 3: Implement unified `SettingsModal.tsx`, `Sidebar.tsx`, `App.tsx`, delete `FeedManagerModal.tsx`, and add a clear `Unreleased` entry to `CHANGELOG.md`**
  - Verify zero emdashes in all modified TSX/TS/MD copy.
- [ ] **Step 4: Run full frontend + embedded Go build verification**
  - Run in `/home/jesse/git/new-feed-reader/web`: `npm run typecheck && npm test && npm run build`
  - Run in `/home/jesse/git/new-feed-reader`: `go vet ./... && go test -race -count=1 ./... && CGO_ENABLED=0 go build -tags embed_ui ./...`
  - Expected: ALL PASS (exit 0).
- [ ] **Step 5: Commit Task 6**
  - Commit with message `Merge Manage feeds into unified Settings modal with native Feedback setup`.
