package feeds

import (
	"reflect"
	"strings"
	"testing"
)

func TestCanonicalizeURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "strips tracking params fragment and normalizes host and trailing slash",
			raw:  "HTTPS://Example.COM/Foo/?utm_source=newsletter&utm_medium=email&fbclid=abc&gclid=def&ref=home#section-2",
			want: "https://example.com/Foo",
		},
		{
			name: "strips the remaining tracking params",
			raw:  "https://example.com/story?mc_cid=1&mc_eid=2&ref_src=3&igshid=4&si=5&utm_campaign=x",
			want: "https://example.com/story",
		},
		{
			name: "keeps meaningful params and sorts them by key",
			raw:  "https://example.com/Path/?v=1&p=123&utm_term=x",
			want: "https://example.com/Path?p=123&v=1",
		},
		{
			name: "preserves repeated values in order",
			raw:  "https://example.com/feed?b=2&a=1&a=2",
			want: "https://example.com/feed?a=1&a=2&b=2",
		},
		{
			name: "preserves root path",
			raw:  "https://Example.com/",
			want: "https://example.com/",
		},
		{
			name: "returns parse error input unchanged",
			raw:  "://not a url",
			want: "://not a url",
		},
		{
			name: "returns relative input unchanged",
			raw:  "/only/a/path?utm_source=x",
			want: "/only/a/path?utm_source=x",
		},
		{
			name: "strips default http port",
			raw:  "http://Example.com:80/Path/",
			want: "http://example.com/Path",
		},
		{
			name: "strips default https port",
			raw:  "https://Example.com:443/Path/",
			want: "https://example.com/Path",
		},
		{
			name: "keeps non-default port",
			raw:  "https://example.com:8443/Path/",
			want: "https://example.com:8443/Path",
		},
		{
			name: "drops oversized URL exceeding Postgres index limit",
			raw:  "https://example.com/path?blob=" + strings.Repeat("a", 2500),
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanonicalizeURL(tc.raw); got != tc.want {
				t.Fatalf("CanonicalizeURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestExtractLinkedURLs(t *testing.T) {
	t.Run("extracts external links, resolves, filters, canonicalizes, and dedupes", func(t *testing.T) {
		articleURL := "https://news.example.com/post/1"
		body := `<html><body>
			<a href="//cdn.example.net/protocol-relative/">protocol relative</a>
			<a href="https://news.example.com/post/1">self</a>
			<a href="/post/1/related">same host relative</a>
			<a href="https://twitter.com/intent/tweet?url=https%3A%2F%2Fnews.example.com">tweet</a>
			<a href="https://x.com/intent/post?text=hello">x post</a>
			<a href="https://facebook.com/sharer/sharer.php?u=https%3A%2F%2Fnews.example.com">share</a>
			<a href="https://other.example.org/photo.PNG">photo</a>
			<a href="https://other.example.org/clip.mp4">clip</a>
			<a href="https://other.example.org/story/?utm_source=newsletter">story</a>
			<a href="https://other.example.org/story/#comments">story duplicate</a>
			<a href="https://www.ft.com/">Financial Times homepage</a>
			<a href="https://www.ft.com/?utm_source=rss">FT tracked homepage</a>
			<a href="https://www.nytimes.com">NYT homepage</a>
			<a href="javascript:void(0)">js</a>
			<a href="mailto:hi@example.com">mail</a>
			<a href="#top">fragment</a>
			<a href="">empty</a>
			<a>missing href</a>
		</body></html>`
		want := []string{
			"https://cdn.example.net/protocol-relative",
			"https://other.example.org/story",
		}

		if got := ExtractLinkedURLs(articleURL, body); !reflect.DeepEqual(got, want) {
			t.Fatalf("ExtractLinkedURLs() = %#v, want %#v", got, want)
		}
	})

	t.Run("returns empty slice when there are no links", func(t *testing.T) {
		got := ExtractLinkedURLs("https://example.com/post", "<p>No links here</p>")
		if got == nil || len(got) != 0 {
			t.Fatalf("ExtractLinkedURLs() = %#v, want an empty non-nil slice", got)
		}
	})

	t.Run("does not treat a www subdomain as the same host", func(t *testing.T) {
		body := `<a href="https://example.com/story">external</a>`
		want := []string{"https://example.com/story"}

		if got := ExtractLinkedURLs("https://www.example.com/post", body); !reflect.DeepEqual(got, want) {
			t.Fatalf("ExtractLinkedURLs() = %#v, want %#v", got, want)
		}
	})

	t.Run("drops oversized external URLs that would exceed Postgres GIN index limit", func(t *testing.T) {
		longURL := "https://tracker.example.org/click?payload=" + strings.Repeat("x", 2600)
		body := `<a href="` + longURL + `">huge</a><a href="https://other.example.org/real-story">real</a>`
		want := []string{"https://other.example.org/real-story"}

		if got := ExtractLinkedURLs("https://news.example.com/post", body); !reflect.DeepEqual(got, want) {
			t.Fatalf("ExtractLinkedURLs() = %#v, want %#v", got, want)
		}
	})
}

func TestSafeHTTPURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "keeps https", raw: "https://example.com/story", want: "https://example.com/story"},
		{name: "keeps http", raw: "http://example.com/feed.xml", want: "http://example.com/feed.xml"},
		{name: "trims surrounding whitespace", raw: "  https://example.com/story  ", want: "https://example.com/story"},
		{name: "accepts an uppercase scheme", raw: "HTTPS://example.com/story", want: "HTTPS://example.com/story"},
		{name: "rejects javascript", raw: "javascript:alert(1)", want: ""},
		{name: "rejects data", raw: "data:text/html;base64,PHNjcmlwdD48L3NjcmlwdD4=", want: ""},
		{name: "rejects ftp", raw: "ftp://example.com/feed", want: ""},
		{name: "rejects a missing host", raw: "https:///story", want: ""},
		{name: "rejects a relative path", raw: "/story", want: ""},
		{name: "rejects blank input", raw: "   ", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SafeHTTPURL(tc.raw); got != tc.want {
				t.Errorf("SafeHTTPURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestExtractLeadImage(t *testing.T) {
	t.Run("returns the Hackaday hero image", func(t *testing.T) {
		articleURL := "https://hackaday.com/2026/11/27/esp32-clock/"
		body := `<p>A clock build.</p><img width="800" height="447" src="https://hackaday.com/wp-content/uploads/2026/11/esp32.png" alt="ESP32">`
		want := "https://hackaday.com/wp-content/uploads/2026/11/esp32.png"

		if got := ExtractLeadImage(articleURL, body); got != want {
			t.Fatalf("ExtractLeadImage() = %q, want %q", got, want)
		}
	})

	t.Run("skips the Techmeme pml icon and picks the story photo", func(t *testing.T) {
		articleURL := "http://www.techmeme.com/261127/p14"
		body := `<div class="ci"><img width="11" height="12" src="http://www.techmeme.com/i/pml.png"></div>` +
			`<p>The story.</p><img src="http://www.techmeme.com/261127/i14.jpg">`
		want := "http://www.techmeme.com/261127/i14.jpg"

		if got := ExtractLeadImage(articleURL, body); got != want {
			t.Fatalf("ExtractLeadImage() = %q, want %q", got, want)
		}
	})

	t.Run("rejects tracking pixels, beacons, scripts, data URIs, and icons", func(t *testing.T) {
		articleURL := "https://example.com/story"
		body := `<img src="https://tracker.example.net/pixel.gif" width="1" height="1">` +
			`<img src="https://feeds.feedburner.com/~r/example/~4/beacon">` +
			`<img src="https://ad.doubleclick.net/ddm/ad/x.png">` +
			`<img src="javascript:alert(1)">` +
			`<img src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==">` +
			`<img src="https://example.com/icons/logo.svg">` +
			`<img src="https://example.com/favicon.ico">` +
			`<img src="https://example.com/spacer.gif">` +
			`<img src="https://secure.gravatar.com/avatar/abc123?s=40">` +
			`<img src="https://example.com/i/pml.png">`

		if got := ExtractLeadImage(articleURL, body); got != "" {
			t.Fatalf("ExtractLeadImage() = %q, want no lead image", got)
		}
	})

	t.Run("resolves relative and protocol-relative sources against the article URL", func(t *testing.T) {
		articleURL := "https://news.example.com/posts/42"
		tests := []struct {
			name string
			src  string
			want string
		}{
			{name: "absolute path", src: "/images/lead.jpg", want: "https://news.example.com/images/lead.jpg"},
			{name: "protocol relative", src: "//cdn.example.org/lead.jpg", want: "https://cdn.example.org/lead.jpg"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				body := `<img src="` + tc.src + `">`
				if got := ExtractLeadImage(articleURL, body); got != tc.want {
					t.Fatalf("ExtractLeadImage() = %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("falls back to data-src for lazy-loaded images", func(t *testing.T) {
		articleURL := "https://example.com/story"
		want := "https://cdn.example.com/lazy.jpg"
		bodies := []string{
			`<img data-src="https://cdn.example.com/lazy.jpg">`,
			`<img src="data:image/gif;base64,R0lGODlhAQABAAAAACw=" data-src="https://cdn.example.com/lazy.jpg">`,
		}
		for _, body := range bodies {
			if got := ExtractLeadImage(articleURL, body); got != want {
				t.Fatalf("ExtractLeadImage(%q) = %q, want %q", body, got, want)
			}
		}
	})
}
