# Edition Marketing Site Overhaul Design

**Date:** 2026-12-05
**Status:** Ready for approval (builder check complete)
**Target site:** `site/` built by `cmd/edition-site` -> `site/dist/` (deployed to `https://obra.github.io/edition/`)

## 1. Intent and Why

Edition exists because reading dozens or hundreds of overlapping RSS and Atom feeds in a traditional reader gets overwhelming fast. When a major announcement or release hits ten publications in an afternoon, or recurring deal posts swamp a stream, flat chronological lists force you to wade through the same news repeatedly.

Edition solves that by pairing the speed, lightness, and keyboard ergonomics of classic Google Reader with optional AI clustering and summarization, packaged as a single self-hosted Go + SQLite web app:
- A dated **Front Page** that gives a periodic morning/afternoon/evening overview across your subscriptions, followed by sourced briefs for each topic.
- **Multi-source story briefings** that collapse overlapping coverage of the same event into one clear, neutral summary with inline citations, nested 3-line source briefs, and inline full-text readability expansion.
- **Previous coverage** that searches your archive semantically to surface an expandable timeline of earlier reporting on the same product, company, or ongoing story.
- **Auto-discovered and custom prompt-driven topics**, live preview against recent posts before creating a topic, and editable summarization prompts in Settings.
- **Honest relevance tuning** (`More` / `Less` on posts, stories, and topics): stories you tune down collapse to a quiet one-line strip without being marked read, and every stream switches between Ranked and Chronological order anytime.
- **Built-in Read It Later** (`Saved` queue with optional notes, browser bookmarklet, iOS Share Sheet Shortcut, and Bearer API tokens) kept separate from the RSS firehose.
- **Offline-first PWA** powered by IndexedDB and a background Web Worker sync engine, with compact mobile cards, configurable swipe gestures, auto-mark-read on scroll, iOS/iPadOS and iPhone Duo support, and zero push notifications.
- **Simple, private self-hosting** in one Docker container with a single SQLite file, FreshRSS and OPML 2.0 import, first-run password onboarding, WebAuthn passkeys, RFC 8628 device-code login for CLI/API clients, and classic RSS + Read It Later reading even without an AI key.

The existing marketing site (`site/`) falls short in four concrete ways:
1. **Wrong focus:** It leads with a large blue duotone Leica Q3 camera photograph and two tilted paper slips ("Two sources. One story."), which reads like a narrow camera-blog feature and buries why Edition exists.
2. **Incomplete product story:** It leaves out dated Front Page editions, expandable Previous Coverage, live custom-topic previews, editable prompts, offline background sync, passkeys, and device-code authentication.
3. **Outdated screenshots:** Five of the six images in `docs/media/` predate the Front Page, Previous Coverage, the labeled card action bar, and the mobile PWA redesign (the mobile image still shows the old horizontal scrolling topic bar).
4. **Drifted install docs:** Both `docs/setup.md` and `llms.txt` still state that login is off by default, while `main` now enables first-run account onboarding and passkeys by default (`EDITION_AUTH_DISABLED=false`).

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
- Replace the camera-brochure site with a clean, modern, product-first editorial site that mirrors Edition's own light gallery visual language.
- Explain clearly and concretely what Edition does, why it exists, and how to install it (both by hand via `/setup/` and via an AI agent using `/llms.txt`).
- Capture fresh, high-resolution screenshots of the current Edition UI using a new reusable `toolsmith` script (`edition-capture-screenshots`) that boots an isolated Edition instance, imports a curated OPML list of real public RSS/Atom feeds, runs the real polling/clustering/Front Page pipeline with `LUNAROUTE_API_KEY` from the local environment, and captures desktop and mobile screenshots via headless Chrome.
- Update `docs/setup.md`, `llms.txt`, `README.md`, `DESIGN.md`, `PRODUCT.md`, and `site/static/CREDITS.md` so all setup steps, auth defaults, product positioning, screenshot embeds, and asset credits match current `main`.
- Keep the static Go builder (`cmd/edition-site`), `make site`, and `.github/workflows/pages.yml` GitHub Pages deployment fast and Node-free, while allowing lightweight progressive-enhancement vanilla JS for polish (interactive screenshot tabs + lightbox zoom, copy buttons on setup commands, scrolled header separation) with full graceful no-JS degradation.

