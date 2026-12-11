# TASKS.md

## Social link readability gate (2026-12-10)

Branch: `feature/social-link-readability-gate`
Spec: `docs/superpowers/specs/2026-12-10-social-link-readability-gate-design.md`
Plan: `docs/superpowers/plans/2026-12-10-social-link-readability-gate.md`

### In progress

- [agent] Spec + plan drafted, awaiting operator approval before issue filing and implementation.

### Done

- [agent] Live-DB noise audit (read-only snapshot of the homelab volume): 1,120 promoted links, ~227 static junk, dame.is/ko-fi class defeats extraction-based gates; both user-cited examples decoded.

### Known limitations

- Backfill AI re-judge covers unread social articles only (decider spend bound).
- Removed links linger on offline clients until the next full sync.
- Upstream (obra/edition) interaction is gated on the operator's explicit decision.
