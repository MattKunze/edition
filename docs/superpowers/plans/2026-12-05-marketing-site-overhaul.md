# Edition Marketing Site Overhaul Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (chosen for this 5-task overhaul with tight visual coupling across screenshots, templates, CSS, and docs, plus `toolsmith:toolsmith` for the capture CLI and a fresh `lunaroute/glm-5.3` whole-branch review at the end). Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Overhaul Edition's public GitHub Pages marketing site (`site/`, `cmd/edition-site`), build a reusable `toolsmith` script to capture 7 fresh retina screenshots from real public RSS feeds, and sync `docs/setup.md`, `llms.txt`, `README.md`, `DESIGN.md`, `PRODUCT.md`, and `site/static/CREDITS.md` with current `main`.

**Architecture:** Keep the Node-free Go static site generator (`cmd/edition-site`) deploying `site/dist/` to `https://obra.github.io/edition/`. Replace the Leica camera-plate cover with Edition's own light gallery design system (`#fcfdfd`, `#f6f7f9`, `#111318`, `#1d4ed8`, self-hosted `Newsreader` + `Inter`), add a small local deferred `site/static/edition.js` for tabs, lightbox zoom, copy buttons, and scrolled sticky header separation, and capture 7 authentic retina screenshots via a new `toolsmith` CLI (`edition-capture-screenshots`) running an isolated Edition instance on real public feeds.

**Tech Stack:** Go 1.26 (`cmd/edition-site`, Goldmark, `html/template`, `golang.org/x/net/html`), HTML5, modern CSS (`:has()`, custom properties, `@font-face`), vanilla ES2020 JS (`edition.js`), Headless Chrome CDP (via `toolsmith` capture script).

**Spec:** [docs/superpowers/specs/2026-12-05-marketing-site-overhaul-design.md](../specs/2026-12-05-marketing-site-overhaul-design.md)

## Global Constraints

- Do not use "attention firewall" or "Techmeme" as brand labels; describe concrete Edition behaviors in plain language.
- Do not mention or promise Twitter/X or Threads link imports, multi-user accounts, native App Store apps, or push notifications.
- Zero em-dashes (U+2014) or spaced en-dashes in all generated copy, HTML, JS, and docs.
- Zero remote runtime assets: self-host `Newsreader` and `Inter` (`.woff2`, SIL OFL 1.1) and all media in `site/static/` and `docs/media/`.
- Every internal link, asset, stylesheet, font, image, and script URL MUST be relative (`{{.Root}}...`) so `/` locally and `/edition/` on GitHub Pages both work identically.
- Strict visual rules (`demolab:gemini-frontend-design`): 2 font families (`Newsreader`, `Inter`; monospace strictly for code/CLI/`<kbd>`), at most 3 body font sizes below the hero, zero eyebrow kickers above headings, zero decorative non-interactive badges/pills, zero decorative `01`/`02` numbering, zero nested card-in-card cages, at most 1 primary CTA button per section, explicit CSS transition properties (never `transition: all`), `@media (prefers-reduced-motion: reduce)` respected.
- Never touch Jesse's live Edition container, Docker volume, or `.env`, and never print or commit `LUNAROUTE_API_KEY` or personal feed lists/hostnames.
- Core pages, setup commands, screenshot links, and `llms.txt` MUST remain readable and functional without JavaScript enabled.

## Review Focus

- **GitHub Pages `/edition/` subpath links & JS asset resolution:** Any root-absolute `/assets/...` or `/media/...` URL in HTML, CSS, or `edition.js` (e.g., lightbox opening a full-size PNG) breaks on `https://obra.github.io/edition/`; pinned by `site/site_test.go` serving under `/edition/` plus headless Chrome subpath verification in Task 5.
- **No-JS graceful degradation of tour & setup page:** If JS fails to load or is blocked, visitors must still switch all 6 desktop screenshots via pure CSS radio `:has()`, follow direct `<a href="media/...">` links, and read every setup step; pinned by static HTML assertions in `site/site_test.go` (Task 2) and CSS `:has()` verification (Task 4/5).
- **Live public-feed capture flakiness or mid-shoot poller drift:** One slow or rate-limited public RSS feed or background poller refresh during Chrome capture could stall or mutate screenshots; pinned by resilient per-feed handling, bounded timeouts, and `next_poll_at = now + 24h` freeze in `edition-capture-screenshots` (Task 1).
- **Secret and personal-data hygiene:** Reading `LUNAROUTE_API_KEY` from `.env` for live capture must never copy `EDITION_DB_PATH`, `EDITION_PORT`, or `EDITION_PUBLIC_URL`, never log the key, and never capture personal feeds; pinned by isolated temp DB + explicit env allowlist in `edition-capture-screenshots` and visual inspection of all 7 PNGs (Task 1).
- **Auth-default accuracy in `docs/setup.md` and `llms.txt`:** `EDITION_AUTH_DISABLED` defaults to `false` on `main`, so fresh installs require browser account onboarding (`POST /api/auth/setup`) while `/api/health` and `/api/auth/status` remain public; pinned by exact content assertions in `site/site_test.go` (Task 2 & Task 3) verified against `internal/config/config.go` and `internal/api/router.go`.