### Non-Goals
- Modifying the Edition reader application (`cmd/edition`, `internal/`, `web/`) or touching the running private reader deployment on `magic-kingdom`.
- Re-rendering `docs/media/edition-promo.mp4` or rewriting `scripts/build-promo-video.py`.
- Adding a Node/React build pipeline to the marketing site.
- Promising unshipped features: **no mention or promise of Twitter/X or Threads link imports**, multi-user accounts, native App Store apps, or push notifications.

### Anti-Goals
- **Branding buzzwords:** Jesse explicitly asked not to brand Edition as an "attention firewall" or "Techmeme". Describe the actual behaviors plainly instead.
- **Generic SaaS templates:** No 50/50 split hero beside a decorative box, no eyebrow kickers above headings, no non-interactive badges or category pills, no 3-column icon grids, no decorative `01`/`02` prefixes, no fake live dots, no em-dashes, and no filler copy ("seamless", "elevate", "reimagined", "supercharge").
- **Fake mock UI widgets that drift:** Show real captures of the actual compiled Edition app rather than hand-coded HTML replicas of React components.
- **Personal data leakage:** Zero personal feed lists, personal categories, personal hostnames (`magic-kingdom`, `fsck.com`), private credentials, or copyrighted third-party photos in screenshots, fixtures, or documentation.

## 3. Constraints and Verified Facts

- **Static deployment target:** `.github/workflows/pages.yml` runs `go test ./cmd/edition-site ./site`, runs `make site` (`go run ./cmd/edition-site`), and deploys `site/dist/` to `https://obra.github.io/edition/`. Every internal link, asset, stylesheet, font, image, and script URL MUST be relative (`{{.Root}}...`) so the site works identically at `/` locally and at `/edition/` on GitHub Pages.
- **Zero remote runtime dependencies:** Self-host all fonts (`Newsreader` and `Inter`, both SIL OFL 1.1) and all media assets inside `site/static/` and `docs/media/`. Zero remote font CDNs, image CDNs, analytics, or third-party scripts.
- **Verified auth defaults on `main` (`internal/config/config.go`, `compose.yaml`, `internal/api/router.go`):**
  - `EDITION_AUTH_DISABLED` defaults to `false`.
  - When no DB user exists and no `EDITION_PASSWORD` / `EDITION_PASSWORD_HASH` env var is set, opening `/` shows the one-time **Create your account** screen (`POST /api/auth/setup`), which creates the owner account, signs the browser in, and permanently locks onboarding.
  - After password login in a Secure Context (`https://` or `http://localhost`), Edition offers WebAuthn passkey setup.
  - Password recovery runs via `docker compose exec edition edition reset-password`.
  - `GET /api/health` and `GET /api/auth/status` remain public even when auth is enabled.
  - `compose.yaml` still binds `0.0.0.0:${EDITION_PORT:-8080}:8080` by default; `docs/setup.md` and `llms.txt` must keep guiding local users to switch that line to `127.0.0.1:${EDITION_PORT:-8080}:8080` before first launch (and note `EDITION_PUBLIC_URL` + HTTPS proxy/Tailscale for remote passkey access).
- **Verified Media Path Compatibility:** `README.md` embeds `docs/media/edition-desktop.png`, `docs/media/edition-custom-topics.png`, `docs/media/edition-mobile.png`, and `docs/media/edition-manage-feeds.png`. Refreshing those exact filenames in place (plus `edition-reader-open.png`, `edition-saved.png`, and adding `edition-front-page.png`) keeps every existing link valid while syncing `README.md` with the refreshed UI.
- **Verified Poller Behavior (`internal/feeds/poller.go`):** `pollDueFeeds` selects only feeds where `paused = 0 AND kind != 'manual' AND unsubscribed_at IS NULL AND (next_poll_at IS NULL OR next_poll_at <= now)`. Once initial polling and clustering complete in the isolated capture instance, pushing `next_poll_at` to `now + 24h` in SQLite keeps the demo database completely stable during headless Chrome capture without modifying Edition's backend.

## 4. Approaches Considered

