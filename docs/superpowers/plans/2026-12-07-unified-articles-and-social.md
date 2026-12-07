# Unified Articles & Social Panel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Combine Edition's split cluster **Sources** list and **Reading notes** panel into one fluent collapsible **Articles & social** drawer placed directly below each story's action bar, backed by a single **Collapse articles & social** setting.

**Architecture:** Build one reusable `StoryContextPanel` component using Edition's inset card and continuous broadsheet timeline rail (`rounded-lg border border-border-subtle bg-surface/50` + `ml-3.5 border-l border-border pl-4 pr-3.5`). `StoryCard` passes cluster member `SubArticleRow` items (styled on the same timeline rail) alongside `item.voices` using the existing `sourcesFolded` / `onToggleSubArticles` state so desktop `→`/`←` keyboard navigation drives the unified drawer seamlessly, while standalone articles and `ExpandedArticle` render the exact same component in social-only mode (`Social`). Consolidate `collapseSources` and `collapseVoices` onto `collapseSources`.

**Tech Stack:** React 19, TypeScript, Tailwind CSS v4 (semantic dark-mode tokens), Vitest + Testing Library, Vite, Go (`./site` copy test).

**Spec:** `docs/superpowers/specs/2026-12-07-unified-sources-and-reading-notes-design.md`

## Global Constraints

- Zero Go backend, SQLite schema, or API changes.
- Zero backward-compatibility shims for the removed `collapseVoices` key in `uxSettings.ts`.
- All UI classes must use Edition's semantic dark-mode tokens and pass `web/src/components/darkModeAudit.test.ts`.
- Mobile touch targets must stay at least `min-h-[44px]`, with zero horizontal overflow (`overflowX: 0`) at `375px` and `466px` iPhone Duo widths.
- Untrusted social strings and URLs must render strictly as JSX text nodes and pass through `safeExternalUrl()` (`referrerPolicy="no-referrer"` on avatars).
- Public copy (`README.md`, `CHANGELOG.md`) must obey `marketing-copy-framing.md` (zero emdashes, keep the verified Nerdticker & Mike Masnick credit, valid `CHANGELOG.md` format passing `changelog.test.ts` and `go test ./site`).
- Follow strict TDD (write failing test, verify RED, implement minimal code, verify GREEN, commit).

## Review Focus

1. **Muting the final social post on a clustered story that still has articles:** The inline `Muted ... [Undo]` strip must remain visible beneath the articles inside the unified card without disturbing open `SubArticleRow` items, and undoing restores the social section cleanly.
2. **Keyboard `→` / `←` flow when `collapseSources` starts folded:** Pressing `→` expands the unified `Articles & social` drawer (`aria-expanded="true"`), pressing `→` again opens the first member article (`sub-itemIndex-0`), pressing `←` closes the article, and pressing `←` again folds the drawer.
3. **Standalone article with 1 social post where unmute returns `false`:** Header displays `Social`, muting keeps the panel mounted with `Undo`, and a `false` return from `onUnmuteAccount` keeps `Undo` visible and renders `role="alert"`.
4. **Articles-only clustered story (`voices` absent or empty):** Header displays `Articles` (`2 articles`), inner `ARTICLES` / `SOCIAL` kickers are omitted, and the `Show all ... posts` footer is not rendered.
5. **Narrow mobile header & action strip (`375px` / `466px` Duo):** Removing the redundant `N sources` button leaves `[Read] [Save] [Earlier] [Tune]` uncluttered; header counts (`3 articles · 2 followed · 5 posts`) and long unbroken handles wrap safely inside `min-w-0` with `min-h-[44px]` touch targets.

---

### Task 1: Consolidate Collapse Setting and Social Scope Copy

**Files:**
- Modify: `web/src/lib/uxSettings.ts`
- Modify: `web/src/lib/uxSettings.test.ts`
- Modify: `web/src/components/SettingsModal.tsx`
- Modify: `web/src/components/SettingsModal.test.tsx`
- Modify: `web/src/components/FeedManagerModal.tsx`
- Modify: `web/src/components/SocialSourcesPanel.test.tsx`

