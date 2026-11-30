---
version: 1
slug: "site-templates-home-html"
primary_target: "site/templates/home.html"
related_targets: ["site/templates/setup.html"]
---

# Edition marketing site

Build a standalone static site for the person deciding whether to install Edition. Keep the reader at `/` on existing installations. The first screen tells a real story: two publications covered a Leica firmware release, and Edition brought both sources into one briefing. Show it rather than promising a quieter inbox.

## Direction contract

**Thesis.** An illustrated cover followed by a working reader’s guide. A reader understands the difference before seeing a terminal command.

**Own-world.** Cobalt printing ink, an editorial serif, broad open margins, and a duotone camera photograph with two source slips. White reading sheets, graphite text and unobtrusive controls borrow from the app itself.

**Story.** Open the captured story, inspect an original, discover topic streams, then follow the human or agent installation path. Every screenshot opens at its original resolution.

**First viewport.** A small Edition masthead; a large left-aligned “Two sources. One story.” with a plain description and an install link; alongside it a cobalt Leica story plate. On phones, the text and action come first and the plate follows intact.

**Form.** A camera-story cover that opens into a reading demonstration, first grounded candidate. `seed:c299fd0c942bf570`. Installation-first would bury the reason to try it; replacing the app homepage would displace people already using Edition.

**Finish.** Inspect both viewport captures and record the visual system in `DESIGN.md`. Ship credits with every image: keep the original product screenshots byte-for-byte and include their source in the asset notes.

## Deliverables and boundaries

Generate the human guide from `docs/setup.md` with the project's Goldmark dependency. Serve `llms.txt` as plain text at the site root. The two paths should safely reach a first feed and distinguish a healthy reader from enabled AI processing. Use only public assets and relative links. No changes to the reader, live instance, DNS, or public hosting settings.
