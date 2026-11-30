package feeds

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const extractTestParagraph = "The workshop shelves are crowded with half-finished radios, brass fittings, and glass tubes that glow with a warm orange light. Every clock on the bench tells a slightly different story about the passage of time, and the owner insists that each one keeps better time than the phone in his pocket."

// TestSanitizeExtractErrorMessageRedactsIPLiterals proves network error text
// never exposes internal IPv4 or IPv6 addresses in source_meta.
func TestSanitizeExtractErrorMessageRedactsIPLiterals(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "ipv4",
			err:  errors.New(`Get "http://192.168.1.10:8080/secret": dial tcp 192.168.1.10:8080: connection refused`),
			want: `Get "http://[redacted]:8080/secret": dial tcp [redacted]:8080: connection refused`,
		},
		{
			name: "bracketed ipv6 loopback",
			err:  errors.New(`Get "http://[::1]:9/private": dial tcp [::1]:9: connect: connection refused`),
			want: `Get "http://[redacted]:9/private": dial tcp [redacted]:9: connect: connection refused`,
		},
		{
			name: "bracketed ipv6 with zone",
			err:  errors.New(`dial tcp [fe80::1%eth0]:80: connect: network is unreachable`),
			want: `dial tcp [redacted]:80: connect: network is unreachable`,
		},
		{
			name: "bare ipv6",
			err:  errors.New(`dial tcp 2001:db8::1: connect: network is unreachable`),
			want: `dial tcp [redacted]: connect: network is unreachable`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sanitizeExtractErrorMessage(tc.err); got != tc.want {
				t.Errorf("sanitizeExtractErrorMessage() = %q, want %q", got, tc.want)
			}
		})
	}
}

// extractTestPage renders a full article page with navigation, footer chrome,
// rich reading markup, and an external link.
func extractTestPage(sentinel string) string {
	var body strings.Builder
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&body, "<p>%s</p>\n", extractTestParagraph)
	}
	fmt.Fprintf(&body, "<p>The project on the bench right now is called %s, and it has taken over most of the free space in the room.</p>\n", sentinel)

	return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Workshop notes for clock collectors</title>