1. **Product-first editorial site with fresh reproducible captures and lightweight progressive JS (Selected)**
   - Built by `cmd/edition-site` into static HTML/CSS/JS + self-hosted fonts + fresh captures produced by a `toolsmith` script (`edition-capture-screenshots`).
   - Full-width centered architectural opening rising straight into a wide desktop capture of Edition's Front Page, followed by focused editorial chapters explaining every major capability plainly.
   - Tiny vanilla JS (`site/static/edition.js`, ~2-4 KB, deferred) adds keyboard/click tab sync + full-screen lightbox zoom for screenshots, one-click Copy buttons on setup code blocks, and sticky scrolled-header separation, while every heading, screenshot, link, and setup step works cleanly with JS disabled.
   - *Why chosen:* Matches Jesse's direction ("cleaner, more modern, more descriptive", fresh captures via toolsmith, JS allowed where useful) while keeping every visual 100% faithful to the real React app and keeping the GitHub Pages build fast and Go-only.
2. **Editorial site with a hand-coded interactive stream simulator on the homepage (Rejected)**
   - Adds interactive fake Edition cards in JS so visitors can click Ranked/Chronological or mute stories in-page.
   - *Tradeoff:* Maintaining a hand-coded vanilla-JS replica of React stream components creates drift whenever the real app evolves.
3. **Shared React/Vite marketing build pulling components from `web/` (Rejected)**
   - *Tradeoff:* Pulls Node builds and mock-API shims into `.github/workflows/pages.yml` for a two-page marketing site and couples public static hosting to the reader's frontend stack.

## 5. Detailed Design

### 5.1 Visual System and Typography

Derived directly from Edition's own light gallery interface (`web/src/styles.css`), retiring the old blue-plate print theme:

| Token | Value | Role |
| --- | --- | --- |
| `--paper` | `#fcfdfd` | Primary page canvas |
| `--surface` | `#f6f7f9` | Secondary editorial bands, code/feature panels, screenshot stage backdrop |
| `--surface-elevated` | `#ffffff` | Framed screenshot chrome and lightbox surface |
| `--border` | `#e4e7ec` | Structural 1px hairline rules and dividers |
| `--border-subtle` | `#eef0f3` | Inner separators |
| `--ink` | `#111318` | Primary display/heading text and dark closing band background |
| `--prose` | `#252a33` | Primary body copy |
| `--muted` | `#4b5262` | Secondary descriptions, captions, nav links (WCAG AA > 7:1 on `--paper` and `--surface`) |
| `--cobalt` | `#1d4ed8` | Primary CTA, active tab indicator, links |
| `--cobalt-hover` | `#1e40af` | Primary CTA and link hover |
| `--cobalt-soft` | `#eef3ff` | Subtle active highlight tint |
| `--amber` | `#b45309` | Sparing warm accent for focus/Saved highlights |
| `--focus` | `#1d4ed8` | High-visibility `:focus-visible` ring (2px solid + 3px offset) |

**Typography rules (strict 2-family, 3-size body discipline):**
- **Font families (2 max, self-hosted `.woff2`):**
  1. `Newsreader` (variable weight `400..600`, tight display tracking `-0.03em` to `-0.04em`) for the wordmark, `h1`, and section `h2` headings.
  2. `Inter` (variable weight `400..600`, `font-variant-numeric: tabular-nums`) for all body prose, `h3` subheadings, controls, captions, and navigation. Monospace (`ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`) is used strictly for code blocks, CLI flags, and `<kbd>` keycaps.
- **3-size body scale below hero:**
  - `--text-heading`: `clamp(2rem, 3.6vw, 3rem)` (`h2`, line-height `1.06`)
  - `--text-body`: `1.0625rem` (`17px`, line-height `1.6`, max-width `62ch`) used uniformly for all paragraphs, lists, and `h3` headings (differentiated by `600` weight and `--ink` color)
  - `--text-sm`: `0.875rem` (`14px`, line-height `1.5`) for nav links, captions, and table/shortcut annotations
  - Exempt display elements: navbar wordmark (`1.625rem`) and hero `h1` (`clamp(2.85rem, 6.2vw, 5.1rem)`, line-height `0.98`). Zero text smaller than `13px` above the fold.

### 5.2 Site Structure and Narrative Flow

