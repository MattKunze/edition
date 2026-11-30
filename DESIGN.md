---
name: Edition marketing site
description: A story told in newsprint, followed by a working reader’s guide.
colors:
  paper: "#f8f9f6"
  ink: "#172139"
  muted: "#4b596a"
  rule: "#c9d0d2"
  blue: "#2545b9"
  blue-dark: "#193399"
  blue-paper: "#e7edf7"
  plate-line: "#809cef"
  focus: "#b74416"
  slip-shadow: "rgba(13, 26, 70, .19)"
  white: "#ffffff"
typography:
  display:
    fontFamily: "Newsreader, Georgia, 'Times New Roman', serif"
    fontWeight: 480
    lineHeight: 0.96
    letterSpacing: "-0.04em"
rounded:
  button: "0.3rem"
  code: "0.25rem"
  phone: "1.3rem"
components:
  install-link:
    backgroundColor: "{colors.blue}"
    textColor: "{colors.white}"
    rounded: "{rounded.button}"
    padding: "0.74rem 1.05rem"
---

# Design System: Edition marketing site

## Overview

**The Sunday camera page.** Start with one photographed object and the two publications that reported on it. Then show the reader that brought them together. This design applies to the standalone site in `site/`; the reader has its own interface.

## Colors

Use cobalt for the cover plate, links, and selected gallery view. Put reading matter on paper and the screenshot tour on blue paper. The dark ink band closes the page with the two install paths.

## Typography

Use the self-hosted Newsreader for the masthead, headlines, and the two source slips. Use the system sans for explanations, captions, and controls. Keep code in monospace and tutorial paragraphs at most 60ch wide.

## Layout

At wide widths, pair the headline with the camera and the setup tutorial with its contents. At 720px and below, keep the headline and action first, stack the plate, and offer guide navigation in a disclosure. Keep the source names inside the plate. Crop screenshots to their subject on a phone; preserve the full-resolution link.

## Components

The cover’s two source slips name the publications from the actual story. The gallery uses a native radio group: arrow keys change the exhibit, while its full-size link opens the original screenshot. The main install link goes to the human guide; its quieter neighbor opens the plain-text agent instructions.

## Do's and Don'ts

Show the reader doing the thing the copy describes. Credit artwork in [the asset notes](site/static/CREDITS.md). Reserve terminal commands for the guide, where people can select and copy them. Keep marketing pages independent of the app, a login, JavaScript, and remote image or font services.
