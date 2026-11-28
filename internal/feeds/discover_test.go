package feeds

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// discTestRSS renders a minimal RSS 2.0 document with the given channel title.
func discTestRSS(title string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>` + title + `</title>
    <link>https://example.com/</link>
    <description>Example feed</description>
    <item>
      <title>First post</title>
      <link>https://example.com/first</link>
      <guid>first-post</guid>
    </item>
  </channel>
</rss>`
}

// discTestAtom is a minimal Atom 1.0 document with one entry.
const discTestAtom = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Example Atom</title>
  <id>urn:uuid:60a76c80-d399-11d9-b93c-0003939e0af6</id>
  <updated>2026-01-02T03:04:05Z</updated>
  <entry>
    <title>First post</title>
    <id>urn:uuid:1225c695-cfb8-4ebb-aaaa-80da344efa6a</id>
    <updated>2026-01-02T03:04:05Z</updated>
    <link href="https://example.com/first"/>
  </entry>
</feed>`

// discTestJSONFeed is a minimal JSON Feed 1.1 document with no items.
const discTestJSONFeed = `{"version":"https://jsonfeed.org/version/1.1","title":"Example JSON","items":[]}`

func TestDiscoverDirectFeedAndHTMLAlternate(t *testing.T) {
	ctx := context.Background()

	t.Run("rss document", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = io.WriteString(w, discTestRSS("Example RSS"))
		}))
		defer srv.Close()

		got, err := NewDiscoverer(srv.Client()).Discover(ctx, srv.URL)
		if err != nil {
			t.Fatalf("Discover(%q): %v", srv.URL, err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d feeds, want 1: %+v", len(got), got)
		}
		if got[0].URL != srv.URL {
			t.Errorf("URL = %q, want %q", got[0].URL, srv.URL)
		}
		if got[0].Type != "rss" {
			t.Errorf("Type = %q, want %q", got[0].Type, "rss")
		}
		if got[0].Title != "Example RSS" {
			t.Errorf("Title = %q, want %q", got[0].Title, "Example RSS")
		}
	})

	t.Run("atom document", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = io.WriteString(w, discTestAtom)
		}))
		defer srv.Close()

		got, err := NewDiscoverer(srv.Client()).Discover(ctx, srv.URL)
		if err != nil {
			t.Fatalf("Discover(%q): %v", srv.URL, err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d feeds, want 1: %+v", len(got), got)
		}
		if got[0].Type != "atom" {
			t.Errorf("Type = %q, want %q", got[0].Type, "atom")
		}
		if got[0].Title != "Example Atom" {
			t.Errorf("Title = %q, want %q", got[0].Title, "Example Atom")
		}
	})

	t.Run("json feed document", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/feed+json")
			_, _ = io.WriteString(w, discTestJSONFeed)
		}))
		defer srv.Close()

		got, err := NewDiscoverer(srv.Client()).Discover(ctx, srv.URL)
		if err != nil {
			t.Fatalf("Discover(%q): %v", srv.URL, err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d feeds, want 1: %+v", len(got), got)
		}
		if got[0].Type != "jsonfeed" {
			t.Errorf("Type = %q, want %q", got[0].Type, "jsonfeed")
		}
		if got[0].Title != "Example JSON" {
			t.Errorf("Title = %q, want %q", got[0].Title, "Example JSON")
		}
	})

	t.Run("html alternate links", func(t *testing.T) {
		const atomURL = "https://example.com/atom.xml"
		page := `<!doctype html>
<html><head>
  <title>Example site</title>
  <link rel="alternate" type="application/rss+xml" href="/feed.xml" title="Main RSS">
  <link rel="alternate" type="application/atom+xml" href="` + atomURL + `" title="Atom">
</head><body><p>Homepage</p></body></html>`

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, page)
		}))
		defer srv.Close()

		got, err := NewDiscoverer(srv.Client()).Discover(ctx, srv.URL)
		if err != nil {
			t.Fatalf("Discover(%q): %v", srv.URL, err)
		}
		if len(got) != 2 {
			t.Fatalf("got %d feeds, want 2: %+v", len(got), got)
		}

		wantRSS := srv.URL + "/feed.xml"
		if got[0].URL != wantRSS {
			t.Errorf("feeds[0].URL = %q, want %q", got[0].URL, wantRSS)
		}
		if got[0].Type != "rss" {
			t.Errorf("feeds[0].Type = %q, want %q", got[0].Type, "rss")
		}
		if got[0].Title != "Main RSS" {
			t.Errorf("feeds[0].Title = %q, want %q", got[0].Title, "Main RSS")
		}
		if got[1].URL != atomURL {
			t.Errorf("feeds[1].URL = %q, want %q", got[1].URL, atomURL)
		}
		if got[1].Type != "atom" {
			t.Errorf("feeds[1].Type = %q, want %q", got[1].Type, "atom")
		}
		if got[1].Title != "Atom" {
			t.Errorf("feeds[1].Title = %q, want %q", got[1].Title, "Atom")
		}
	})

	t.Run("bare hostname uses https", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = io.WriteString(w, discTestRSS("TLS RSS"))
		}))
		defer srv.Close()

		bare := strings.TrimPrefix(srv.URL, "https://")
		got, err := NewDiscoverer(srv.Client()).Discover(ctx, bare)
		if err != nil {
			t.Fatalf("Discover(%q): %v", bare, err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d feeds, want 1: %+v", len(got), got)
		}
		if got[0].URL != srv.URL {
			t.Errorf("URL = %q, want %q", got[0].URL, srv.URL)
		}
		if got[0].Title != "TLS RSS" {
			t.Errorf("Title = %q, want %q", got[0].Title, "TLS RSS")
		}
	})
}

func TestDiscoverHTMLWithoutAlternatesReturnsEmpty(t *testing.T) {
	page := `<!doctype html>
<html><head><title>No feeds here</title></head>
<body><p>Just a plain page.</p></body></html>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	}))
	defer srv.Close()

	got, err := NewDiscoverer(srv.Client()).Discover(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Discover(%q): %v", srv.URL, err)
	}
	if got == nil {
		t.Fatal("got nil slice, want non-nil empty slice")
	}
	if len(got) != 0 {
		t.Fatalf("got %d feeds, want 0: %+v", len(got), got)
	}
}

func TestDiscoverHTMLFallbackParsesFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, discTestRSS("Mislabelled RSS"))
	}))
	defer srv.Close()

	got, err := NewDiscoverer(srv.Client()).Discover(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Discover(%q): %v", srv.URL, err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d feeds, want 1: %+v", len(got), got)
	}
	if got[0].URL != srv.URL {
		t.Errorf("URL = %q, want %q", got[0].URL, srv.URL)
	}
	if got[0].Type != "rss" {
		t.Errorf("Type = %q, want %q", got[0].Type, "rss")
	}
	if got[0].Title != "Mislabelled RSS" {
		t.Errorf("Title = %q, want %q", got[0].Title, "Mislabelled RSS")
	}
}

func TestDiscoverUsesFinalURLAfterRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/feed.xml", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, discTestRSS("Redirected RSS"))
	}))
	defer srv.Close()

	got, err := NewDiscoverer(srv.Client()).Discover(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Discover(%q): %v", srv.URL, err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d feeds, want 1: %+v", len(got), got)
	}
	want := srv.URL + "/feed.xml"
	if got[0].URL != want {
		t.Errorf("URL = %q, want final URL %q", got[0].URL, want)
	}
}

func TestDiscoverNon2xxReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, err := NewDiscoverer(srv.Client()).Discover(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("got nil error, want descriptive error for 500 response")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error = %q, want it to mention status 500", err)
	}
}
