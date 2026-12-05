# Edition Agent Guidelines

Edition is a single-user, self-hosted editorial feed reader written in Go (pure-Go SQLite via `modernc.org/sqlite`, `CGO_ENABLED=0`) and React + TypeScript + Tailwind CSS v4 (`web/`), embedded into one binary with `-tags embed`.

## Changelog and Release Notes (Required)

Edition renders **Settings -> Releases** directly from the repository root `CHANGELOG.md` (bundled offline via Vite `?raw` import). Keep `CHANGELOG.md` updated as you work:

- **When to add an entry:** Add a concise bullet whenever you ship a user-facing feature, UI or UX change, CLI command, configuration change, or bugfix. Skip pure internal refactors, test-only tweaks, and WIP checkpoints.
- **Where to put it:** Add bullets under the top `## YYYY-MM-DD: Short title` section if today's date already has a heading, or add a new dated heading at the top of `CHANGELOG.md` (strictly newest date first). Always use a dated heading rather than `## Unreleased`; `changelog.test.ts` rejects non-dated `##` headings so entries cannot be silently hidden from the UI.
- **Required format (parsed by `web/src/lib/changelog.ts`):**
  ```markdown
  ## YYYY-MM-DD: Short release title

  ### Added
  - **Feature name:** Short plain-English summary for a reader.

  ### Changed
  - **Behavior change:** What changed and why it helps.

  ### Fixed
  - **Bug fixed:** What was broken and what works now.
  ```
- **Style:** Write for a human reader, lead with what changed in plain English, use inline `**bold**` and `` `code` `` sparingly, and avoid emdashes (`—`).
- **Verify:** Run `npm --prefix web test -- --run src/lib/changelog.test.ts` to confirm `CHANGELOG.md` parses cleanly and stays ordered newest-first.

## Quick Verification Commands

- Backend: `go vet ./...` and `go test -race -count=1 ./...`
- Frontend: `npm --prefix web run typecheck`, `npm --prefix web test -- --run`, and `npm --prefix web run build`
- Embedded binary: `CGO_ENABLED=0 go build -tags embed -o edition ./cmd/edition`
- Local Docker deploy (preserves `/data/edition.db` volume): `docker compose up -d --build` (never `docker compose down -v`)
