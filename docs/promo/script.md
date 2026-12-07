# Edition Promotional Video Script

- **Format:** 1920x1080 (16:9), 30 fps, H.264 + AAC stereo narration
- **Runtime:** ~85 seconds (timed dynamically to neural narration length)
- **Tone:** Calm, direct, editorial. Typography on cool gallery light (`#F6F7F9` and `#FFFFFF`), no stock hype, real product captures from live Edition feeds.
- **Voiceover:** Neural studio male voice (`en-US-AndrewNeural`, natural measured pacing)
- **Output file:** `docs/media/edition-promo.mp4`
- **Build script:** `scripts/build-promo-video.py`
- **Status:** Recorded before the dated Front Page, the SQLite storage switch, and the 2026-12 site overhaul; scenes and narration no longer match current Edition.

## Scene-by-Scene Storyboard

### Scene 1: Opening Title (0:00 to 0:06)
- **Visual:** Clean archival-light canvas (`#F6F7F9`). Oversized `Newsreader` serif wordmark **"Edition"** reveals with a subtle cobalt rule underneath, followed by the subtitle: *"Your RSS feeds, read like a morning edition."*
- **Narration:**
  > "Modern RSS gets noisy fast. Meet Edition: a self-hosted feed reader that turns overlapping coverage into one dated front page and cited briefings."

### Scene 2: Dated Front Page
- **Visual:** Real desktop capture (`docs/media/edition-front-page.png`) showing the dated Front Page with top-level summary, sourced topic briefs, unread counts, and offline sync status, gently gliding downward (`1.00x -> 1.04x` subtle drift) from the summary into the topic briefs. Subtle bottom caption: *"A dated edition assembled from your subscriptions."*
- **Narration:**
  > "Edition assembles a dated front page from your subscriptions. Morning, afternoon, and evening editions recap recent coverage, with sourced briefs for each active topic and a picker to revisit earlier editions."

### Scene 3: Story Clusters & Neutral Briefings
- **Visual:** Real desktop capture (`docs/media/edition-desktop.png`) showing the five-source story cluster in the gallery-white hairline stream, gently gliding downward (`1.00x -> 1.05x` subtle drift) across the neutral overview, floated lead image, nested source briefs, and Previous coverage row. Subtle bottom caption: *"Multi-source story clusters with neutral briefings."*
- **Narration:**
  > "Instead of ten duplicate posts about the same announcement, Edition groups coverage into one briefing with inline citations, a lead preview, and the original sources nested right underneath."

### Scene 4: Inline Readable Prose & Keyboard Flow
- **Visual:** Real desktop capture (`docs/media/edition-reader-open.png`) showing the first source expanded flush inline as extracted full-text prose with author byline (`Feed view` toggle visible) and the remaining source briefs nested underneath. Subtle bottom caption: *"Keyboard-first triage and instant full-text readability."*
- **Narration:**
  > "Fly through your stream with J and K, tap right arrow to read any source inline with automatic readability extraction, and use plus or minus to boost topics or quietly dim noise without losing chronological order."

### Scene 5: Custom Prompt-Driven Topics
- **Visual:** Real desktop capture (`docs/media/edition-custom-topics.png`) showing the **Manage topics** dialog with the *"Go and Developer Tooling"* custom topic and its natural-language clustering prompt above the auto-discovered topics list, with eighteen live preview matches. Subtle bottom caption: *"Describe any custom topic with a name and a prompt."*
- **Narration:**
  > "Edition discovers high-level topics automatically, and you can add your own streams with a name and a plain-English prompt. New custom topics scan your recent posts immediately and keep sorting everything that arrives."

### Scene 6: Category Feed Directory & Mobile Reader
- **Visual:** Clean architectural composition pairing the two-pane category-organized **Manage Feeds** directory (`docs/media/edition-manage-feeds.png`) on the left with a framed mobile reading sheet (`docs/media/edition-mobile.png`) on the right. Subtle bottom caption: *"Category-organized feeds, OPML portability, and mobile reading."*
- **Narration:**
  > "Organize subscriptions by category, triage broken feeds in one click, import from FreshRSS or OPML, and read comfortably on desktop or mobile."

### Scene 7: Closing Card
- **Visual:** Clean `#FFFFFF` gallery closing frame. `Newsreader` **"Edition"** wordmark, single-line stack summary (*"Go · SQLite · Single Docker Compose"*), and **`github.com/obra/edition`**.
- **Narration:**
  > "Single binary. Single Docker Compose. Open source. Run Edition on your own machine."