#### Shared Header and Footer (`site/templates/layout.html`)
- **Header (`<header class="mast">`, sticky at top, borderless at `y = 0`, gains frosted surface + bottom hairline when scrolled via `data-scrolled="true"`):**
  - Left: Edition geometric mark + `Newsreader` wordmark linking to `{{.Root}}`.
  - Right (single compact line on desktop, graceful wrap/tightening on mobile): `Product tour` (`{{.Root}}#tour`), `Mobile & offline` (`{{.Root}}#anywhere`), `Self-hosting` (`{{.Root}}#self-host`), `Setup guide` (`{{.Root}}setup/`), `GitHub` (`https://github.com/obra/edition`).
- **Footer (`<footer class="colophon">`):**
  - Wordmark, links to `Setup guide`, `llms.txt`, `GitHub`, and `MIT license`, plus a concise one-line self-hosted font/asset note linking to `assets/CREDITS.md` (no Leica photo credit needed once removed).

#### Homepage (`site/templates/home.html`)
Six focused sections, every section opening directly with its `<h1>` or `<h2>` (zero eyebrow kickers, zero non-interactive pill tags, zero nested card cages, zero em-dashes):

1. **Opening Hero (Full-width centered architectural stage, bleeding to `y = 0`):**
   - Headline (`<h1>`): `Read all your feeds without drowning in them.`
   - Supporting line (<= 25 words): `A self-hosted RSS reader that groups overlapping stories into cited briefings, builds a daily front page, and keeps reading fast.`
   - Primary CTA (single primary button): `Set up Edition` (`setup/`), paired only with a quiet inline text link `or hand llms.txt to an agent` (`llms.txt`) for the dual human/agent install paths.
   - **Lead Product Stage:** Wide, crisp framed capture of Edition's current **Front Page** (`media/edition-front-page.png`) sitting right below the action so the real product is immediately visible above the fold on desktop, clickable for full-size lightbox inspection.

2. **Interactive Product Tour (`#tour`, soft `--surface` band):**
   - Heading (`<h2>`): `See how Edition turns noise into a calm stream.`
   - Brief lead sentence explaining the reading workflow from high-level briefing down to original reporting.
   - **Connected segmented control** (native radio inputs styled as a clean segmented bar; works with pure CSS `:has()` without JS, enhanced with smooth keyboard arrow switching and lightbox zoom when JS is active) stepping through **6 fresh desktop captures**:
     1. **Front Page** (`media/edition-front-page.png`): Dated morning, afternoon, or evening editions with a top summary across your subscriptions, sourced briefs for every active topic, live unread counts, and a picker for past editions.
     2. **Story briefings** (`media/edition-desktop.png`): Multiple posts about the same news event collapse into one neutral briefing with inline source links, nested 3-line source briefs underneath, and an expandable **Previous coverage** section that pulls related reporting from months or years back in your archive.
     3. **Inline reading** (`media/edition-reader-open.png`): Open any source directly inside the stream in clean full-text readability mode (or toggle back to raw feed HTML or visit the original publisher).
     4. **Custom topics** (`media/edition-custom-topics.png`): Edition discovers high-level topics across your subscriptions automatically. Add your own topic streams with a name and a plain-English prompt, preview matching recent posts before creating, and edit any summarization prompt in Settings.
     5. **Read It Later** (`media/edition-saved.png`): Paste any public article URL, add an optional note, or send links via a browser bookmarklet or iOS Share Sheet Shortcut. Saved links share one calm queue kept separate from your RSS firehose and `Mark all as read`.
     6. **Feed library** (`media/edition-manage-feeds.png`): Two-pane directory organized by category with drag-and-drop recategorization, inline name and URL editing, an Issues filter for failing feeds, OPML 2.0 import/export, and non-destructive unsubscribe that keeps archived posts and bookmarks.

