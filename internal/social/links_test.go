package social

import "testing"

func TestIsNonContentLinkURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		// Direct media assets, including query-bearing GIF-picker URLs.
		{"klipy gif with query", "https://static.klipy.com/ii/4e7bea9f7a3371424e6c16ebc93252fe/88/e7/rnQFtLJezBmyZtE5Hv8.gif?hh=254&ww=376&mp4=Du4tZf4uDFshXLaEf0x", true},
		{"uppercase extension", "https://cdn.example.com/Clip.GIF", true},
		{"jpeg", "https://cdn.example.com/photo.jpeg", true},
		{"png path plus query", "https://cdn.example.com/a/b/c.png?w=100", true},
		{"svg", "https://cdn.example.com/logo.svg", true},
		{"mp4", "https://cdn.example.com/clip.mp4#t=2", true},
		{"webm", "https://media.example.com/x.webm", true},
		{"mp3", "https://media.example.com/ep.mp3", true},
		// Host matches, direct.
		{"youtube watch", "https://www.youtube.com/watch?v=w0hAMVrVUG8&t=549", true},
		{"youtu.be short", "https://youtu.be/z0iNplnQlac?si=x", true},
		{"flickr short", "https://flic.kr/p/2jjmWEh", true},
		{"instagram post", "https://www.instagram.com/p/DEadbEEf/", true},
		{"ko-fi", "https://ko-fi.com/killskerry", true},
		{"gofundme with utm noise", "https://www.gofundme.com/f/in-loving-memory-supporting-marissa-korchaks?utm_source=ig&utm_medium=social", true},
		{"patreon", "https://www.patreon.com/posts/some-post-12345", true},
		{"amazon product", "https://www.amazon.com/dp/B0EXAMPLE", true},
		{"amazon country", "https://www.amazon.co.uk/dp/B0EXAMPLE", true},
		{"amzn shortener", "https://amzn.to/4abc123", true},
		{"atmo rsvp", "https://atmo.rsvp/some-event", true},
		{"lu.ma", "https://lu.ma/8xzc", true},
		{"x.com post", "https://x.com/handle/status/1234567890", true},
		{"twitter post", "https://twitter.com/handle/status/1234567890", true},
		{"threads post", "https://www.threads.net/@handle/post/abc123", true},
		// Host matches, subdomains.
		{"youtube mobile subdomain", "https://m.youtube.com/watch?v=w0hAMVrVUG8", true},
		{"youtube music subdomain", "https://music.youtube.com/watch?v=x", true},
		{"deep flickr subdomain", "https://i.flic.kr/p/2jjmWEh", true},
		{"smile amazon country subdomain", "https://smile.amazon.co.uk/dp/B0EXAMPLE", true},
		// Storefront label rule.
		{"store label", "https://store.ironcircus.com/products/the-girl-who-flew-away", true},
		{"shop label", "https://shop.example.com/items/42", true},
		{"store deep path", "https://store.example.co.uk/collections/new", true},
		// Real content passes through to the decider.
		{"news article", "https://www.brookline.news/owl-captured-in-brookline-dies-of-suspected-rodenticide-poisoning/", false},
		{"wikipedia", "https://en.wikipedia.org/wiki/Dow_v._United_States", false},
		{"pdf document", "https://storage.courtlistener.com/recap/gov.uscourts.dcd/123456/filename.pdf", false},
		{"personal game page", "https://dame.is/creating/ratioed/47", false},
		{"blog root", "https://www.slopmanifesto.com", false},
		{"github repo", "https://github.com/inanna-malick/safeword-mcp", false},
		{"wsj paywalled", "https://on.wsj.com/4jMi5Qd", false},
		{"extension-less unknown host", "https://marvins-guide.leaflet.pub/3m6cvuwe5z22j#didweb-to-a-did-doc", false},
		// Near misses must not over-match.
		{"notyoutube host", "https://notyoutube.com/watch?v=x", false},
		{"youtube.com.evil.io host", "https://youtube.com.evil.io/watch?v=x", false},
		{"store in second label", "https://example.store.com/article", false},
		{"newsroom subdomain", "https://news.example.com/story", false},
		{"path that ends in dot", "https://cdn.example.com/file.", false},
		{"dotfile without extension", "https://example.com/.well-known/atproto-did", false},
		// Non-URLs are not this function's problem; callers already guard.
		{"empty", "", false},
		{"whitespace", "   ", false},
		{"not a url", "just some words", false},
	}
	for _, tc := range cases {
		if got := IsNonContentLinkURL(tc.raw); got != tc.want {
			t.Errorf("IsNonContentLinkURL(%q) = %v, want %v (%s)", tc.raw, got, tc.want, tc.name)
		}
	}
}