**Interfaces:**
- Consumes: existing `UxSettings.collapseSources` (`'mobile' | 'always' | 'never'`) and `areSourcesCollapsedByDefault(collapseSources, isMobileViewport)`.
- Produces:
  - `UxSettings` without `collapseVoices` (and without `CollapseVoicesPreference` / `areVoicesCollapsedByDefault`).
  - `SettingsModal` Reading section with one `PillGroup` labeled `"Collapse articles & social"` (`description="Keep cluster articles and social commentary closed until you expand them."`) writing `{ collapseSources }`.
  - `FeedManagerModal` social options dropdown labeled `"Social scope"` (`aria-label="Social scope"`).

- [ ] **Step 1: Write failing tests in `uxSettings.test.ts`, `SettingsModal.test.tsx`, and `SocialSourcesPanel.test.tsx`**

  - In `web/src/lib/uxSettings.test.ts`: remove `collapseVoices` / `areVoicesCollapsedByDefault` assertions and assert `'collapseVoices' in DEFAULT_UX_SETTINGS` is `false` and `coerceUxSettings` ignores unknown `collapseVoices` keys cleanly while preserving `collapseSources` (`'mobile' | 'always' | 'never'`).
  - In `web/src/components/SettingsModal.test.tsx`: assert `screen.getByRole('radiogroup', { name: 'Collapse articles & social' })` exists, clicking `Always` / `Never` / `Mobile only` emits `{ collapseSources: ... }`, and neither `'Collapse sources'` nor `'Collapse reading notes'` exists.
  - In `web/src/components/SocialSourcesPanel.test.tsx`: update `getByLabelText('Notes scope')` assertions to `getByLabelText('Social scope')`.

- [ ] **Step 2: Run targeted tests to verify RED**

  Run: `npm --prefix web test -- --run src/lib/uxSettings.test.ts src/components/SettingsModal.test.tsx src/components/SocialSourcesPanel.test.tsx`
  Expected: FAIL on missing `'Collapse articles & social'`, `'Social scope'`, and `'collapseVoices' in DEFAULT_UX_SETTINGS`.

- [ ] **Step 3: Implement settings & copy cleanup**

  - `web/src/lib/uxSettings.ts`: remove `CollapseVoicesPreference`, `collapseVoices` from `UxSettings` & `DEFAULT_UX_SETTINGS`, `COLLAPSE_VOICES`, `areVoicesCollapsedByDefault`, and `collapseVoices` coercion.
  - `web/src/components/SettingsModal.tsx`: remove `COLLAPSE_VOICES_OPTIONS` and the second `PillGroup`; rename the single `PillGroup` to `label="Collapse articles & social"` and `description="Keep cluster articles and social commentary closed until you expand them."` bound to `settings.collapseSources`.
  - `web/src/components/FeedManagerModal.tsx`: rename `Notes scope` label and `aria-label` to `Social scope`.

- [ ] **Step 4: Run targeted tests to verify GREEN**

  Run: `npm --prefix web test -- --run src/lib/uxSettings.test.ts src/components/SettingsModal.test.tsx src/components/SocialSourcesPanel.test.tsx`
  Expected: PASS (0 failures).

- [ ] **Step 5: Commit Task 1**

  ```bash
  git add web/src/lib/uxSettings.ts web/src/lib/uxSettings.test.ts web/src/components/SettingsModal.tsx web/src/components/SettingsModal.test.tsx web/src/components/FeedManagerModal.tsx web/src/components/SocialSourcesPanel.test.tsx
  git commit -m "Consolidate collapse setting into Collapse articles & social and rename Social scope"
  ```

---

### Task 2: Build Unified `StoryContextPanel` and Timeline-Aligned `SubArticleRow`

**Files:**
- Create: `web/src/components/StoryContextPanel.tsx`
- Create: `web/src/components/StoryContextPanel.test.tsx`
- Modify: `web/src/components/SubArticleRow.tsx`
- Delete: `web/src/components/StoryVoicesPanel.tsx` (after Task 3 swaps imports, or remove in Task 3 so Task 2 compiles cleanly standalone!)
- Modify: `web/src/components/darkModeAudit.test.ts` (in Task 3 alongside removal)

**Interfaces:**
- Consumes: `SocialVoice`, `SocialVoiceRef`, `StoryVoicesSummary` from `../api/types`, `formatAge` from `../lib/format`, `safeExternalUrl` from `../lib/url`.
- Produces:
  ```ts
  export interface StoryContextPanelProps {
    storyKind: 'cluster' | 'article'
    storyId: number
    articleCount?: number
    articlesContent?: ReactNode
    voices?: StoryVoicesSummary
    open?: boolean
    defaultCollapsed?: boolean
    onToggleOpen?: () => void
    onLoadAllVoices?: (kind: 'cluster' | 'article', id: number, refresh?: boolean) => Promise<StoryVoicesSummary>
    onMuteAccount?: (accountId: number) => Promise<boolean | void> | boolean | void
    onUnmuteAccount?: (accountId: number) => Promise<boolean | void> | boolean | void
  }
  export function StoryContextPanel(props: StoryContextPanelProps): JSX.Element | null
  ```
