# TASKS.md

## Social link readability gate (2026-12-10)

Branch: `feature/social-link-readability-gate`
Spec: `docs/superpowers/specs/2026-12-10-social-link-readability-gate-design.md`
Plan: `docs/superpowers/plans/2026-12-10-social-link-readability-gate.md`

### In progress

- [agent] Branch pushed, PR open against the fork; awaiting operator review and merge.

### Done

- [agent] Live-DB noise audit (read-only snapshot of the homelab volume): 1,120 promoted links, ~227 static junk, dame.is/ko-fi class defeats extraction-based gates; both user-cited examples decoded.
- [agent] Fork issue #3 filed with problem statement and live data; upstream interaction explicitly gated on operator decision.
- [agent] Spec + plan approved and committed (`docs/superpowers/`).
- [agent] Static deny filter at social ingest (`internal/social/links.go`, applied in `ingestItemsTx`; preserves commentary attachment to existing articles).
- [agent] AI readability gate at hydrate (`internal/service/social_gate.go`, `social_link_readability` prompt, `EDITION_LINK_READABILITY_THRESHOLD`, fail-open, deletes below-threshold social promotions before embed/topic).
- [agent] Offline PWA prune for removed social promotions (memory + IndexedDB stores).
- [agent] One-time backfill: static pass at boot plus chained `social_readability_backfill` re-judge of unread promotions, guarded by `app_settings` flag.
- [agent] Verification: `go vet` clean; `go test -race -count=1 ./...` 16 packages pass (race needs a C compiler; ran under `nix shell nixpkgs#gcc`); web typecheck + 701 tests + build pass; `changelog.test.ts` 17 pass; embedded binary builds.

### Known limitations

- Backfill AI re-judge covers unread social articles only (decider spend bound); already-read legacy noise stays but no longer accrues.
- Removed links linger on offline clients until the next full sync.
- The decider gate binds to the global `EDITION_DECIDER_MODEL` (Jev on the homelab instance); no per-gate model selection.
- Upstream (obra/edition) interaction is gated on the operator's explicit decision.
