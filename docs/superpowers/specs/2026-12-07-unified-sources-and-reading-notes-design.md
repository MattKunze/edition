# Unified Articles & Social Panel Design

**Date:** 2026-12-07
**Status:** Approved by Jesse
**Scope:** Small focused frontend change (~200-250 production LOC; zero Go backend changes)

## Intent and Why

Today, clustered stories in Edition split member articles and Bluesky commentary into two separate collapsible panels straddling the action bar: **Reading notes** sits in an inset disclosure card above `[Mark read] [Save] [N sources] [Previous coverage]`, while **Sources (N)** sits below the action bar as a second timeline list, controlled by two separate settings (`Collapse sources` and `Collapse reading notes`). That creates visual duplication, two toggle controls for closely related context, and a crowded mobile action strip. Additionally, "Reading notes" sounded like personal user highlights rather than social posts.

Combining them into one fluent **Articles & social** drawer gives every story a single calm place to expand both reporting articles and social commentary while keeping action buttons immediately reachable under the overview.

## Goals, Non-Goals, and Anti-Goals

- **Goals:**
  - Unify cluster **Articles** and **Social** commentary into one collapsible inset disclosure card with adaptive headers and one continuous broadsheet timeline rail.
  - Keep desktop `→` / `←` and `j` / `k` keyboard reading completely fluent: `→` opens the unified drawer when collapsed, then steps directly into the first member article (`sub-itemIndex-0`), and `←` steps back out and folds the drawer.
  - Simplify the action strip by removing the redundant `N sources` button (giving mobile 375px / 466px Duo action strips generous room).
  - Unify the two collapse settings under **Settings -> Reading** into a single **Collapse articles & social** control (`Mobile only`, `Always`, `Never`), and update **Manage Feeds -> Social** scope label to **Social scope**.
  - Keep standalone articles with social posts (`articleCount === 0`) and standalone `ExpandedArticle` views rendering cleanly with the exact same visual language (`Social`).
- **Non-goals:**
  - No Go backend, SQLite schema, or API changes.
  - No changes to **Previous coverage** (archive lookback stays its own on-demand button and panel because it fetches historical coverage lazily).
  - No interleaved mixing of articles and social posts on the same unsorted list.
- **Anti-goals:**
  - Expanding long source articles must never push `Mark read`, `Save`, `Previous coverage`, or `More`/`Less` off-screen below expanded article bodies.
  - Muting a story's final social post must never silently hide the inline `Undo` confirmation strip or disrupt expanded articles.

## Approaches Considered

1. **One collapsible card, two seamless groups on one rail (`Articles & social`, selected):** Single disclosure bar directly below the action strip. Expanding reveals member **Articles** on top and **Social** posts (followed voices first, wider network, `Also passed along by ...`, inline `Mute`/`Undo`) directly below on the same editorial rail. Best scan speed, preserves linear `→`/`←` keyboard reading, eliminates duplicate controls, and avoids colliding with `Feeds` in the sidebar.
2. **One collapsible card with switched tabs (`Articles` | `Social`):** Shorter vertical height when a story has many of both, but hides social commentary behind a second tap and fragments the reading flow.
3. **Single interleaved chronological/ranked timeline:** Conceptually one list, but mixing full expandable articles with short italicized social quotes hurts scannability for both.

## Visual Layout & Behavior

### Placement on `StoryCard`

