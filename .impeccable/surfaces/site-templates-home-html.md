---
version: 1
slug: "site-templates-home-html"
primary_target: "site/templates/home.html"
related_targets: ["site/templates/setup.html"]
---

# Edition marketing site

Build a standalone static marketing site for someone deciding whether to self-host Edition. Keep the reader at `/` on existing installations. Open directly with what Edition does and show the real dated Front Page above the fold, followed by a plain-language tour of live product captures and clear human and agent setup paths.

## Direction contract

**Thesis.** A calm, modern product-first editorial showcase in Edition's own light gallery visual world. Visitors immediately see the Front Page and understand how Edition tames heavy RSS reading before opening the setup guide.

**Own-world.** Cool paper (`#fcfdfd`), subtle stone surfaces (`#f6f7f9`), crisp hairline rules (`#e4e7ec`), near-black ink (`#111318`), Edition cobalt (`#1d4ed8`), and self-hosted `Newsreader` paired with `Inter`.

**Story.** Lead with the Front Page, tour multi-source briefings, inline full-text reading, custom topic previews, Read It Later, and feed management, explain honest relevance tuning with chronological fallback and keyboard speed, show the offline mobile PWA, outline single-container SQLite self-hosting with passkeys, and close with Docker Compose setup and `llms.txt`.

**First viewport.** Single-line sticky header with Edition wordmark; centered full-width display headline, one concise sentence, single primary CTA to `setup/` (plus quiet `llms.txt` agent link), rising above a wide framed desktop capture of Edition's Front Page.

**Finish.** Inspect desktop (`1440x900`) and mobile (`390x844`) rendered captures under both `/` and `/edition/`. Credit self-hosted typefaces and live public-feed captures in `site/static/CREDITS.md`.

## Deliverables and boundaries

Generate `/setup/` from `docs/setup.md` with Goldmark and serve `llms.txt` as plain text at the site root. Keep all internal links and assets relative and self-hosted. Progressive JS lives in one local deferred file (`assets/edition.js`) while static HTML remains complete and navigable without scripts. No buzzword branding ("attention firewall" or "Techmeme"), no Twitter/Threads promises, and no changes to the reader app or live private deployment.
