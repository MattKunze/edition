# Social Link Readability Gate Implementation Plan

**Date:** 2026-12-10
**Spec:** `docs/superpowers/specs/2026-12-10-social-link-readability-gate-design.md`
**Repo:** `MattKunze/edition` (fork); branch `feature/social-link-readability-gate`
**Status:** Ready for operator approval (builder-checked against the current tree)

## Global Constraints

- Follow `AGENTS.md` conventions: pure-Go SQLite (`CGO_ENABLED=0`), zero lint warnings, dated `CHANGELOG.md` entry, no emdashes in user-facing copy.
- No schema migration: the gate reads existing columns; the backfill uses `app_settings` as its one-time flag.
- The deny rules live in exactly one Go function reused by ingest and backfill.
- Fail open on decider infrastructure errors; never assess `is_saved` or non-social articles.
- All decider access mirrors `internal/clustering/social.go`: `PromptResolver` for the effective prompt, `Decider.Decide(ctx, model, state, prompts)` returning calibrated probabilities.

## Review Focus

- Deny-list contents (spec section 1) and the placement of the ingest check inside the no-existing-article branch so commentary attachment to existing articles is preserved.
- Default prompt wording and the 0.65 threshold.
- Delete-on-verdict semantics (cascade) and the offline prune extension.

## File Map

| File | Change |
|---|---|
| `internal/social/links.go` | New: `IsNonContentLinkURL` |
| `internal/social/links_test.go` | New: deny-rule truth table |
| `internal/service/social.go` | Ingest: skip promotion of denied URLs |
| `internal/service/social_test.go` | Ingest filter cases |
| `internal/service/social_gate.go` | New: `LinkReadabilityGate` (`AssessArticle`, delete-on-verdict) |
| `internal/service/social_gate_test.go` | New: gate unit tests incl. cascade + fail-open |
| `internal/model/prompts.go` | New `PromptSocialLinkReadability` spec |
| `internal/model/prompts_test.go` | Spec registry coverage (if the existing test enumerates keys, extend it) |
| `internal/config/config.go` | `LinkReadabilityThreshold` (`EDITION_LINK_READABILITY_THRESHOLD`, default 0.65) |
| `internal/config/config_test.go` | Threshold parsing/default |
| `internal/app/app.go` | Wire gate; hydrate-handler assess/keep branch; backfill startup + job handler |
| `internal/app/app_social_test.go` | End-to-end gate behavior with stub decider; backfill test |
| `internal/jobs/jobs.go` | New job kind constant (follow `KindEmbed` naming) |
| `web/src/lib/offlineStore.ts` | Prune rule includes `feed_kind === 'social'` |
| `web/src/lib/offlineStore.test.ts` | Prune/retain tests |
| `README.md` | Env var table row |
| `CHANGELOG.md` | Dated entry |

## Task 1: Static deny helper and ingest gate

1. `internal/social/links.go`: `IsNonContentLinkURL(raw string) bool`.
   - Parse with `net/url`; empty/invalid/non-http(s) input returns false (never the only filter; `safeHTTPURL` already guards scheme).
   - Extension match on `strings.ToLower(u.Path)` suffix after `path.Ext`; host match via lowercase hostname against the spec's host sets, subdomain suffix allowed; `store.`/`shop.` leftmost-label rule.
   - Single exported function, package-level slices/maps, no config plumbing.
2. `internal/social/links_test.go`: table-driven: every extension; every host (plus `www.`, `m.`, deep subdomains); `store.ironcircus.com`; passthrough cases (PDF, `storage.courtlistener.com`, unknown host, extension-less, query-bearing GIF URL matches because path ends in `.gif`).
3. `internal/service/social.go` `ingestItemsTx`: inside the `db.ErrNoRows` branch, after computing `canonical`/`safe` and before the `eligible` check, add:
   `if social.IsNonContentLinkURL(link.URL) { continue }`.
4. `internal/service/social_test.go`: extend the ingest fixtures: a post with a klipy GIF link and an article link; assert only the article is promoted; assert a denied URL that matches an **existing** article still creates the attachment row.

## Task 2: Prompt, config, gate, hydrate hook