<meta name="description" content="A tour of a clock workshop.">
<meta name="author" content="Ada Lovelace">
<meta property="og:site_name" content="Clock Quarterly">
<meta property="og:image" content="/images/lead.jpg">
<meta property="article:published_time" content="2026-05-04T12:00:00Z">
</head>
<body>
<header><nav><a href="/">Home</a></nav><p>Navigation chrome should be dropped.</p></header>
<article>
<h1>Inside the clock workshop</h1>
` + body.String() + `
<figure><img src="/images/figure.png" alt="bench"><figcaption>A bench full of clocks</figcaption></figure>
<blockquote>Time is a river.</blockquote>
<pre><code>fmt.Println("tick")</code></pre>
<p>Read <a href="/related/story">the related story</a> and <a href="https://other.example.org/piece">an outside piece</a>.</p>
</article>
<footer><p>Copyright chrome should be dropped.</p></footer>
</body>
</html>`
}

func mustParseTestURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return parsed
}

func TestExtractFromURLPopulatesPage(t *testing.T) {
	type capturedHeaders struct {
		userAgent string
		accept    string
	}
	headers := make(chan capturedHeaders, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers <- capturedHeaders{
			userAgent: r.Header.Get("User-Agent"),
			accept:    r.Header.Get("Accept"),
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, extractTestPage("CLOCKWORK_SENTINEL"))
	}))
	defer srv.Close()

	page := ExtractFromURL(context.Background(), srv.Client(), srv.URL+"/article")

	if page.Status != "ok" {
		t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
	}
	if page.ErrorMessage != "" {
		t.Errorf("ErrorMessage = %q, want empty", page.ErrorMessage)
	}
	if page.FinalURL != srv.URL+"/article" {
		t.Errorf("FinalURL = %q, want %q", page.FinalURL, srv.URL+"/article")
	}
	if page.CanonicalURL != srv.URL+"/article" {
		t.Errorf("CanonicalURL = %q, want %q", page.CanonicalURL, srv.URL+"/article")
	}
	srvURL, _ := url.Parse(srv.URL)
	wantDomain := strings.TrimPrefix(strings.ToLower(srvURL.Hostname()), "www.")
	if page.Domain != wantDomain {
		t.Errorf("Domain = %q, want %q", page.Domain, wantDomain)
	}
	if page.Title != "Workshop notes for clock collectors" {
		t.Errorf("Title = %q, want %q", page.Title, "Workshop notes for clock collectors")
	}
	if page.Author != "Ada Lovelace" {
		t.Errorf("Author = %q, want %q", page.Author, "Ada Lovelace")
	}
	if page.SiteName != "Clock Quarterly" {
		t.Errorf("SiteName = %q, want %q", page.SiteName, "Clock Quarterly")
	}
	if page.Excerpt != "A tour of a clock workshop." {
		t.Errorf("Excerpt = %q, want %q", page.Excerpt, "A tour of a clock workshop.")
	}
	if page.ImageURL != srv.URL+"/images/lead.jpg" {
		t.Errorf("ImageURL = %q, want %q", page.ImageURL, srv.URL+"/images/lead.jpg")
	}
	if page.PublishedAt == nil {
		t.Fatalf("PublishedAt is nil, want a UTC timestamp")
	}
	wantPublished := time.Date(2026, time.May, 4, 12, 0, 0, 0, time.UTC)
	if !page.PublishedAt.Equal(wantPublished) {
		t.Errorf("PublishedAt = %v, want %v", page.PublishedAt, wantPublished)
	}
	if page.PublishedAt.Location() != time.UTC {
		t.Errorf("PublishedAt location = %v, want UTC", page.PublishedAt.Location())
	}

	for _, wanted := range []string{
		// Readability demotes h1 headings to h2; what matters is that the
		// heading itself survives.
		"<h2>",
		"<p>",
		"<figure>",
		"<figcaption>",
		"<blockquote>",
		"<pre>",
		"<code>",
		`src="` + srv.URL + `/images/figure.png"`,
		`href="` + srv.URL + `/related/story"`,
	} {
		if !strings.Contains(page.ExtractedHTML, wanted) {
			t.Errorf("ExtractedHTML is missing %q: %s", wanted, page.ExtractedHTML)
		}
	}
	if !strings.Contains(page.ExtractedHTML, `href="https://other.example.org/piece"`) {
		t.Errorf("ExtractedHTML lost the external link: %s", page.ExtractedHTML)
	}
	anchors := findTestAnchors(t, page.ExtractedHTML)
	var external *testAnchor
	for i := range anchors {
		if anchors[i].attrs["href"] == "https://other.example.org/piece" {
			external = &anchors[i]
			break
		}
	}
	if external == nil {
		t.Fatalf("external anchor missing: %s", page.ExtractedHTML)
	}
	if got := external.attrs["target"]; got != "_blank" {
		t.Errorf("external target = %q, want %q", got, "_blank")
	}
	assertRelTokens(t, external.attrs["rel"], "nofollow", "noopener", "noreferrer")

	if !strings.Contains(page.ExtractedText, "CLOCKWORK_SENTINEL") {
		t.Errorf("ExtractedText is missing sentinel: %q", page.ExtractedText)
	}
	for _, unwanted := range []string{"Navigation chrome", "Copyright chrome"} {
		if strings.Contains(page.ExtractedText, unwanted) {
			t.Errorf("ExtractedText kept page chrome %q: %q", unwanted, page.ExtractedText)
		}
	}
	if !containsString(page.LinkedURLs, "https://other.example.org/piece") {
		t.Errorf("LinkedURLs = %v, want https://other.example.org/piece", page.LinkedURLs)
	}

	got := <-headers
	if got.userAgent != "Edition/1.0" {
		t.Errorf("User-Agent = %q, want %q", got.userAgent, "Edition/1.0")
	}
	if got.accept != "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1" {
		t.Errorf("Accept = %q, want %q", got.accept, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1")
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestExtractFromURLFollowsRedirectAndResolvesRelativeURLs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final/article/", http.StatusFound)
	})
	mux.HandleFunc("/final/article/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><html><head><title>Redirected story</title></head><body><article>
<h1>Redirected story</h1>
<p>`+extractTestParagraph+`</p><p>`+extractTestParagraph+`</p><p>`+extractTestParagraph+`</p>
<figure><img src="pic.png" alt="pic"><figcaption>Relative picture</figcaption></figure>
<p>Continue to <a href="../next">the next page</a>.</p>
</article></body></html>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	page := ExtractFromURL(context.Background(), srv.Client(), srv.URL+"/start")

	if page.Status != "ok" {
		t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
	}
	if page.FinalURL != srv.URL+"/final/article/" {
		t.Errorf("FinalURL = %q, want %q", page.FinalURL, srv.URL+"/final/article/")
	}
	if page.CanonicalURL != srv.URL+"/final/article" {
		t.Errorf("CanonicalURL = %q, want %q", page.CanonicalURL, srv.URL+"/final/article")
	}
	if !strings.Contains(page.ExtractedHTML, `src="`+srv.URL+`/final/article/pic.png"`) {
		t.Errorf("relative image was not resolved against the final URL: %s", page.ExtractedHTML)
	}
	if !strings.Contains(page.ExtractedHTML, `href="`+srv.URL+`/final/next"`) {
		t.Errorf("relative link was not resolved against the final URL: %s", page.ExtractedHTML)
	}
}

func TestExtractFromURLInvalidURL(t *testing.T) {
	for _, raw := range []string{"", "   ", "not a url", "javascript:alert(1)", "ftp://example.com/file"} {
		t.Run(raw, func(t *testing.T) {
			page := ExtractFromURL(context.Background(), http.DefaultClient, raw)
			if page.Status != "failed" {
				t.Errorf("Status = %q, want failed", page.Status)
			}
			if page.ErrorMessage != "invalid url" {
				t.Errorf("ErrorMessage = %q, want %q", page.ErrorMessage, "invalid url")
			}
		})
	}
}

func TestExtractFromURLHTTPStatusFailure(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(status)
				fmt.Fprint(w, "<html><body><p>not available</p></body></html>")
			}))
			defer srv.Close()

			page := ExtractFromURL(context.Background(), srv.Client(), srv.URL+"/missing")

			if page.Status != "failed" {
				t.Errorf("Status = %q, want failed", page.Status)
			}
			want := fmt.Sprintf("HTTP %d %s", status, http.StatusText(status))
			if page.ErrorMessage != want {
				t.Errorf("ErrorMessage = %q, want %q", page.ErrorMessage, want)
			}
			if page.FinalURL != srv.URL+"/missing" {
				t.Errorf("FinalURL = %q, want %q", page.FinalURL, srv.URL+"/missing")
			}
		})
	}
}

func TestExtractFromURLNonHTMLContentIsSkipped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		fmt.Fprint(w, "%PDF-1.7 pretend payload")
	}))
	defer srv.Close()

	page := ExtractFromURL(context.Background(), srv.Client(), srv.URL+"/paper.pdf")

	if page.Status != "skipped" {
		t.Errorf("Status = %q, want skipped", page.Status)
	}
	wantError := `unsupported content type "application/pdf"`
	if page.ErrorMessage != wantError {
		t.Errorf("ErrorMessage = %q, want %q", page.ErrorMessage, wantError)
	}
	srvURL, _ := url.Parse(srv.URL)
	wantDomain := strings.TrimPrefix(strings.ToLower(srvURL.Hostname()), "www.")
	if page.FinalURL != srv.URL+"/paper.pdf" {
		t.Errorf("FinalURL = %q, want %q", page.FinalURL, srv.URL+"/paper.pdf")
	}
	if page.CanonicalURL != srv.URL+"/paper.pdf" {
		t.Errorf("CanonicalURL = %q, want %q", page.CanonicalURL, srv.URL+"/paper.pdf")
	}
	if page.Domain != wantDomain {
		t.Errorf("Domain = %q, want %q", page.Domain, wantDomain)
	}
	if page.SiteName != wantDomain {
		t.Errorf("SiteName = %q, want %q", page.SiteName, wantDomain)
	}
	if page.Title != wantDomain+"/paper.pdf" {
		t.Errorf("Title = %q, want %q", page.Title, wantDomain+"/paper.pdf")
	}
	if page.ExtractedHTML != "" || page.ExtractedText != "" {
		t.Errorf("skipped page has content: html=%q text=%q", page.ExtractedHTML, page.ExtractedText)
	}
}

func TestExtractFromURLAcceptsXHTMLContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xhtml+xml; charset=utf-8")
		fmt.Fprint(w, extractTestPage("XHTML_SENTINEL"))
	}))
	defer srv.Close()

	page := ExtractFromURL(context.Background(), srv.Client(), srv.URL+"/xhtml")

	if page.Status != "ok" {
		t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
	}
	if !strings.Contains(page.ExtractedText, "XHTML_SENTINEL") {
		t.Errorf("ExtractedText is missing sentinel: %q", page.ExtractedText)
	}
}

func TestExtractFromURLBlocksSSRFWithoutLeakingIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, extractTestPage("SHOULD_NOT_BE_REACHED"))
	}))
	defer srv.Close()

	client := NewSafeHTTPClient(2*time.Second, false)
	page := ExtractFromURL(context.Background(), client, srv.URL+"/internal")

	if page.Status != "failed" {
		t.Errorf("Status = %q, want failed", page.Status)
	}
	if page.ErrorMessage == "" {
		t.Error("ErrorMessage is empty, want a concise reason")
	}
	if strings.Contains(page.ErrorMessage, "127.0.0.1") {
		t.Errorf("ErrorMessage leaked the blocked IP: %q", page.ErrorMessage)
	}
	if len(page.ErrorMessage) > 200 {
		t.Errorf("ErrorMessage is %d bytes, want <= 200", len(page.ErrorMessage))
	}
}

func TestExtractFromURLRespectsContextTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	page := ExtractFromURL(ctx, srv.Client(), srv.URL+"/slow")
	elapsed := time.Since(start)

	if page.Status != "failed" {
		t.Errorf("Status = %q, want failed", page.Status)
	}
	if page.ErrorMessage == "" {
		t.Error("ErrorMessage is empty, want a timeout reason")
	}
	if elapsed > 5*time.Second {
		t.Errorf("ExtractFromURL took %v, want it to honor the context deadline", elapsed)
	}
}

func TestExtractFromHTMLStripsMaliciousMarkup(t *testing.T) {
	pageURL := mustParseTestURL(t, "https://example.com/story")
	htmlBody := `<!doctype html><html><head><title>Malicious page</title></head><body><article>