3. **Ranking, Soft-Dimming, and Keyboard Speed (Asymmetric editorial band on `--paper`):**
   - Heading (`<h2>`): `Tune what rises. Never lose the timeline.`
   - Left column (3 clean hairline-separated editorial blocks):
     - **Boost what matters, quiet what does not:** Mark posts, stories, or entire topics `More` or `Less`. Downvoted stories collapse to a quiet one-line muted strip so recurring noise stays out of your way without being marked read.
     - **Chronological mode everywhere:** Every stream defaults to ranked order and switches to chronological order in one click (or `r`), keeping muted items visible in chronological place.
     - **Google Reader keyboard speed:** Read an expanded-by-default river without accordion jumps. Smart-page tall stories with `j` and `k`, jump story to story with `n` and `p`, expand sources inline with `→` and `←`, switch topics with `g t`, and search with `/`.
   - Right column: Clean typographic keyboard-flow panel on `--surface` listing the real verified shortcuts (`j`/`k`, `n`/`p`, `→`/`←`, `+`/`-`, `r`, `s`, `m`, `g t`, `/`) with crisp `<kbd>` keycaps.

4. **Mobile and Offline-First PWA (`#anywhere`, `--surface` band):**
   - Heading (`<h2>`): `Built for phones, tablets, and flights.`
   - Left column: Plain description of the offline-first architecture (background Web Worker delta sync into IndexedDB so streams, hydrated articles, saved links, and the latest Front Page open instantaneously offline; compact 5-line cards with right-aligned thumbnails; configurable swipe gestures for Mark read or Save; optional auto-mark-read on scroll; tuned for iOS Safari, iPadOS, and iPhone Duo; zero push notifications).
   - Right column: Framed fresh `390x844` mobile capture (`media/edition-mobile.png`) showing the real current mobile UI (no horizontal scrolling topic bar), clickable to inspect full size.

5. **Self-Hosting and Privacy Architecture (`#self-host`, `--paper` band):**
   - Heading (`<h2>`): `One binary, one SQLite file, your data.`
   - Clean 2x2 hairline typographic grid (no nested bordered boxes):
     - **Single-container Go + SQLite:** Static Go binary with an embedded React web app, SQLite in WAL mode, FTS5 full-text search, and an in-process vector index. Back up everything by copying `edition.db`.
     - **Passkeys, passwords, and device login:** First-run browser account setup protects your instance out of the box. Sign in with WebAuthn passkeys over HTTPS or localhost, and authorize CLI tools or scripts with RFC 8628 device codes.
     - **Bring years of reading history:** Import feeds, categories, articles, read state, and favorites from a FreshRSS SQLite database, or move subscriptions freely with standard OPML 2.0.
     - **Optional AI via LunaRoute:** Read RSS feeds and save Read It Later links with zero API key. Add a LunaRoute key whenever you want generated Front Pages, multi-source briefings, topic discovery, and archive Previous Coverage.

6. **Closing Install Band (Full-bleed dark `--ink` band):**
   - Heading (`<h2>`): `Run Edition on your own machine.`
   - Concise summary: `Needs Docker Compose and a feed URL. Keep it local on loopback or serve it over Tailscale HTTPS for passkeys and mobile sync.`
   - Primary action button (`Read the setup guide` -> `setup/`) + quiet secondary link (`Agent instructions (llms.txt)` -> `llms.txt`).

#### Setup Page (`site/templates/setup.html`)
- Retains the clean two-column reading layout (`guide-prose` + sticky `guide-rail` table of contents, collapsing to a `<details>` menu on mobile), restyled cleanly in the new `--paper` / `--surface` / `--cobalt` / `Newsreader` + `Inter` visual system.
- Progressive JS adds a clean `Copy` button to every `<pre><code>` terminal block (with `Copied` confirmation and accessible `aria-label`).

### 5.3 Reproducible Toolsmith Capture Script (`edition-capture-screenshots`)

Per Jesse's direction, dispatch `toolsmith:toolsmith` to create a reusable CLI tool in `/home/jesse/.local/share/toolsmith/tools/` (`edition-capture-screenshots`) that sets up an isolated Edition instance, imports real public RSS/Atom feeds, runs the real Edition clustering and Front Page pipeline, and captures every marketing screenshot reproducibly.