---

### Task 1: Build `edition-capture-screenshots` via `toolsmith` and capture 7 fresh retina PNGs

**Files:**
- External tool (created by `toolsmith:toolsmith`): `/home/jesse/.local/share/toolsmith/tools/bin/edition-capture-screenshots`
- Create: `docs/media/edition-front-page.png`
- Modify (refresh in place): `docs/media/edition-desktop.png`, `docs/media/edition-reader-open.png`, `docs/media/edition-custom-topics.png`, `docs/media/edition-manage-feeds.png`, `docs/media/edition-saved.png`, `docs/media/edition-mobile.png`

**Interfaces:**
- Consumes: Edition binary (`cmd/edition` built with `-tags embed`), public HTTP API (`POST /api/feeds/opml`, `GET /api/health`, `GET /api/sidebar`, `POST /api/editions/refresh`, `GET /api/editions/latest`, `POST /api/saved`, `POST /api/feedback`, `POST /api/topics/preview`), local `.env` LunaRoute credentials (allowlisted env vars only, never printed).
- Produces: 7 crisp `2x` DPR retina PNGs in `docs/media/` (`2880x1800` desktop for 6 views, `780x1688` mobile for `edition-mobile.png`) showing real live Edition UI on curated public RSS feeds.

- [ ] **Step 1: Dispatch `toolsmith:toolsmith` to build `edition-capture-screenshots`**

Invoke `toolsmith:toolsmith` (after loading `toolsmith:writing-tools`) with a complete brief specifying:
- CLI flags: `--repo`, `--out`, `--bin`, `--opml`, `--env-file` (extracts ONLY `LUNAROUTE_BASE_URL`, `LUNAROUTE_API_KEY`, `EDITION_EMBED_MODEL`, `EDITION_DECIDER_MODEL`, `EDITION_LLM_MODEL` without ever echoing values), `--only`, `--keep-tmp`, `--help`.
- Isolated execution: builds `web/dist` and `CGO_ENABLED=0 go build -tags embed` into temp dir when `--bin` is omitted; binds `127.0.0.1:<ephemeral-port>`, fresh temp SQLite DB, `EDITION_AUTH_DISABLED=true`, `EDITION_EMBED_BACKFILL=false`.
- Curated public OPML (~16 overlapping public RSS/Atom feeds in clean categories `Tech News`, `Software & Go`, `Photography`, `Hardware & DIY`, `Web & Standards`, plus 1 paused feed and 1 `.invalid` feed for the Issues count).
- Pipeline waits for polling + hydration + embeddings + clustering + auto-topics to settle, triggers `POST /api/editions/refresh` and waits for a real Front Page edition, saves 3 real public articles (with a note on one), dims 1 lower-priority story via `POST /api/feedback` (`value: -1`), then freezes `next_poll_at = now + 24h` in SQLite before launching isolated headless Chrome via CDP (`2x` DPR, waits for `document.fonts.ready` + image decode + sync idle).
- Captures all 7 PNGs (`edition-front-page.png`, `edition-desktop.png`, `edition-reader-open.png`, `edition-custom-topics.png`, `edition-manage-feeds.png`, `edition-saved.png`, `edition-mobile.png`), shuts down temp server cleanly, prints concise shot manifest.

- [ ] **Step 2: Run `edition-capture-screenshots --help` and execute full capture run**