<h1>Malicious page</h1>
<p>` + extractTestParagraph + `</p><p>` + extractTestParagraph + `</p><p>` + extractTestParagraph + `</p>
<script>alert("script")</script>
<iframe src="https://evil.example.org/frame"></iframe>
<object data="https://evil.example.org/plugin"></object>
<embed src="https://evil.example.org/plugin">
<form action="https://evil.example.org/post"><input name="q"></form>
<img src="https://example.com/pic.png" onerror="alert(1)">
<p><a href="javascript:alert(1)">bad link</a></p>
</article></body></html>`

	page := ExtractFromHTML(pageURL, htmlBody)

	if page.Status != "ok" {
		t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
	}
	lower := strings.ToLower(page.ExtractedHTML)
	for _, unwanted := range []string{"<script", "<iframe", "<object", "<embed", "<form", "onerror", "javascript:"} {
		if strings.Contains(lower, unwanted) {
			t.Errorf("ExtractedHTML still contains %q: %s", unwanted, page.ExtractedHTML)
		}
	}
	if strings.Contains(page.ExtractedText, "script") {
		t.Errorf("ExtractedText kept script content: %q", page.ExtractedText)
	}
	if !strings.Contains(page.ExtractedHTML, `src="https://example.com/pic.png"`) {
		t.Errorf("safe image was dropped: %s", page.ExtractedHTML)
	}
}

func TestExtractFromHTMLHandlesBareFragment(t *testing.T) {
	pageURL := mustParseTestURL(t, "https://www.example.com/notes/entry?utm_source=newsletter#top")
	htmlBody := `<h2>Fragment heading</h2><p>` + extractTestParagraph + `</p><p>FRAGMENT_SENTINEL continues the note.</p>`

	page := ExtractFromHTML(pageURL, htmlBody)

	if page.Status != "ok" {
		t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
	}
	if !strings.Contains(page.ExtractedHTML, "<h2>") || !strings.Contains(page.ExtractedHTML, "<p>") {
		t.Errorf("ExtractedHTML lost fragment markup: %s", page.ExtractedHTML)
	}
	if !strings.Contains(page.ExtractedText, "FRAGMENT_SENTINEL") {
		t.Errorf("ExtractedText is missing sentinel: %q", page.ExtractedText)
	}
	if page.Title != "example.com/notes/entry" {
		t.Errorf("Title = %q, want %q", page.Title, "example.com/notes/entry")
	}
	if page.Domain != "example.com" {
		t.Errorf("Domain = %q, want %q", page.Domain, "example.com")
	}
	if page.SiteName != "example.com" {
		t.Errorf("SiteName = %q, want %q", page.SiteName, "example.com")
	}
	if page.FinalURL != "https://www.example.com/notes/entry?utm_source=newsletter#top" {
		t.Errorf("FinalURL = %q, want the page URL", page.FinalURL)
	}
	if page.CanonicalURL != "https://www.example.com/notes/entry" {
		t.Errorf("CanonicalURL = %q, want %q", page.CanonicalURL, "https://www.example.com/notes/entry")
	}
}

func TestExtractFromHTMLPromotesLazyImagesAndResolvesLinks(t *testing.T) {
	pageURL := mustParseTestURL(t, "https://www.example.com/articles/entry/")
	htmlBody := `<!doctype html><html><head><title>Lazy page</title></head><body><article>