- `SubArticleRow` adds optional `showDivider?: boolean` and `onTimeline?: boolean` props (default `false` so existing callers remain green until Task 3, and when `onTimeline` is `true` renders the shared timeline rail dot `-left-[20px] top-[14px] h-[7px] w-[7px] rounded-full`, `bg-muted` unread / `border-[1.5px] border-subtle bg-canvas` read, plus `border-t border-border-subtle` dividers matching `VoiceRow`).

- [ ] **Step 1: Write failing unit tests in `web/src/components/StoryContextPanel.test.tsx`**

  Cover all behaviors and Review Focus items 1, 3, 4, and 5:
  - Returns `null` when `articleCount` is 0/omitted and voices are empty with no undo strip or mute error.
  - **Articles-only mode** (`articleCount={2}`, no voices): header shows `Articles` and `2 articles` (`1 article` singular), `aria-label="Articles"`, no `ARTICLES`/`SOCIAL` inner kickers, no `Show all ... posts` footer, controlled `open` + `onToggleOpen` drives disclosure cleanly.
  - **Social-only mode** (`articleCount={0}`, voices present): header shows `Social` and `2 followed · 5 posts` (or `1 post` / `4 posts` when `followed_count === 0`), `aria-label="Social"`, no inner `SOCIAL` kicker, uncontrolled `defaultCollapsed` syncs prop changes.
  - **Combined mode** (`articleCount={3}` + voices): header shows `Articles & social` and `3 articles · 2 followed · 5 posts` (or `3 articles · 5 posts` when `followed_count === 0`), `aria-label="Articles & social"`, expanded body renders `ARTICLES` kicker above `articlesContent` and `SOCIAL` kicker (with `border-t border-border-subtle`) above the social timeline rail.
  - **All preserved social panel guarantees:** up to 3 timeline-ruled posts with solid cobalt / hollow dots + `sr-only` `(you follow)` / `(wider network)`, provenance verbs (`linked it`, `quoted it`, `discussing it`), platform label, grouped `time + Mute` (`min-h-[44px] -my-2.5 sm:my-0 sm:min-h-[26px]`), emoji-safe `initialsFor`, XSS/URL sanitization via `safeExternalUrl()`, serif `Also passed along by ...` wrapping cleanly (`min-w-0 break-words`), `Show all N posts` / `Show all 1 post` / `Show fewer` with `fetchGenRef` story-switch guard and 44px `Retry` target.
  - **Reversible Mute / Undo edge cases:**
    - Muting the last social post on a clustered story (`articleCount={2}`) keeps the inline `Muted Alice. Their posts won't appear on stories.` + `Undo` strip mounted beneath `articlesContent`, and clicking `Undo` restores the post.
    - Muting the last social post on a standalone article (`articleCount={0}`) keeps the panel mounted with `Undo`, and when `onUnmuteAccount` resolves `false` or rejects, keeps `Undo` mounted and renders `role="alert"`.
    - When `onMuteAccount` resolves `false` or rejects, clears `mutedUndo` and shows `role="alert"`.

- [ ] **Step 2: Run new test file to verify RED**

  Run: `npm --prefix web test -- --run src/components/StoryContextPanel.test.tsx`
  Expected: FAIL (`Failed to resolve import "./StoryContextPanel"`).

- [ ] **Step 3: Implement `StoryContextPanel.tsx` and update `SubArticleRow.tsx`**

  - Create `web/src/components/StoryContextPanel.tsx` implementing the exact adaptive disclosure header (`data-testid="story-context-toggle"`, `aria-expanded`, `focus-visible:-outline-offset-2`, `min-h-[44px] sm:min-h-[40px]`), controlled/uncontrolled open state, seamless `ARTICLES` + `SOCIAL` sections on Edition's inset card (`rounded-lg border border-border-subtle bg-surface/50`), and all hardened social-note behaviors carried over from `StoryVoicesPanel.tsx` (updating `"note"`/`"notes"` copy to `"post"`/`"posts"` and `"Their notes"` to `"Their posts"`).
  - Update `web/src/components/SubArticleRow.tsx` to support `onTimeline?: boolean` and `showDivider?: boolean` with the timeline dot (`-left-[20px] top-[14px] h-[7px] w-[7px] rounded-full`), crisp compact padding, and hairline dividers so articles and social posts align pixel-for-pixel along the same rail.