**Tool contract:**
- **Invocation:** `edition-capture-screenshots --repo /home/jesse/git/new-feed-reader --out /home/jesse/git/new-feed-reader/docs/media [--bin <path>] [--opml <path>] [--only <names>] [--keep-tmp]`
- **Inputs & flags:**
  - `--repo` (default `.`): path to Edition repository.
  - `--out` (default `<repo>/docs/media`): destination directory for PNGs.
  - `--bin` (optional): path to an already-built `edition` binary (if omitted, builds `web/dist` and `CGO_ENABLED=0 go build -tags embed` into a temp dir).
  - `--opml` (optional): override the built-in curated public OPML feed list.
  - `--only` (optional comma-separated shot names): capture a subset for fast iteration.
  - `--keep-tmp`: preserve temp SQLite DB and server logs for inspection.
  - `--help`: concise usage, shot list, required env vars, and exit codes.
- **Environment & secret handling:**
  - Reads `LUNAROUTE_API_KEY` (and optional `LUNAROUTE_BASE_URL`, `EDITION_EMBED_MODEL`, `EDITION_DECIDER_MODEL`, `EDITION_LLM_MODEL`) from the caller's environment so real embeddings, story clustering, neutral briefings, auto-topics, custom-topic previews, Previous Coverage, and Front Page editions run against live public feeds. Never hardcodes, logs, or commits any API key.
  - Runs completely isolated from Jesse's live reader: uses a fresh temp SQLite DB (`EDITION_DB_PATH`), an ephemeral loopback port (`EDITION_ADDR=127.0.0.1:<free-port>`), `EDITION_AUTH_DISABLED=true`, `EDITION_EMBED_BACKFILL=false`, and `EDITION_TIMEZONE` from host/default.