1. `internal/model/prompts.go`: add `PromptSocialLinkReadability = "social_link_readability"`, default prompt text per spec, output contract `System One boolean decision probability via djev.`, appended last in `defaultPromptSpecs`.
2. `internal/config/config.go` + test: `LinkReadabilityThreshold`, env `EDITION_LINK_READABILITY_THRESHOLD`, default `0.65`, following `TopicDecideThreshold`.
3. `internal/service/social_gate.go`:
   - `type LinkReadabilityGate struct` with `NewLinkReadabilityGate(d *db.DB, decider model.Decider, prompts model.PromptResolver, model string, threshold float64)`.
   - `AssessArticle(ctx, articleID) (bool, error)`: single query joining `feeds` for kind + article fields (`url`, `title`, `source_meta`, `extracted_text`, `extraction_status`, `is_saved`); `ErrNoRows` maps to `(true, nil)` no-op; non-social or saved maps to `(true, nil)`; resolve prompt (default fallback if resolver nil or errors); build state (URL, domain, title, description from `source_meta`, extraction status, first 1200 chars of extracted text); single-question prompts map `{"readable": instruction}`; `keep = score >= threshold`; on `keep=false` run `DELETE FROM articles WHERE id = ?` (cascade) and return `(false, nil)`.
4. `internal/app/app.go`:
   - Build the gate in `app.New` when `aiReady` (nil otherwise) and register it on `App` (new field, e.g. `linkGate *service.LinkReadabilityGate`).
   - `KindHydrate` handler: after `HydrateArticle`, if `a.linkGate != nil` assess; on keep enqueue `KindEmbed` as today; on remove return nil without embedding. Treat "article vanished" (gate no-op on missing row) as success. Decider infra errors: log, keep, proceed to embed (fail open).
5. Tests (`internal/service/social_gate_test.go`, `internal/app/app_social_test.go`): stub decider returning configurable probabilities (follow `appSocialDecider`).
   - Below-threshold social article is deleted; `social_post_attachments`, `article_topics` rows gone (cascade proof).
   - Saved article and RSS article untouched regardless of score.
   - Decider error keeps the article.
   - Kept article enqueues `KindEmbed`; removed article does not.
   - Prompt override via stored `prompt_overrides` row is used (mirror the prompts service test setup if one exists).

## Task 3: Offline PWA prune

1. `web/src/lib/offlineStore.ts`: extend the full-sync prunable condition to `feed_kind === 'social'` (after the existing `is_saved`/manual checks).
2. `web/src/lib/offlineStore.test.ts`: full-sync snapshot without social article X prunes X from the article store and any cached stream records; a snapshot where X is `is_saved` retains it.

## Task 4: One-time backfill

1. `internal/app/app.go` startup (after handler registration, before serving):
   - Guarded by `app_settings` key `social_link_noise_backfill_v1` via `INSERT OR IGNORE`-style claim (single-user single-process; a failed run must not be marked done on error).
   - Static pass: `DELETE` loop or single pass selecting `kind='social'` article IDs, deleting those with `IsNonContentLinkURL(url)`. Log the count.
   - If `aiReady`: enqueue one `KindSocialReadabilityBackfill` job.
2. New job kind + handler: query unread `kind='social'` articles in ID order with `id > cursor`, up to 25 per batch; run `AssessArticle` for each; enqueue the next batch with the advanced cursor; stop when none remain. Handler no-ops when the gate is nil (`!aiReady`).
3. Tests: seed a DB with legacy noise (klipy URL), a dame.is URL, a saved noise URL, a real article; run backfill; assert static noise deleted, saved noise kept, real kept; with stub decider below-threshold on dame.is, unread dame.is deleted after the job drains.

## Task 5: Docs, changelog, full verification

1. `README.md`: env var table row for `EDITION_LINK_READABILITY_THRESHOLD`.
2. `CHANGELOG.md`: new `## 2026-12-10: Social link readability gate` heading (or today's heading if one exists) with Added/Changed bullets per the repo format.
3. Verification, in order:
   - `go vet ./...`
   - `go test -race -count=1 ./...`
   - `npm --prefix web run typecheck`
   - `npm --prefix web test -- --run`
   - `npm --prefix web run build`
   - `npm --prefix web test -- --run src/lib/changelog.test.ts`
   - `CGO_ENABLED=0 go build -tags embed -o edition ./cmd/edition`
4. File the fork issue (problem statement + live-DB data table from the spec) if not already filed; PR body references the issue, spec, and plan; note that upstreaming is deferred pending operator decision.

## Sequencing

Tasks 1 and 2 are independent enough to land as separate commits but ship as one PR; Task 3 anytime; Task 4 after 2 (uses the gate); Task 5 last. Suggested commit order: deny helper + ingest gate, prompt/config/gate + hydrate hook, offline prune, backfill, docs/changelog.