1. Story kicker (`source · 2h · Topic`)
2. Serif headline + overview/summary (or standalone preview)
3. Action strip (`[Mark read] [Save] [Previous coverage] ... [More] [Less]` on desktop; `[Read] [Save] [Earlier] [Tune]` on mobile; redundant `N sources` button removed)
4. **Unified Articles & social drawer** (directly below the action strip, using Edition's inset card grammar `rounded-lg border border-border-subtle bg-surface/50`)
5. `PreviousCoveragePanel` (when `Previous coverage` is toggled open)

### Adaptive Disclosure Header (44px mobile / 40px desktop)

- **Both articles and social posts present:**
  ```text
  +-------------------------------------------------------------------+
  | Articles & social                 3 articles · 2 followed · 5 posts v |
  +-------------------------------------------------------------------+
  ```
  (When `followedCount === 0`: `3 articles · 5 posts` or `1 article · 1 post`; counts wrap gracefully with `overflowX: 0` on 375px / 466px.)
- **Only articles (`articles.length > 0`, no social posts/undo):**
  `Articles` on left, `3 articles` (or `1 article`) on right.
- **Only social posts (`articles.length === 0`, standalone article or social link):**
  `Social` on left, `2 followed · 5 posts` (or `5 posts` / `1 post`) on right.
- **Neither present:** renders `null`.

### Expanded Body (Single Continuous Editorial Grammar)

```text
+-------------------------------------------------------------------+
| Articles & social                 3 articles · 2 followed · 5 posts ^ |
+-------------------------------------------------------------------+
|  ARTICLES  (tiny uppercase kicker shown only when both groups exist)
|  | • Ars Technica · 2h                                   [☆] [↗]
|  |   Headline of member article (click or -> expands inline)
|  |   Brief excerpt...
|  | • The Verge · 3h                                      [☆] [↗]
|  |   Second reporting article...
+-------------------------------------------------------------------+
|  SOCIAL  (tiny uppercase kicker shown only when both groups exist)
|  | ● MM Mike Masnick @masnick.com linked it · Bluesky    1h  Mute
|  |   "Italic Newsreader margin commentary..."
|  | ○ SP Samir Patel @samir.dev linked it · Bluesky      47m  Mute
|  |   "Wider-network commentary..."
|  |   Also passed along by Carol Lin and Dan Park.
|  +----------------------------------------------------------------+
|  | Show all 5 posts                                               |
+-------------------------------------------------------------------+
```

- **Dot & typography distinction:**
  - Member article rows (`SubArticleRow`) sit on the shared left rail (`ml-3.5 border-l border-border pl-4 pr-3.5 py-2`) with a subtle editorial dot (`bg-muted` when unread, hollow subtle ring when read), publisher metadata, headline, brief excerpt (2 lines on compact, 3 on desktop), quick Save/Open actions, and inline `ExpandedArticle` expansion on click or `→`.
  - Followed social posts keep the **solid cobalt dot** (`bg-cobalt`, `sr-only` `(you follow)`) + cobalt display name + italic Newsreader quote; wider-network posts keep the **hollow dot** (`border-subtle bg-canvas`, `sr-only` `(wider network)`) + ink display name.
  - When only one group exists (only Articles OR only Social), the inner uppercase sub-kicker (`ARTICLES` / `SOCIAL`) is omitted so there is no redundant label directly under the disclosure header.
- **Reversible Mute / Undo:**
  - Stays inline inside the Social section (`Muted {name}. Their posts won't appear on stories.` + `Undo`). Muting the last social post on a clustered story keeps the `Undo` strip visible cleanly below the articles. Muting the last social post on a standalone article keeps the card mounted with the `Undo` strip until undone or unmounted.

### State, Keyboard, and Settings

- **Single collapse state per card:**
  - On clustered stories, `StoryCard` passes controlled `open={!sourcesFolded}` and `onToggle={() => onToggleSubArticles(item.id)}` into the unified panel so clicking the disclosure header, pressing `→` (expand drawer -> open first article), and pressing `←` (close article -> focus card -> fold drawer) all drive the exact same single drawer state.
  - On standalone articles (social only), the panel manages its own open state initialized from `!defaultSourcesCollapsed` (synced on setting/viewport change).
- **Unified Setting (`uxSettings.ts`, `SettingsModal.tsx`):**
  - Consolidate `Collapse sources` and `Collapse reading notes` into one setting under **Settings -> Reading**: **Collapse articles & social** (`Mobile only` / `Always` / `Never`), stored in the existing `collapseSources` key (removing the redundant `collapseVoices` field added earlier today; no compatibility shim).
  - Update **Manage Feeds -> Social** dropdown label from `Notes scope` to `Social scope`.
  - Standalone non-embedded `ExpandedArticle.tsx` renders the same `Social` panel cleanly (using `articles={[]}` or `StoryVoicesPanel` rendered as the shared Social section).

## Decisions Left to the Builder

- Clean component composition (`StoryContextPanel.tsx` or unifying inside `StoryVoicesPanel.tsx` + `SubArticleRow.tsx` to avoid code duplication while keeping `StoryVoicesPanel` usable by standalone `ExpandedArticle.tsx`).
- Exact CSS pixel alignment of timeline dots across `SubArticleRow` and `VoiceRow` on Light/Dark Desktop `1280x900` and iPhone Duo `466x678`.
- Updating `CHANGELOG.md` and `README.md` to reflect the unified **Articles & social** drawer and single **Collapse articles & social** setting.
