# Edition

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Edition is for one reader who chooses their own RSS and Atom subscriptions. That reader can run the software themselves or ask an agent to install it on their machine.

## Product purpose

Help a reader understand what happened across their subscriptions and decide which original stories deserve a closer look. A burst of reporting on one event can become one briefing with links to the individual sources.

## Capabilities and constraints

- The Front Page and topic streams give readers different ways into the same subscriptions. Readers can define a topic in their own words.
- Feedback changes what gets attention. Chronological order remains available. Original source links stay with the coverage.
- The Go application serves a desktop and mobile web reader. It stores a single user's collection in SQLite. There is no hosted account to create.
- Reading feeds and using the AI features have different requirements. AI processing needs a configured LunaRoute key and sends information to that service. Installing Edition does not provision a key.

## Evidence on hand

`docs/media/edition-desktop.png` captures two publications covering a Leica firmware release. Neighboring captures show the expanded reader, topic creation, feed management, and a phone view. Use the actual captures for demonstrations. Use `compose.yaml`, `.env.example`, the current reader, and the health API to verify setup instructions.
