# Edition marketing site

Build a standalone static site for the person deciding whether to install Edition. Keep the reader at `/` on existing installations. The first screen tells a real story: two publications covered a Leica firmware release, and Edition brought both sources into one briefing. Show it rather than promising a quieter inbox.

## Direction contract

The [Impeccable surface brief](../../../.impeccable/surfaces/site-templates-home-html.md) records the cover composition, the source slips, and why the reading demonstration comes before installation. [DESIGN.md](../../../DESIGN.md) records the type, color, and layout of the resulting site.

## Deliverables and boundaries

Generate the human guide from `docs/setup.md` with the project's Goldmark dependency. Serve `llms.txt` as plain text at the site root. The two paths should safely reach a first feed and distinguish a healthy reader from enabled AI processing. Use only public assets and relative links. No changes to the reader, live instance, DNS, or public hosting settings.
