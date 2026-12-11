# Social Link Readability Gate: Deterministic Deny + AI Decider

**Date:** 2026-12-10
**Repo:** `MattKunze/edition` (fork of `obra/edition`); branch `feature/social-link-readability-gate`
**Status:** Ready for operator approval

## Intent and Why

Social Links promotes **every** outbound web link shared by a followed account into a first-class per-platform feed (`Bluesky Links`, `X Links`, ...), then runs the full article pipeline on it: hydrate, embed, cluster, **topic-assign**, rank. Nothing filters for whether the link actually has content to read. The result is noise:

- Reaction GIFs shared through GIF-picker apps become entries (e.g. a `static.klipy.com/...gif` card titled "Adventure Time: Time To Learn!") and get topic-filed under *Books, Film & Pop Culture* from their link-card title alone.
- Facet links to interactive app pages (e.g. `dame.is/creating/ratioed/47`, a social game) become entries even though there is nothing to read.
- Donation pages, store product pages, photo pages, and video watch pages all flow through the same path.

Live data from the running instance (1,120 promoted social links across the legacy `edition://social-links` bucket and the current `Bluesky Links` feed):

| Category | Count | Example hosts |
|---|---|---|
| Direct media files | 23 | `static.klipy.com` (.gif) |
| Video watch pages | 81 | `youtube.com`, `youtu.be` |
| Photo pages | 72 | `flic.kr`, `flickr.com`, `instagram.com` |
| Fundraising / store | 43 | `ko-fi.com`, `gofundme.com`, `patreon.com`, `amazon.com`, `store.*` |
| Event / RSVP pages | 8 | `atmo.rsvp`, `lu.ma` |
| Readable articles & documents | ~893 | news, blogs, `storage.courtlistener.com` PDFs |

Of the 18 entries currently in `Bluesky Links`: ~6 are noise (GIF, three `dame.is` game links, a ko-fi page, a flickr photo), 3 are paywalled but real articles (WSJ 401, WaPo timeout, NYT 403), and 9 are solid. The noise classes defeat naive fixes: the `dame.is` pages hydrate `ok` with ~1.9 KB of extracted text, and the ko-fi page extracts ~1.1 KB, so an extraction-status or text-length gate cannot separate them from real short articles.

The operator's intent is inverted promotion logic: **a social link only becomes a collected entry if it passes a gate confirming the referenced content is worth aggregating** ("Read all your feeds without drowning in them"). This spec adds two gate layers plus a one-time backfill. Paywalled links that fail hydration stay (they are real content); links to documents stay (documents are explicitly useful even when extraction skips them).

## Goals, Non-Goals, and Anti-Goals

### Goals
- Stop promoting links that point at non-reading content: media files, video watch pages, photo pages, fundraising/store pages, event pages, and links to posts on other social platforms.
- Gate the residual (interactive pages, unlisted stores, unknown junk) with a cheap AI yes/no **readability decider** that runs once per promoted link, using the title, domain, card description, and extracted text.
- One-time backfill: apply the static rules to all existing `kind='social'` articles (including the hidden legacy bucket, which still surfaces via the Social scope and topic streams) and re-judge unread social entries with the decider.
- Apply both layers at the single service choke point so every platform benefits: Bluesky timeline, Feedback (X/Threads/LinkedIn), and JSON Feed push.
- Expose the decider question as an overridable prompt under **Settings -> Prompts** (existing mechanism, no new UI).
- Fail open: transient decider/API errors keep the article; only a confident negative verdict removes it.
- When no AI is configured (`aiReady == false`), the decider gate is a no-op and promotion behaves exactly as today.

### Non-Goals
- No new settings UI (the prompt is user-overridable through the existing Prompts pane; the threshold is an env var).
- No change to RSS/Atom/manual feed ingestion: feeds the user subscribes to keep their own semantics.
- No filtering of documents: PDFs and other non-HTML documents pass both layers (readability extraction already skips them; the decider judges them from title/domain).
- No per-domain mute or curation UI in this pass.
- No change to linkless post clustering, backlink search, or commentary attachment behavior.
- No upstream (obra/edition) PR: this ships to the fork; upstreaming is explicitly deferred pending operator decision.

### Anti-Goals
- Never delete saved articles (`is_saved = 1`) or manual-feed articles; the gate only touches `kind='social'` promotion.
- Never block a social post's commentary attachment to an *existing* article: sharing a YouTube video that also appears in a subscribed RSS feed still attaches the post to that article; the gate only blocks **creating** new article rows.
- Never duplicate the deny rules in two places (SQL and Go): one Go helper is the single source of truth for ingest and backfill.
- Never assume a particular decider model's quirks in the default prompt: upstream users run `pplx-decider-v1.3`/`djev`/`clairic-flash`, the operator's instance runs `jev-1.14`; the prompt states judgment criteria only.

## Constraints

