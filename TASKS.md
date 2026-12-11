# TASKS.md

## Social link readability gate (2026-12-10)

Shipped via `feature/social-link-readability-gate` / PR #4 (spec + plan in `docs/superpowers/2026-12-10-social-link-readability-gate*`): social links only become collected entries when they pass a static deny list at ingest plus an AI readability decider at hydrate (`social_link_readability` prompt, `EDITION_LINK_READABILITY_THRESHOLD`); a one-time `app_settings`-flagged backfill scrubbed existing noise, and offline full-sync prunes removed promotions.

Residual limitations worth surfacing: the backfill's AI re-judge covered unread links only (read legacy noise stays but no longer accrues); the decider binds to the global `EDITION_DECIDER_MODEL` (Jev here, no per-gate model selection); upstream (obra/edition) interaction remains gated on the operator's decision.