- [ ] **Step 4: Run targeted tests to verify GREEN**

  Run: `npm --prefix web test -- --run src/components/StoryContextPanel.test.tsx`
  Expected: PASS (0 failures).

- [ ] **Step 5: Commit Task 2**

  ```bash
  git add web/src/components/StoryContextPanel.tsx web/src/components/StoryContextPanel.test.tsx web/src/components/SubArticleRow.tsx
  git commit -m "Add unified StoryContextPanel and timeline-aligned SubArticleRow"
  ```

---

### Task 3: Wire `StoryCard`, `StreamList`, `ExpandedArticle`, `App`, Tests, and Docs

**Files:**
- Modify: `web/src/components/StoryCard.tsx`
- Modify: `web/src/components/StreamList.tsx`
- Modify: `web/src/components/ExpandedArticle.tsx`
- Modify: `web/src/App.tsx`
- Delete: `web/src/components/StoryVoicesPanel.tsx`
- Delete: `web/src/components/StoryVoicesPanel.test.tsx`
- Modify: `web/src/components/darkModeAudit.test.ts`
- Modify: `web/src/components/StreamList.test.tsx`
- Modify: `web/src/App.test.tsx`
- Modify: `README.md`
- Modify: `CHANGELOG.md`

**Interfaces:**
- Consumes: `StoryContextPanel` (`StoryContextPanelProps`), `SubArticleRow` (`onTimeline`, `showDivider`), `areSourcesCollapsedByDefault` from `uxSettings.ts`.
- Produces:
  - `StoryCard`, `StreamList`, and `ExpandedArticle` without `defaultVoicesCollapsed` (using `defaultSourcesCollapsed` everywhere).
  - `StoryCard` renders one `StoryContextPanel` directly below `<footer className="edition-action-strip">`, removing the `N sources` action strip button, the old `<StoryVoicesPanel>` above the footer, and the old `<section aria-label="Sources for ...">` below the footer.
  - `ExpandedArticle` renders `<StoryContextPanel storyKind="article" storyId={article.id} voices={voices} defaultCollapsed={defaultSourcesCollapsed} ... />`.

- [ ] **Step 1: Update integration tests first (`StreamList.test.tsx`, `App.test.tsx`, `darkModeAudit.test.ts`) to assert unified drawer behavior**

  - `web/src/components/darkModeAudit.test.ts`: replace `'components/StoryVoicesPanel.tsx'` with `'components/StoryContextPanel.tsx'`.
  - `web/src/components/StreamList.test.tsx`:
    - Update `Sources (2)` assertions to check the unified `StoryContextPanel` disclosure button (`Articles` / `2 articles` or `Articles & social`) and verify the `N sources` action-strip button is gone.
    - Add a test rendering a clustered story with BOTH member articles AND `voices`, asserting the single `Articles & social` drawer sits below the `Cluster actions` footer, shows `ARTICLES` and `SOCIAL` sections together, and toggles both with one click.
    - Update standalone-article social tests from `defaultVoicesCollapsed` / `'Reading notes'` to `defaultSourcesCollapsed` / `'Social'`.
  - `web/src/App.test.tsx`:
    - Update `Sources (2)` and `2 sources` assertions in keyboard `ArrowRight`/`ArrowLeft` tests (Review Focus item 2!) to assert `data-testid="story-context-toggle"` `aria-expanded="false"` -> `ArrowRight` -> `aria-expanded="true"` + member article visible -> `ArrowRight` -> `sub-1-0` opens -> `ArrowLeft` closes -> `ArrowLeft` focuses card -> `ArrowLeft` folds drawer!
    - Update `Notes scope` -> `Social scope` and `defaultVoicesCollapsed` assertions to `defaultSourcesCollapsed` / `collapseSources`.

- [ ] **Step 2: Run integration tests to verify RED**

  Run: `npm --prefix web test -- --run src/components/StreamList.test.tsx src/App.test.tsx src/components/darkModeAudit.test.ts`
  Expected: FAIL because `StoryCard`, `StreamList`, `ExpandedArticle`, and `App` still render the old split panels and `defaultVoicesCollapsed`.