- **Decider infrastructure:** one global `EDITION_DECIDER_MODEL` is wired into all decider consumers today; the gate binds to it (the operator's instance already runs Jev for every decider call). Per-task calibration follows the existing threshold pattern (`EDITION_STORY_DECIDE_THRESHOLD` 0.70, `EDITION_TOPIC_DECIDE_THRESHOLD` 0.65, social clustering 0.72).
- **Delete is safe at the schema level:** every child table referencing `articles(id)` (attachments, topics, cluster members, embeddings, scores, feedback) declares `ON DELETE CASCADE`; `DELETE FROM articles WHERE id = ?` is the established removal path (saved deletes).
- **Offline PWA:** the IndexedDB full-sync prune currently removes only `is_saved`/`feed_kind === 'manual'` articles absent from the authoritative set, so a server-side deletion of a social article would linger offline until extended.
- **Job queue:** hydrate runs as `KindHydrate` and enqueues `KindEmbed` on success; a new self-chaining job kind is needed for the bounded backfill re-judge.
- **AI spend:** the operator's AI budget is a subscription allowance; the gate must add ~one small decider call per promoted link (tens per day), and the backfill re-judge must be bounded.

## Approaches Considered

1. **Chosen: static deny at ingest + decider gate at hydrate + bounded backfill.**
   - *Pros:* the deterministic layer catches ~227 of the observed junk with zero cost and stops the entire downstream pipeline (no article row, no hydrate, no embed, no topic-assign); the decider layer catches text-bearing non-content (games, donation pages) that URL rules cannot express; both layers are cheap and reviewable; paywalls survive.
   - *Trade-off:* entries exist briefly (ingest until hydrate completes, seconds to minutes) before the decider removes rejects; the default prompt and threshold are judgment calls surfaced for review.
2. **Rejected: extraction-status/text-length gate only.**
   - *Why rejected:* `dame.is` extracts ~1.9 KB, ko-fi ~1.1 KB, gofundme ~4 KB, all `ok`; the klipy GIF already extracts `skipped` and is still kept today. A length threshold low enough to drop ko-fi also drops real short notes, and a threshold that keeps paywalled `failed` articles cannot see the difference between "403 paywall" and "media file" without the decider's judgment.
3. **Rejected: per-domain mute curation UI.**
   - *Why rejected:* only learns after the operator sees each noise source once; adds a settings surface; the decider automates the same judgment. May be worth adding later if the decider misfires on a recurring source.
4. **Rejected: structured LLM classification (richer output).**
   - *Why rejected:* the judgment is binary; the System One decider is the established cheapest model class for exactly this shape (see `social_story_match`); a full LLM call per link multiplies cost for no user-visible benefit.
5. **Rejected: pre-promotion synchronous fetch + classify inside the ingest transaction.**
   - *Why rejected:* ingest polls run inside a write transaction against SQLite's single write connection; adding a page fetch plus an AI round-trip there blocks every other writer for seconds per link, and the fetched page would be discarded and re-fetched by the hydrator moments later. The existing hydrate hook is the natural post-fetch choke point.

## Architecture and Detailed Design

### 1. Static deny rules (ingest-time, zero cost)

New file `internal/social/links.go`:

```go
// IsNonContentLinkURL reports whether raw points at media or other
// non-reading destinations that must never be promoted into articles.
func IsNonContentLinkURL(raw string) bool
```

Rules, evaluated on the parsed URL:

- **Path extension** (query/fragment stripped, case-insensitive): `gif jpg jpeg png webp avif svg bmp ico mp4 webm mov avi mkv mp3 wav ogg m4a aac flac`.
- **Host match** (exact host or any subdomain): video `youtube.com youtu.be vimeo.com twitch.tv streamable.com tiktok.com`; photo `flic.kr flickr.com instagram.com`; fundraising/store `ko-fi.com gofundme.com patreon.com etsy.com amazon.com amazon.co.uk amazon.de amazon.ca amazon.fr amzn.to` plus any host whose leftmost label is `store` or `shop`; events `atmo.rsvp lu.ma partiful.com eventbrite.com`; other social platforms `x.com twitter.com threads.net threads.com` (mirrors the connector's existing `bsky.app`/`bsky.social` self-social block).
- Documents (`pdf`, `epub`, ...) and unknown hosts pass through to the decider.

Applied in `ingestItemsTx` (`internal/service/social.go`), **inside the no-existing-article branch** (after the article lookup returns no rows, before the eligibility check): a denied URL is skipped without creating an article, while a URL that already matches an existing article (RSS or previously promoted) still attaches the post as commentary.

### 2. AI readability decider (hydrate-time)

- New prompt key `social_link_readability` registered in `internal/model/prompts.go` `defaultPromptSpecs` (appears automatically under **Settings -> Prompts**), output contract matching the decider pattern. Draft default prompt:
  > Given the URL, title, and extracted text of a web page shared on social media, return true if the page is primarily readable written content such as a news article, essay, blog post, report, or document, rather than a media file, video, photo gallery, app, game, store product, donation or fundraising page, event listing, social profile, or other page with nothing substantial to read.
- New `internal/service/social_gate.go`: `LinkReadabilityGate{db, decider, prompts, model, threshold}` with `AssessArticle(ctx, articleID) (keep bool, err error)`:
  - Loads the article joined to its feed; returns `keep=true` immediately unless `feeds.kind = 'social'` and `articles.is_saved = 0` (saved and non-social articles are never assessed).
  - Builds the decider `state` from URL, domain, title, card description, extraction status, and the first ~1200 chars of extracted text; resolves the effective prompt via `PromptResolver` (operator override wins).
  - Calls `decider.Decide(ctx, model, state, {"readable": prompt})`; `keep = scores["readable"] >= threshold`. Infra errors return `keep=true` (fail open) with the error surfaced for logging.
  - `keep=false` deletes the article row; `ON DELETE CASCADE` cleans attachments, topics, cluster members, embeddings, scores, and feedback.
- Wiring (`internal/app/app.go`): constructed in `app.New` (only when `aiReady`) and called from the `KindHydrate` handler after `HydrateArticle`: assess, and only enqueue `KindEmbed` when kept. A missing article (already deleted, or a stale re-hydrate) is a no-op success. Threshold from new config field `LinkReadabilityThreshold`, env `EDITION_LINK_READABILITY_THRESHOLD`, default `0.65`.
- **Hydration failures are still assessed** from title/domain/description alone: WSJ/NYT links read as news, a 404 game page does not. The klipy GIF never reaches this point (static deny).

### 3. Offline PWA sync prune

`web/src/lib/offlineStore.ts` full-sync prune extends the prunable condition:

```ts
const prunable =
  record.article.is_saved ||
  record.article.feed_kind === 'manual' ||
  record.article.feed_kind === 'social'
```

Deleted promoted links then disappear from IndexedDB (and cached stream rows) on the next full sync; saved social links are still retained by the `is_saved` guard. Delta syncs do not carry deletions; a removed link lingers offline at most until the next full sync.

### 4. One-time backfill

- **Static pass** (runs at startup, no AI): scan all `kind='social'` articles, delete rows whose URL matches `IsNonContentLinkURL`. Covers the legacy bucket (~227 expected) and the current feeds.
- **AI re-judge pass** (queue job, only when `aiReady`): a new job kind processes **unread** `kind='social'` articles (the noise that still pollutes triage; already-read legacy rows are left alone) through `AssessArticle` in batches, self-enqueueing with a cursor until exhausted.
- Both passes run once, guarded by an `app_settings` flag (`social_link_noise_backfill_v1`, `INSERT OR IGNORE` pattern as used by the session secret).

### 5. Configuration & docs

- `EDITION_LINK_READABILITY_THRESHOLD` (default 0.65) added to `internal/config` and the README env table.
- `CHANGELOG.md` dated entry per repo convention.

## Explicit Calls Made (Not Specified by Partner, Reviewable)

- The deny host list includes other social platforms (`x.com`, `twitter.com`, `threads.net`, `threads.com`), consistent with the existing `bsky.app` block.
- The `store.`/`shop.` leftmost-label rule denies any host like `store.ironcircus.com`.
- Removal is deletion, not a hidden flag: no schema additions, and cascade-cleaned children keep streams, sync, and ranking consistent.
- Entries may exist briefly (ingest until hydrate + decider, typically under a minute) before rejects are deleted; delta-synced offline clients see them vanish at the next full sync.
- Backfill AI scope is unread-only to bound decider spend; read legacy noise stays but no longer accrues.
- Default threshold 0.65, mirroring `TopicDecideThreshold`; tunable via env.
- The gate binds to the global decider model (Jev on the operator's instance) rather than introducing a per-gate model env var; if calibration differs across models, the threshold absorbs it.

## Left to the Builder

- Final default-prompt wording pass (criteria above; keep it one instruction, no model-specific quirks).
- Log line when the gate removes a link (URL + score) for operator auditability.
- Test fixture details: a stub decider following `app_social_test.go`'s `appSocialDecider` pattern.

## Verification Criteria

- `go vet ./...` clean; `go test -race -count=1 ./...` passes with new tests:
  - `internal/social`: deny-rule truth table (extensions, host suffixes, subdomains, `store.*` labels, passthrough for PDFs/unknown hosts, query-bearing GIF URLs).
  - `internal/service`: ingest skips promotion for denied URLs but still attaches posts to pre-existing articles; gate keeps saved/non-social articles untouched; gate deletes below-threshold social articles with cascade (attachments/topics rows gone); decider error fails open.
  - `internal/app`: end-to-end poll with a fake decider: klipy link never promotes; dame.is-style link promotes then is deleted after hydrate; kept link enqueues `KindEmbed`; backfill job deletes seeded legacy noise.
  - `internal/config`: threshold env parsing/default.
- `npm --prefix web run typecheck`, `npm --prefix web test -- --run` (including an `offlineStore` test proving social articles absent from a full sync are pruned and saved ones retained), `npm --prefix web run build`.
- `CGO_ENABLED=0 go build -tags embed -o edition ./cmd/edition` builds.
- `CHANGELOG.md` parses (`changelog.test.ts`) with the new entry.
- Manual spot check against the live volume (read-only copy): after deploy, `Bluesky Links` contains no klipy/dame.is/ko-fi rows.