Run:
```bash
/home/jesse/.local/share/toolsmith/tools/bin/edition-capture-screenshots --help
/home/jesse/.local/share/toolsmith/tools/bin/edition-capture-screenshots \
  --repo /home/jesse/git/new-feed-reader \
  --out /home/jesse/git/new-feed-reader/docs/media \
  --env-file /home/jesse/git/new-feed-reader/.env
```
Expected: exit 0 and 7 non-empty PNGs written in `docs/media/`.

- [ ] **Step 3: Visually inspect all 7 captured screenshots**

Read all 7 PNGs with `read_file` and verify:
- Real dated Front Page with summary and topic briefs (`edition-front-page.png`).
- Real multi-source story cluster briefing, inline citations, nested sources, redesigned labeled card footer (`edition-desktop.png`), and expanded inline readability view (`edition-reader-open.png`).
- Custom topic modal with live prompt + preview results (`edition-custom-topics.png`).
- Two-pane category-organized Manage Feeds with clean public demo feeds + Issues indicator (`edition-manage-feeds.png`).
- Saved Read It Later queue with URL input, note, and real saved articles (`edition-saved.png`).
- Current `390x844` mobile layout with bottom tab bar and zero horizontal topic strip (`edition-mobile.png`).
- Zero personal feeds, zero broken images, zero font fallback glitches, zero clipped layouts. If any shot has an issue, tune via `toolsmith` and re-capture that shot (`--only`).

- [ ] **Step 4: Commit the refreshed screenshots**

```bash
git add docs/media/edition-front-page.png docs/media/edition-desktop.png docs/media/edition-reader-open.png docs/media/edition-custom-topics.png docs/media/edition-manage-feeds.png docs/media/edition-saved.png docs/media/edition-mobile.png
git commit -m "Refresh Edition product screenshots with live public-feed captures"
```

---

### Task 2: Bundle self-hosted `Inter`, update `cmd/edition-site` and site tests (TDD), and remove legacy Leica assets

**Files:**
- Create: `site/static/fonts/inter-latin.woff2`, `site/static/fonts/INTER-OFL.txt`
- Delete: `site/static/leica-q3.webp`, `site/static/leica-q3.webp.json`, `site/art/q3-contour.svg`
- Modify: `cmd/edition-site/main.go`, `cmd/edition-site/main_test.go`, `site/site_test.go`

**Interfaces:**
- Consumes: `docs/media/` (7 PNGs from Task 1), `docs/setup.md`, `llms.txt`, `site/templates/`, `site/static/`.
- Produces: `cmd/edition-site` copying all 7 PNGs (`edition-front-page.png` + 6 refreshed PNGs) and all static assets (`edition.css`, `edition.js`, both `.woff2` fonts), verified by `TestBuildSite` and `TestPublishedReadingAndInstallPaths`.

- [ ] **Step 1: Bundle self-hosted `Inter` Latin variable `.woff2` (SIL OFL 1.1)**

Fetch `@fontsource-variable/inter` tarball via `npm pack` into a scratch dir, copy `files/inter-latin-wght-normal.woff2` to `site/static/fonts/inter-latin.woff2` and `LICENSE` to `site/static/fonts/INTER-OFL.txt`, verify `file` reports Web Open Font Format 2 (`woff2`) and non-empty license.

- [ ] **Step 2: Write failing tests in `cmd/edition-site/main_test.go` and `site/site_test.go`**

Update `cmd/edition-site/main_test.go`:
- Add `edition-front-page.png` to fixture and `wantFiles` (7 PNGs total).
- Assert homepage title `<title>Edition | Calm briefings from your RSS feeds</title>`.
- Add `TestMissingInput` coverage for `docs/media/edition-front-page.png`.

Update `site/site_test.go`:
- Require all 7 PNGs (`front-page`, `desktop`, `reader-open`, `custom-topics`, `manage-feeds`, `saved`, `mobile`) to be linked and return HTTP `200` under `/edition/`.
- Replace the blanket "no `<script>`" failure with progressive-enhancement rules: every `<script>` MUST have a non-empty relative `src` resolving to HTTP `200` under `/edition/` (no inline `<script>` body, no remote script host), and static HTML must still expose `h1`, `<a href>` links to `/edition/setup/`, `/edition/llms.txt`, and all 7 screenshots without running JS.
- Assert `llms.txt` contains accurate auth-default guidance (`Create your account`, `/api/auth/status`, `127.0.0.1:${EDITION_PORT:-8080}:8080`, `up -d --build`, `/api/health`, `(docs/setup.md)`) and does NOT contain `"with no login"` or `"Login is off by default"`.
- Assert neither homepage nor setup page contains `"attention firewall"`, `"Techmeme"`, `"Twitter"`, `"Threads"`, or `"leica-q3.webp"`.

