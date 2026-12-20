# APP.md

This is a fork of [obra/edition](https://github.com/obra/edition), the
self-hosted single-user RSS/Atom feed reader. Upstream stays the source of
truth: this fork tracks upstream `main` via deliberate merges and carries a
small set of local patches on top (the fork-only commits past the upstream
merges; `CHANGELOG.md` records what each one does).

The fork exists to serve our deployed instance. Planning for that
deployment — patch policy, deploy concerns, local roadmap — lives in the
homelab repo's service entry for this service (`services/edition`), not
here. This repo stays thin and upstream-facing.