- **Real public-feed setup & pipeline execution:**
  1. Boots the compiled `edition` binary against the temp SQLite DB and waits for `GET /api/health` (`status == "ok"` and `db_ok == true`).
  2. Imports a curated public OPML list via `POST /api/feeds/opml` containing ~15 to 20 well-known public overlapping feeds organized into clean public categories (`Tech News`, `Software & Go`, `Photography`, `Hardware & DIY`, `Web & Standards`) so real multi-source story clusters form naturally (for example: Ars Technica, The Verge, Engadget, TechCrunch, The Go Blog, LWN.net, Simon Willison's Weblog, Hackaday, PetaPixel, DPReview, Fstoppers, Leica Rumors, Daring Fireball, WebKit Blog, Lobsters). Also adds 1 paused feed and 1 intentionally unreachable `.invalid` feed so the **Issues** filter in Manage Feeds reflects a genuine real-world broken-feed workflow without depending on flaky third-party downtime.
  3. Waits for initial feed polls, readability hydration, embeddings, story clustering, neutral overviews, and auto-topic discovery jobs to drain (polling `/api/health` and `/api/sidebar` with clear progress output and a sensible timeout).
  4. Triggers `POST /api/editions/refresh` and waits until `GET /api/editions/latest` returns a generated dated **Front Page Edition** with populated topic briefs.
  5. Uses Edition's real HTTP API to configure realistic capture state on top of the live corpus:
     - Adds 3 real public articles to **Saved** via `POST /api/saved` (for example from The Go Blog or public docs, with a short note on the top item via `note`).
     - Soft-dims 1 lower-priority story via `POST /api/feedback` (`value: -1`) if helpful to show a quiet muted strip alongside active stories.
     - Freezes background polling before screenshot capture by updating `next_poll_at` to `now + 24h` in the temp SQLite DB so nothing mutates mid-shoot (verified against `internal/feeds/poller.go:258-263`).
- **Automated headless Chrome capture (via CDP, matching `chrome-cdp-probe`):**
  - Waits for `document.fonts.ready`, web-worker sync idle, and `<img>` decode before snapping each frame.
  - Captures at `1440x900` CSS pixels (`2x` device scale factor, producing crisp `2880x1800` retina PNGs; HTML `<img>` uses `width="1440" height="900"`) for desktop and `390x844` CSS pixels (`2x` device scale factor, `780x1688` PNG; `width="390" height="844"`) for mobile.
  - Exact 7 captured files in `docs/media/`:
    1. `edition-front-page.png`: Desktop Front Page showing the live dated Edition masthead, top summary, and per-topic briefs.
    2. `edition-desktop.png`: Desktop `All Unread` or topic stream scrolled cleanly onto a real multi-source story cluster briefing with inline citations, nested source briefs, the labeled card footer, and expanded **Previous coverage** (when matches exist in the polled corpus).
    3. `edition-reader-open.png`: Desktop stream with one source expanded inline in clean full-text readability view.
    4. `edition-custom-topics.png`: Desktop `Manage topics` modal with a custom topic name and natural-language prompt filled in and **Preview matches** populated against the live corpus, above the auto-discovered topics list.
    5. `edition-manage-feeds.png`: Desktop two-pane category-organized `Manage feeds` directory showing the public demo feeds and the `Issues` indicator.
    6. `edition-saved.png`: Desktop `Saved` Read It Later queue showing the URL capture bar, note, and real saved public articles.
    7. `edition-mobile.png`: `390x844` mobile view of Edition's current mobile Front Page (or compact mobile stream) with the bottom tab bar and zero horizontal topic strip.

### 5.4 Documentation & Config Sync (`docs/setup.md`, `llms.txt`, `README.md`, `DESIGN.md`, `PRODUCT.md`, `site/static/CREDITS.md`)

- **`docs/setup.md`:**
  - Update **Keep the reader on this computer**: explain that `compose.yaml` binds `0.0.0.0:8080` by default and that Edition requires account creation on first visit by default (`EDITION_AUTH_DISABLED=false`). Still instruct replacing `0.0.0.0` with `127.0.0.1` for local-only installs before launch.
  - Add a crisp **Create your account (and optional passkey)** step right after `/api/health`: open `http://127.0.0.1:8080` (or `http://localhost:8080` if you want to register a passkey locally), create your username and password (8 to 72 bytes), optionally enroll a passkey when prompted, and note `docker compose exec edition edition reset-password` for recovery.
  - Briefly note remote/Tailscale HTTPS setup (`EDITION_PUBLIC_URL=https://...`) for passkeys and mobile PWA sync across devices.
  - Keep the **Choose whether to use AI** (LunaRoute optional), **Subscribe and open an article**, **Save a link for later**, and **Stop and return to your feeds** sections accurate and crisp.
- **`llms.txt`:**
  - Sync with the new auth default: explain that first-run account setup is enabled by default, instruct the agent never to invent or print the human's password unless explicitly asked, verify `/api/health` (`status == "ok"` and `db_ok == true`, which is public) and `/api/auth/status` (`setup_required == true`), and hand the local URL back to the human to create their account and first feed privately (leaving auth enabled by default unless the human explicitly approves an `EDITION_AUTH_DISABLED=true` check).
- **`README.md`:**
  - Remove the "attention firewall" branding phrase from line 3 and describe what Edition does plainly.
  - Embed `docs/media/edition-front-page.png` and refresh screenshot captions so they accurately match the newly captured current UI (including dated Front Page briefings, Previous Coverage, custom topic previews, offline-first PWA, and passkey/device-code auth).
  - Annotate the `docs/media/edition-promo.mp4` callout as an earlier preview recorded before the Front Page and mobile redesign so visitors know why it differs from the live captures.
  - Update Quick start and Configuration auth notes so they match `EDITION_AUTH_DISABLED=false`, first-run onboarding, passkeys, and `edition reset-password`.
- **`DESIGN.md`, `PRODUCT.md`, `.impeccable/surfaces/site-templates-home-html.md`, `site/static/CREDITS.md`:**
  - Update `DESIGN.md` and `PRODUCT.md` to record the new gallery-light design system, self-hosted `Newsreader` + `Inter` font tokens, progressive JS role, and updated product capabilities (without "attention firewall", "Techmeme", or Twitter/Threads claims).
  - Remove `site/static/leica-q3.webp`, `site/static/leica-q3.webp.json`, and `site/art/q3-contour.svg`, and update `site/static/CREDITS.md` to credit self-hosted `Newsreader`, self-hosted `Inter`, and the real public-feed screenshots captured with `edition-capture-screenshots`.

### 5.5 Builder and Test Updates (`cmd/edition-site`, `site/site_test.go`)

- `cmd/edition-site/main.go`:
  - Copy all 7 PNGs (`edition-front-page.png`, `edition-desktop.png`, `edition-reader-open.png`, `edition-custom-topics.png`, `edition-manage-feeds.png`, `edition-saved.png`, `edition-mobile.png`) from `docs/media/` into `media/`.
  - Update homepage `<title>` and meta `<description>` to reflect the new positioning (e.g., `Edition | Calm briefings from your RSS feeds`).
  - Continue rendering `/setup/` from `docs/setup.md` via Goldmark and copying `llms.txt`, `docs/setup.md`, and `site/static/*` (including `edition.js` and `fonts/inter-latin.woff2`).
- `cmd/edition-site/main_test.go` and `site/site_test.go`:
  - Test the updated 7-screenshot manifest and all asset/font/script links under the `/edition/` subpath prefix.
  - Replace the blanket "zero `<script>` tag" error with a strict progressive-enhancement check: any `<script>` must use a local relative `src` (no inline `<script>`, no external URLs, no `javascript:` hrefs), and the static HTML must still expose all headings, setup commands, screenshot `<a href="media/...">` links, and `llms.txt` without running JS.
  - Update `llms.txt` assertions to match the updated auth-aware runbook.

### 5.6 Verification Plan

1. Run `edition-capture-screenshots` and visually inspect all 7 newly generated PNGs in `docs/media/` using `read_file` to confirm crisp typography, zero clipping, zero personal data, and accurate representation of every feature.
2. Run `go test -race ./cmd/edition-site ./site` and `make site`.
3. Serve `site/dist/` over a local HTTP server (including testing under an `/edition/` subpath as well as `/`) and inspect rendered screenshots in headless Chrome across:
   - Desktop (`1440x900`): opening hero viewport, scrolled tour/triage/mobile/self-hosting/install bands, interactive tab switch + lightbox open, and `/setup/` with Copy buttons.
   - Mobile (`390x844`): opening hero viewport, scrolled sections, and `/setup/`.
   - Confirm zero console errors, zero broken images/fonts, zero horizontal overflow, clean scrolled header separation, and WCAG AA contrast.
4. Run full repo tests (`go test -race -count=1 ./...`) and dispatch a `lunaroute/glm-5.3` review delegate before handing off to Jesse.

## 6. Left to the Builder

- Exact final headline and paragraph wording (must honor Strunk's *Elements of Style*, Jesse's ban on "attention firewall" / "Techmeme" branding, zero em-dashes, and zero Twitter/Threads promises).
- Exact CSS spacing, responsive grid breakpoints, lightbox transition timing (`160ms–220ms cubic-bezier(0.22, 1, 0.36, 1)`), and `@media (prefers-reduced-motion: reduce)` handling.
- Exact source package / script structure inside `/home/jesse/.local/share/toolsmith/tools/` for `edition-capture-screenshots` (so long as it satisfies the CLI contract, `--help`, curated public OPML import + real pipeline execution, `next_poll_at` freeze before shoot, and crisp 7-shot capture).
- Exact public OPML feed selection (must be reliable public RSS/Atom feeds spanning overlapping tech/dev/photography/hardware beats so real multi-source clusters and topic briefs form cleanly without any personal subscriptions).

## 7. Calls Made by Us (Flagged for Check on Read)

- **Poller freeze during screenshot shoot:** Verified in `internal/feeds/poller.go:258-263` that pushing `next_poll_at` to `now + 24h` after the initial poll and clustering settle prevents background polls from mutating state mid-capture without changing Edition's backend.
- **Self-hosted `Inter` variable font:** Bundle `site/static/fonts/inter-latin.woff2` (SIL OFL 1.1) alongside the existing `newsreader-latin.woff2` so the marketing site matches Edition's exact `Newsreader` + `Inter` pairing with zero external font CDNs.
- **Progressive JS contract:** Allow a single local deferred script (`assets/edition.js`, ~2-4 KB, zero external deps) for interactive screenshot tab keyboard support, full-screen lightbox zoom, copy-code buttons on `/setup/`, and scrolled sticky-header separation, while testing that every heading, screenshot link, setup command, and `llms.txt` link renders in static HTML without scripts.
- **README & promo video alignment:** Sync `README.md` to drop "attention firewall", embed `edition-front-page.png` alongside the refreshed captures, update auth setup notes, and annotate `edition-promo.mp4` as an earlier preview rather than re-rendering video.