- [ ] **Step 3: Run tests to confirm RED**

Run: `go test -race ./cmd/edition-site ./site`
Expected: FAIL on missing `edition-front-page.png`, old title, old `<script>`/copy assertions, and old `llms.txt`.

- [ ] **Step 4: Update `cmd/edition-site/main.go` and remove obsolete Leica assets**

- Update media slice in `cmd/edition-site/main.go` to include `"edition-front-page.png"` plus the 6 existing PNG names.
- Update homepage title to `"Edition | Calm briefings from your RSS feeds"` and description to `"A self-hosted RSS reader that groups overlapping posts into cited briefings, builds a dated front page, and stays fast online and offline."`.
- Remove `site/static/leica-q3.webp`, `site/static/leica-q3.webp.json`, and `site/art/q3-contour.svg`.

- [ ] **Step 5: Verify `cmd/edition-site` tests pass (while `site` tests await Tasks 3 & 4)**

Run: `go test -race ./cmd/edition-site`
Expected: PASS.

- [ ] **Step 6: Commit builder, font, and asset cleanup**

```bash
git add cmd/edition-site/main.go cmd/edition-site/main_test.go site/site_test.go site/static/fonts/inter-latin.woff2 site/static/fonts/INTER-OFL.txt
git rm site/static/leica-q3.webp site/static/leica-q3.webp.json site/art/q3-contour.svg
git commit -m "Bundle Inter font, update site builder for 7 captures, and retire Leica cover assets"
```

---

### Task 3: Sync `docs/setup.md`, `llms.txt`, `README.md`, `DESIGN.md`, `PRODUCT.md`, surface brief, and `CREDITS.md`

**Files:**
- Modify: `docs/setup.md`, `llms.txt`, `README.md`, `DESIGN.md`, `PRODUCT.md`, `.impeccable/surfaces/site-templates-home-html.md`, `site/static/CREDITS.md`

**Interfaces:**
- Consumes: verified defaults from `internal/config/config.go`, `compose.yaml`, `internal/api/router.go`, `cmd/edition/main.go`, `web/src/components/SetupScreen.tsx`, and the 7 refreshed PNGs in `docs/media/`.
- Produces: accurate human setup tutorial (`/setup/`), accurate agent install runbook (`/llms.txt`), updated repo landing page (`README.md`), and updated design/product/credits records.

- [ ] **Step 1: Update `docs/setup.md` for first-run account setup, passkeys, and loopback safety**

- Replace `"Login is off by default"` with accurate default behavior (`EDITION_AUTH_DISABLED=false`: first visit shows **Create your account**, permanently locking onboarding once created).
- Keep the `127.0.0.1:${EDITION_PORT:-8080}:8080` mapping step for local installs, and add a concise **Create your account** section explaining first-run username/password creation, passkey enrollment over `http://localhost` or HTTPS (`EDITION_PUBLIC_URL` + Tailscale Serve / reverse proxy), and `docker compose exec edition edition reset-password`.
- Keep `/api/health`, optional LunaRoute AI, subscribing to a feed, saving a link, and stop/start sections crisp and accurate (zero em-dashes).

- [ ] **Step 2: Update `llms.txt` to match current auth defaults**

- Update binding/auth wording (remove `"with no login"`).
- Verify `/api/health` (`status == "ok"` and `db_ok == true`) and `/api/auth/status` (`setup_required == true` on a fresh default install).
- Instruct the agent never to invent, set, or print the human's password unless explicitly directed, and to hand the local URL back for the human to complete **Create your account** and subscribe to their first feed privately (keeping auth on by default).

- [ ] **Step 3: Sync `README.md`**

