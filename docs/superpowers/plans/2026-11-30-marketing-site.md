# Edition marketing site implementation plan

> **For agentic workers:** Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Show an actual reading experience and offer working installation paths for a human and their agent.

**Architecture:** Build static HTML outside the reader with Go templates. Render one Markdown tutorial at build time, copy only selected public media and assets, and publish the small directory as-is at a domain root or project subpath.

**Tech stack:** Go, `html/template`, the existing Goldmark dependency, HTML and CSS.

**Spec:** `docs/superpowers/specs/2026-11-30-marketing-site-design.md`.

## Global constraints

No change to app routes, storage, credentials, or deployment settings. Use real screenshots and no remote fonts, trackers, client-side Markdown, or JavaScript dependency. Use relative internal links. Distinguish optional AI processing from basic reading.

## Review focus

- A host subpath must preserve every page, image, anchor and plain-text link.
- Editing the tutorial must change rendered HTML, including code and in-page links.
- A normal Compose run publishes on all interfaces. The tutorial must choose a safe binding before first launch and avoid losing existing data.
- A keyless first install must be demonstrably healthy without promising generated editions.
- Phone widths and keyboard users must be able to open high-resolution images and reach either installation path.

## 1. Two install paths

- [ ] Write `docs/setup.md` and root `llms.txt` against `README.md`, `.env.example`, `compose.yaml` and the live code. The tutorial has one H1 and descriptive H2s that double as its contents list.
- [ ] Follow the instructions on a disposable installation. Check the health result, host binding, persistence and a real first feed, without touching the existing user's service. Record gaps honestly.

## 2. Compile a static site

- [ ] In `cmd/edition-site/main_test.go`, verify a real Markdown fixture becomes HTML, heading IDs and contents links agree, relative template roots support a subpath, screenshots are copied and unknown inputs stay private. Observe the missing-build failure.
- [ ] Implement `build(root, out string) error` in `cmd/edition-site/main.go`; `go run ./cmd/edition-site` at the repo root builds `site/dist`. Templates in `site/templates/{layout,home,setup}.html` use `layout` as the entry, `content` for the child, and `.Root` (`./` or `../`), `.Title`, `.Description`, `.Guide` and `.Sections` (`ID`, `Text`).
- [ ] Produce `index.html`, `setup/index.html`, `setup.md`, `llms.txt`, all public files under `site/static/` at `assets/`, and the five `docs/media/edition-*.png` screenshots at `media/`. Add `make site`; ignore only built output. Run the package tests and commit.

## 3. Build the editorial cover and readable guide

- [ ] Write rendered-site checks for a meaningful heading, both install links, high-resolution captures with alternatives, working contents anchors, and a page independent of JavaScript.
- [ ] Build `site/templates/{layout,home,setup}.html` and `site/static/` to the direction contract. Use an original camera plate, a real two-source story, clear reading guidance, and native links and disclosures. Link the new source guide and build instructions from `README.md`.
- [ ] Run the tests; open both pages at desktop and phone widths; follow the links; inspect the final screenshots with Impeccable and a fresh reviewer. Hand over the preview and exact build command.