<h1>Lazy page</h1>
<p>` + extractTestParagraph + `</p><p>` + extractTestParagraph + `</p><p>` + extractTestParagraph + `</p>
<figure><img data-src="/images/lazy.png" alt="lazy"><figcaption>Lazy loaded</figcaption></figure>
<figure><img data-srcset="/images/small.png 480w, /images/large.png 960w" alt="srcset"><figcaption>Srcset loaded</figcaption></figure>
<figure><img src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==" data-src="https://cdn.example.com/real.png" alt="placeholder"><figcaption>Placeholder</figcaption></figure>
<p>Continue to <a href="../next">the next page</a>.</p>
</article></body></html>`

	page := ExtractFromHTML(pageURL, htmlBody)

	if page.Status != "ok" {
		t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
	}
	for _, wanted := range []string{
		`src="https://www.example.com/images/lazy.png"`,
		`src="https://www.example.com/images/small.png"`,
		`src="https://cdn.example.com/real.png"`,
		`href="https://www.example.com/articles/next"`,
	} {
		if !strings.Contains(page.ExtractedHTML, wanted) {
			t.Errorf("ExtractedHTML is missing %q: %s", wanted, page.ExtractedHTML)
		}
	}
	if strings.Contains(strings.ToLower(page.ExtractedHTML), "data:image/gif") {
		t.Errorf("ExtractedHTML kept the lazy placeholder: %s", page.ExtractedHTML)
	}
}

func TestExtractFromHTMLNoReadableContent(t *testing.T) {
	pageURL := mustParseTestURL(t, "https://www.example.com/empty")
	htmlBody := `<!doctype html><html><head><title>Only a title</title></head><body><div><img src="https://example.com/bare.png"></div></body></html>`

	page := ExtractFromHTML(pageURL, htmlBody)

	if page.Status != "failed" {
		t.Errorf("Status = %q, want failed", page.Status)
	}
	if page.ErrorMessage != "no readable content found" {
		t.Errorf("ErrorMessage = %q, want %q", page.ErrorMessage, "no readable content found")
	}
	if page.Title != "Only a title" {
		t.Errorf("Title = %q, want the document title fallback %q", page.Title, "Only a title")
	}
	if strings.TrimSpace(page.ExtractedText) != "" {
		t.Errorf("ExtractedText = %q, want empty", page.ExtractedText)
	}
}

func TestExtractFromHTMLShortFragmentFallsBackToSanitize(t *testing.T) {
	pageURL := mustParseTestURL(t, "https://www.example.com/saved")
	htmlBody := `<span>Caller-supplied teaser text that is short and unreadable as a full page.</span>`

	page := ExtractFromHTML(pageURL, htmlBody)

	if page.Status != "ok" {
		t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
	}
	if !strings.Contains(page.ExtractedText, "Caller-supplied teaser text") {
		t.Errorf("ExtractedText lost the fragment text: %q", page.ExtractedText)
	}
}

// TestExtractFromHTMLReportsTitleSource proves a URL-derived fallback title is
// labeled "fallback", while a title found in the document or by readability is
// labeled "extracted".
func TestExtractFromHTMLReportsTitleSource(t *testing.T) {
	pageURL := mustParseTestURL(t, "https://www.example.com/notes/entry")
	paragraphs := func() string {
		var body strings.Builder
		for i := 0; i < 8; i++ {
			fmt.Fprintf(&body, "<p>%s</p>\n", extractTestParagraph)
		}
		return body.String()
	}

	cases := []struct {
		name       string
		htmlBody   string
		wantSource string
		wantTitle  string
	}{
		{
			name:       "bare fragment",
			htmlBody:   "<h2>Fragment heading</h2>" + paragraphs(),
			wantSource: "fallback",
			wantTitle:  "example.com/notes/entry",
		},
		{
			name:       "titleless document",
			htmlBody:   "<!doctype html><html><body>" + paragraphs() + "</body></html>",
			wantSource: "fallback",
			wantTitle:  "example.com/notes/entry",
		},
		{
			name:       "document title",
			htmlBody:   "<!doctype html><html><head><title>Document title</title></head><body>" + paragraphs() + "</body></html>",
			wantSource: "extracted",
			wantTitle:  "Document title",
		},
		{
			name:       "readability heading title",
			htmlBody:   "<!doctype html><html><body><h1>A workshop full of glowing clocks</h1>" + paragraphs() + "</body></html>",
			wantSource: "extracted",
			wantTitle:  "A workshop full of glowing clocks",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := ExtractFromHTML(pageURL, tc.htmlBody)
			if page.Status != "ok" {
				t.Fatalf("Status = %q, ErrorMessage = %q, want ok", page.Status, page.ErrorMessage)
			}
			if page.TitleSource != tc.wantSource {
				t.Errorf("TitleSource = %q, want %q", page.TitleSource, tc.wantSource)
			}
			if page.Title != tc.wantTitle {
				t.Errorf("Title = %q, want %q", page.Title, tc.wantTitle)
			}
		})
	}
}

func TestFallbackTitleForURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"host and path", "https://www.example.com/some/path/?utm_source=x#frag", "example.com/some/path"},
		{"host only", "https://Example.COM/", "example.com"},
		{"empty path", "http://example.com", "example.com"},
		{"nested path", "https://news.example.org/a/b/c", "news.example.org/a/b/c"},
		{"invalid", "not a url", ""},
		{"empty", "   ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FallbackTitleForURL(tc.raw); got != tc.want {
				t.Errorf("FallbackTitleForURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