- Rewrite top blurb cleanly without `"attention firewall"` branding; describe dated Front Page briefings, multi-source neutral story briefings, auto and prompt-defined topics with live preview, honest dimming + chronological view, archive Previous Coverage, built-in Read It Later, offline-first PWA, and single-binary SQLite self-hosting with passkeys and device-code auth.
- Embed `docs/media/edition-front-page.png` and refresh screenshot captions to match the new captures.
- Note `docs/media/edition-promo.mp4` clearly as an earlier preview recorded before the Front Page and mobile redesign.
- Update Quick start and Configuration table (`EDITION_AUTH_DISABLED`, `EDITION_PUBLIC_URL`, `EDITION_RP_ID`, `EDITION_RP_ORIGINS`, `EDITION_API_TOKEN`, `edition reset-password`).

- [ ] **Step 4: Update `DESIGN.md`, `PRODUCT.md`, `.impeccable/surfaces/site-templates-home-html.md`, and `site/static/CREDITS.md`**

- Record the new gallery-light design system, `Newsreader` + `Inter` font credits, live public-feed capture provenance (`edition-capture-screenshots`), and updated product scope (zero Leica camera references, zero buzzwords, zero Twitter/Threads promises).

- [ ] **Step 5: Verify `llms.txt` subtest and check zero em-dashes across updated docs**

Run:
```bash
go test -race -v ./site -run TestPublishedReadingAndInstallPaths/agent_runbook
rg '—' docs/setup.md llms.txt README.md DESIGN.md PRODUCT.md site/static/CREDITS.md || echo "zero em-dashes"
```
Expected: `agent_runbook` PASS and zero em-dashes.

- [ ] **Step 6: Commit documentation sync**

```bash
git add docs/setup.md llms.txt README.md DESIGN.md PRODUCT.md .impeccable/surfaces/site-templates-home-html.md site/static/CREDITS.md
git commit -m "Sync setup guide, llms.txt, README, and site design docs with current Edition"
```

---

### Task 4: Overhaul site templates, CSS, and progressive JS (`site/templates/`, `site/static/`)

**Files:**
- Modify: `site/templates/layout.html`, `site/templates/home.html`, `site/templates/setup.html`, `site/static/edition.css`
- Create: `site/static/edition.js`

**Interfaces:**
- Consumes: `site/static/fonts/newsreader-latin.woff2`, `site/static/fonts/inter-latin.woff2`, `site/static/mark.svg`, 7 PNGs in `media/`, Goldmark-rendered `setup.md` (`{{.Guide}}`, `{{.Sections}}`).
- Produces: Complete modern editorial marketing site passing `site/site_test.go`, `demolab:gemini-frontend-design` checklist, and `elements-of-style` prose standards.

- [ ] **Step 1: Update `site/templates/layout.html`**

- Preload both `newsreader-latin.woff2` and `inter-latin.woff2`.
- Load `{{.Root}}assets/edition.css` and `<script defer src="{{.Root}}assets/edition.js"></script>`.
- Single-line sticky `<header class="mast">` with Edition mark + `Newsreader` wordmark and crisp nav links (`Product tour`, `Mobile & offline`, `Self-hosting`, `Setup guide`, `GitHub`).
- Clean `<footer class="colophon">` with wordmark, `Setup guide`, `llms.txt`, `GitHub`, `MIT license`, and `assets/CREDITS.md` link (no Leica credit).

- [ ] **Step 2: Author `site/templates/home.html` and refine `site/templates/setup.html`**

- Full-width centered architectural hero bleeding to `y = 0` with `<h1>`, <=25-word supporting sentence, single primary CTA (`Set up Edition` -> `setup/`) + quiet `llms.txt` agent link, and wide framed `media/edition-front-page.png` stage rising directly above the fold.
- `#tour`: Connected segmented radio-tab switcher (`Front Page`, `Story briefings`, `Inline reading`, `Custom topics`, `Read It Later`, `Feed library`) showing all 6 desktop screenshots with direct full-size links and lightbox attributes, working without JS via CSS `:has()`.
- Asymmetric ranking/soft-dimming/keyboard chapter with real verified `<kbd>` shortcut panel.
- `#anywhere`: Mobile & offline-first PWA chapter paired with framed `media/edition-mobile.png`.
- `#self-host`: 2x2 hairline typographic self-hosting & privacy grid (SQLite single container, passkeys/passwords/device-code auth, FreshRSS/OPML import, optional LunaRoute AI).
- Full-bleed dark `--ink` closing install band (`Read the setup guide` + `Agent instructions (llms.txt)`).
- Accessible native `<dialog>` lightbox container in `home.html` (hidden cleanly unless activated by JS).
- Check EVERY line for zero em-dashes, zero eyebrow kickers, zero decorative non-interactive pills/chips, zero buzzword branding, zero Twitter/Threads promises.