- [ ] **Step 3: Wire `StoryCard.tsx`, `StreamList.tsx`, `ExpandedArticle.tsx`, `App.tsx`, remove superseded `StoryVoicesPanel.*`, and update `README.md` & `CHANGELOG.md`**

  - `web/src/components/StoryCard.tsx`:
    - Remove `defaultVoicesCollapsed` prop and `IconLibrary` import (if unused).
    - Remove the `N sources` button from `<footer className="edition-action-strip">`.
    - Remove the `<StoryVoicesPanel>` above the footer and the `<section aria-label="Sources for ...">` below the footer.
    - Directly below `<footer>` (and above `PreviousCoveragePanel`), render `<StoryContextPanel>`:
      - When `item.kind === 'cluster' && sourceCount > 0`: pass `open={!sourcesFolded}`, `onToggleOpen={() => onToggleSubArticles(item.id)}`, `articleCount={sourceCount}`, `articlesContent={<ol className="ml-3.5 border-l border-border pl-4 pr-3.5 py-2">{item.articles.map((article, subIndex) => <SubArticleRow ... onTimeline showDivider={subIndex > 0} />)}</ol>}`, `voices={item.voices}`, and voice callbacks.
      - Else when `item.voices` is defined: pass `defaultCollapsed={defaultSourcesCollapsed}`, `voices={item.voices}`, and voice callbacks.
  - `web/src/components/StreamList.tsx` & `web/src/App.tsx`: remove `defaultVoicesCollapsed` & `areVoicesCollapsedByDefault` imports/props; wire `defaultSourcesCollapsed` cleanly.
  - `web/src/components/ExpandedArticle.tsx`: swap `StoryVoicesPanel` -> `StoryContextPanel` and `defaultVoicesCollapsed` -> `defaultSourcesCollapsed`.
  - Delete `web/src/components/StoryVoicesPanel.tsx` and `web/src/components/StoryVoicesPanel.test.tsx` (also check `Icons.tsx` for unused `IconLibrary` if no other caller exists).
  - Update `README.md` (Bluesky bullet: `Articles & social`, keeping `## Credits` for Nerdticker and Mike Masnick intact, zero emdashes, obeying `marketing-copy-framing.md`) and `CHANGELOG.md` (`2026-12-07` entry updated to describe the unified collapsible **Articles & social** drawer and single **Collapse articles & social** setting, keeping the Nerdticker credit and zero emdashes).

- [ ] **Step 4: Run full verification suite to verify GREEN**

  Run:
  ```bash
  npm --prefix web run typecheck
  npm --prefix web test -- --run
  npm --prefix web run build
  go vet ./...
  go test -count=1 ./site ./cmd/edition-site
  ```
  Expected: ALL commands exit 0 with 0 failures (including `darkModeAudit.test.ts` and `changelog.test.ts`).

- [ ] **Step 5: Commit Task 3**

  ```bash
  git status -s
  git add web/src/components/StoryCard.tsx web/src/components/StreamList.tsx web/src/components/StreamList.test.tsx web/src/components/ExpandedArticle.tsx web/src/App.tsx web/src/App.test.tsx web/src/components/darkModeAudit.test.ts web/src/components/Icons.tsx README.md CHANGELOG.md
  git rm web/src/components/StoryVoicesPanel.tsx web/src/components/StoryVoicesPanel.test.tsx
  git commit -m "Unify cluster Articles and Social commentary into StoryContextPanel"
  ```

---

### Post-Implementation Gate (Before Merge & Deploy)

- Run 2 read-only `vertex-arc/gemini-4-hydrogen` code review rounds over `main..HEAD` and fix any findings with TDD.
- Build a scratch embedded binary (`CGO_ENABLED=0 go build -tags embed`) and visually audit in Chrome (Light & Dark, Desktop `1280x900` + iPhone Duo `466x678`) with both a clustered story having Articles + Social AND a standalone Social story (`overflowX: 0`, 44px mobile touch targets, `→`/`←` keyboard flow, inline `Mute`/`Undo`).
- Fast-forward merge to `main`, `docker compose up -d --build`, verify live health & bundle on `https://magic-kingdom.trout-rigel.ts.net`, push `origin/main`, and remove the worktree and branch.
