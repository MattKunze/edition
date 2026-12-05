---
name: Edition marketing site
description: Gallery-light editorial showcase matching the Edition reader, paired with human and agent installation guides.
colors:
  paper: "#fcfdfd"
  surface: "#f6f7f9"
  surface-elevated: "#ffffff"
  border: "#e4e7ec"
  border-subtle: "#eef0f3"
  ink: "#111318"
  prose: "#252a33"
  muted: "#4b5262"
  cobalt: "#1d4ed8"
  cobalt-hover: "#1e40af"
  cobalt-soft: "#eef3ff"
  amber: "#b45309"
typography:
  display:
    fontFamily: "Newsreader, Georgia, Cambria, 'Times New Roman', serif"
    fontWeight: 500
    lineHeight: 0.98
    letterSpacing: "-0.035em"
  body:
    fontFamily: "Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif"
    fontWeight: 400
    lineHeight: 1.6
rounded:
  button: "0.5rem"
  frame: "0.75rem"
  code: "0.5rem"
  phone: "1.75rem"
components:
  primary-cta:
    backgroundColor: "{colors.cobalt}"
    textColor: "{colors.surface-elevated}"
    rounded: "{rounded.button}"
    padding: "0.75rem 1.25rem"
---

# Design System: Edition marketing site

## Overview

**The reader, right on the cover.** Open cleanly in Edition's own light gallery palette (`#fcfdfd` paper, `#f6f7f9` secondary surfaces, `#111318` ink, `#1d4ed8` cobalt) and place a full-width capture of the dated Front Page right above the fold. Every section shows real product captures generated from live public feeds, followed by plain-language explanations of how Edition works and how to install it.

## Colors

Use `--paper` (`#fcfdfd`) and `--surface` (`#f6f7f9`) for alternating editorial bands separated by `1px` `--border` (`#e4e7ec`) hairlines. Keep body prose in `--prose` (`#252a33`) and secondary notes in `--muted` (`#4b5262`, WCAG AA > 7:1 contrast). Reserve `--cobalt` (`#1d4ed8`) for the primary CTA, active switcher state, and inline links, and `--amber` (`#b45309`) sparingly for Saved/bookmark details. Close the page on a full-bleed `--ink` (`#111318`) installation band.

## Typography

Self-host exactly two font families with zero remote font CDNs: `Newsreader` (variable) for the wordmark, `h1`, and section `h2` headings, and `Inter` (variable, `tabular-nums`) for all body copy, `h3` headings, controls, navigation, and captions. Use system monospace strictly for terminal blocks, code tokens, and `<kbd>` shortcuts. Maintain a strict 3-size body scale below the hero (`--text-heading`, `--text-body`, `--text-sm`), keeping prose under `62ch` wide.

## Layout

Open with a centered, full-width headline, one concise sentence, a single primary CTA button (`Set up Edition`, with a quiet `llms.txt` link for agents), and a wide framed desktop capture of Edition's Front Page. Below the fold, alternate full-bleed stages, a 6-view segmented screenshot tour, asymmetric editorial reading and mobile splits, a hairline 2x2 self-hosting grid, and a dark install band. Keep the sticky header borderless at `y = 0` and apply frosted surface + hairline separation once scrolled.

## Components

The 6-view product tour uses native radio inputs styled as a connected segmented control so switching views works without JavaScript via CSS `:has()`. A lightweight deferred `assets/edition.js` adds keyboard tab support, a native `<dialog>` full-size lightbox for captures, scrolled sticky-header separation, and one-click `Copy` buttons on `/setup/` terminal blocks.

## Do's and Don'ts

Show real live captures of the current app; never hand-code fake mock UI widgets that drift from `web/`. Describe what Edition actually does plainly without buzzword branding or unshipped feature promises. Keep marketing pages independent of the running reader, a login, and external CDNs, with every internal URL relative so `/` and `/edition/` work identically. Credit fonts and captures in [site/static/CREDITS.md](site/static/CREDITS.md).