- [ ] **Step 3: Author `site/static/edition.css`**

- `@font-face` declarations for `Newsreader` and `Inter`.
- Exact gallery-light tokens (`--paper: #fcfdfd`, `--surface: #f6f7f9`, `--border: #e4e7ec`, `--ink: #111318`, `--prose: #252a33`, `--muted: #4b5262`, `--cobalt: #1d4ed8`, `--cobalt-hover: #1e40af`, `--cobalt-soft: #eef3ff`, `--amber: #b45309`).
- Strict 3-size body scale below hero (`--text-heading`, `--text-body`, `--text-sm`; hero `h1` and wordmark exempt; zero `<13px` text above the fold).
- Clean sticky scrolled header separation (`header.mast[data-scrolled="true"]`).
- Explicit transition properties (`160ms–220ms cubic-bezier(0.22, 1, 0.36, 1)`), never `transition: all`, and `@media (prefers-reduced-motion: reduce)`.
- Responsive layout across desktop (`1440px`), tablet (`900px`), and phone (`390px` and `320px`) with zero horizontal overflow.

- [ ] **Step 4: Author `site/static/edition.js`**

- Minimal (~2-4 KB) progressive enhancement wrapped in an IIFE, zero external dependencies:
  - Toggle `data-scrolled="true"` on `.mast` via `scroll` / `IntersectionObserver` sentinel.
  - Enhance `.gallery` radio tabs with smooth focus management and Left/Right arrow navigation.
  - Enhance `[data-lightbox]` screenshot links to open a clean native `<dialog>` lightbox with zoom caption, close button, backdrop click, `Esc` support, and a "Open raw image" link (falling back to normal anchor navigation if JS is off).
  - Add accessible `Copy` buttons to `<pre>` code blocks inside `.guide-prose` using `navigator.clipboard.writeText` with brief `Copied` feedback.

- [ ] **Step 5: Build site and run `go test -race ./cmd/edition-site ./site`**

Run:
```bash
go test -race -v ./cmd/edition-site ./site && make site
```
Expected: ALL tests PASS and `site/dist/` builds cleanly.

- [ ] **Step 6: Commit templates, CSS, and progressive JS**

```bash
git add site/templates/layout.html site/templates/home.html site/templates/setup.html site/static/edition.css site/static/edition.js
git commit -m "Overhaul Edition marketing site templates, gallery styling, and progressive JS"
```

---

### Task 5: Visual browser verification, full repo test suite, and fresh `glm-5.3` branch review

**Files:**
- Verify: `site/dist/` served at `/` and `/edition/`
- Fix any visual, layout, contrast, or review issues found.

- [ ] **Step 1: Serve `site/dist/` locally and visually inspect in headless Chrome across desktop and mobile**

Start a temporary Python HTTP server serving `site/dist/` (and verify subpath `/edition/` too), capture and inspect screenshots with `plugin_superpowers_chrome_chrome__use_browser` + `read_file`:
- Desktop (`1440x900`): opening hero viewport, scrolled tour + tab switch + lightbox open, ranking/keyboard chapter, mobile/offline chapter, self-hosting + dark install band, and `/setup/` with Copy button.
- Mobile (`390x844`): opening hero viewport, scrolled sections, and `/setup/`.
- Verify zero console errors, zero failed network requests (`404`), single-line desktop nav, clean scrolled header separation, zero text/visual collisions, and zero horizontal overflow (`document.documentElement.scrollWidth <= window.innerWidth`).
- Apply any visual fixes in a focused pass, rebuild with `make site`, and re-verify.

- [ ] **Step 2: Run full repository test suite**

Run:
```bash
go test -race -count=1 ./...
npm --prefix web test -- --run
make site
```
Expected: 100% PASS with zero warnings or failures.

- [ ] **Step 3: Dispatch fresh `lunaroute/glm-5.3` whole-branch review**

Review the complete diff against `main`, checking spec compliance, copy constraints (no "attention firewall"/"Techmeme" branding, no Twitter/Threads promises, zero em-dashes), subpath link hygiene, test coverage, and security/privacy hygiene (no leaked secrets or personal data). Fix any valid findings, re-run verification gates, and commit cleanly.
