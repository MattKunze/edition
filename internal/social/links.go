package social

import (
	"net/url"
	"path"
	"strings"
)

// nonContentExtensions are URL path extensions for direct media assets.
// Links to these are never worth promoting into articles: they point at the
// media itself, not at a page with readable content.
var nonContentExtensions = map[string]bool{
	"gif": true, "jpg": true, "jpeg": true, "png": true, "webp": true,
	"avif": true, "svg": true, "bmp": true, "ico": true,
	"mp4": true, "webm": true, "mov": true, "avi": true, "mkv": true,
	"mp3": true, "wav": true, "ogg": true, "m4a": true, "aac": true, "flac": true,
}

// nonContentHosts are hosts whose pages are media, commerce, events, or other
// social platforms rather than readable content. Document hosts (PDFs,
// court records) are deliberately absent: documents stay collectible and the
// readability decider judges them from title and domain.
var nonContentHosts = map[string]bool{
	// Video watch pages.
	"youtube.com": true, "youtu.be": true, "vimeo.com": true,
	"twitch.tv": true, "streamable.com": true, "tiktok.com": true,
	// Photo galleries and single-photo pages.
	"flic.kr": true, "flickr.com": true, "instagram.com": true,
	// Fundraising, membership, and storefront pages.
	"ko-fi.com": true, "gofundme.com": true, "patreon.com": true, "etsy.com": true,
	"amazon.com": true, "amazon.co.uk": true, "amazon.de": true, "amazon.ca": true,
	"amazon.fr": true, "amzn.to": true,
	// Event and RSVP pages.
	"atmo.rsvp": true, "lu.ma": true, "partiful.com": true, "eventbrite.com": true,
	// Posts on other social platforms, mirroring the Bluesky connector's
	// bsky.app / bsky.social self-social block.
	"x.com": true, "twitter.com": true, "threads.net": true, "threads.com": true,
}

// IsNonContentLinkURL reports whether raw points at media or another
// non-reading destination that must not be promoted into a collected
// article. It is the single source of truth for the ingest-time deny check
// and the one-time backfill. Unknown hosts, extension-less URLs, and
// documents (PDFs and similar) return false so the readability decider
// makes the final call on them.
func IsNonContentLinkURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return false
	}
	if ext := strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), "."); ext != "" && nonContentExtensions[ext] {
		return true
	}
	labels := strings.Split(strings.ToLower(strings.TrimPrefix(u.Hostname(), "www.")), ".")
	for i := 0; i < len(labels)-1; i++ {
		if nonContentHosts[strings.Join(labels[i:], ".")] {
			return true
		}
	}
	// A store.* or shop.* label is a shop front (store.ironcircus.com).
	if len(labels) > 1 && (labels[0] == "store" || labels[0] == "shop") {
		return true
	}
	return false
}
