package feeds

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/mmcdole/gofeed"
	"golang.org/x/net/html"

	"github.com/obra/edition/internal/model"
)

const (
	discoverMaxBody = 5 << 20
	discoverUA      = "Edition/1.0"
	discoverAccept  = "application/rss+xml, application/atom+xml, application/feed+json, application/xml;q=0.9, text/html;q=0.8, */*;q=0.1"
)

// alternateFeedTypes maps <link rel="alternate"> media types to feed kinds.
var alternateFeedTypes = map[string]string{
	"application/rss+xml":   "rss",
	"application/atom+xml":  "atom",
	"application/feed+json": "jsonfeed",
}

// Discoverer finds feed URLs for a site or direct feed URL over HTTP.
type Discoverer struct {
	client *http.Client
}

// NewDiscoverer returns a Discoverer that uses httpClient. A nil client means
// http.DefaultClient.
func NewDiscoverer(httpClient *http.Client) *Discoverer {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Discoverer{client: httpClient}
}

var _ model.FeedDiscoverer = (*Discoverer)(nil)

// Discover fetches rawURL and returns candidate feeds. HTML pages are scanned
// for alternate feed links, with a fallback parse of the page as a feed. Feed
// documents yield exactly one candidate at the final URL.
func (d *Discoverer) Discover(ctx context.Context, rawURL string) ([]model.DiscoveredFeed, error) {
	target := strings.TrimSpace(rawURL)
	if target == "" {
		return nil, fmt.Errorf("discover feed: empty URL")
	}
	if !strings.Contains(target, "://") {
		target = "https://" + target
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("discover %s: build request: %w", target, err)
	}
	req.Header.Set("User-Agent", discoverUA)
	req.Header.Set("Accept", discoverAccept)

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("discover %s: %w", target, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("discover %s: unexpected HTTP status %s", target, resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, discoverMaxBody))
	if err != nil {
		return nil, fmt.Errorf("discover %s: read body: %w", target, err)
	}

	finalURL := target
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "html") {
		return discoverFromHTML(finalURL, body), nil
	}
	return discoverFromFeed(finalURL, body)
}

// discoverFromHTML collects alternate feed links from an HTML document. When
// there are none, it makes one attempt to parse the body itself as a feed.
func discoverFromHTML(finalURL string, body []byte) []model.DiscoveredFeed {
	feeds := []model.DiscoveredFeed{}
	base, err := url.Parse(finalURL)
	if err == nil {
		doc, parseErr := html.Parse(bytes.NewReader(body))
		if parseErr == nil {
			seen := make(map[string]bool)
			var walk func(*html.Node)
			walk = func(node *html.Node) {
				if node.Type == html.ElementNode && node.Data == "link" {
					if feed, ok := alternateFeed(base, node); ok && !seen[feed.URL] {
						seen[feed.URL] = true
						feeds = append(feeds, feed)
					}
				}
				for child := node.FirstChild; child != nil; child = child.NextSibling {
					walk(child)
				}
			}
			walk(doc)
		}
	}

	if len(feeds) > 0 {
		return feeds
	}
	if feed, err := gofeed.NewParser().Parse(bytes.NewReader(body)); err == nil {
		return []model.DiscoveredFeed{discoveredFeed(finalURL, feed)}
	}
	return []model.DiscoveredFeed{}
}

// alternateFeed reports whether node is an alternate link to a known feed type
// and, if so, returns it resolved against base.
func alternateFeed(base *url.URL, node *html.Node) (model.DiscoveredFeed, bool) {
	attrs := make(map[string]string, len(node.Attr))
	for _, attr := range node.Attr {
		attrs[strings.ToLower(attr.Key)] = attr.Val
	}

	feedType, ok := alternateFeedTypes[mediaType(attrs["type"])]
	if !ok || !hasRelToken(attrs["rel"], "alternate") {
		return model.DiscoveredFeed{}, false
	}
	href := strings.TrimSpace(attrs["href"])
	if href == "" {
		return model.DiscoveredFeed{}, false
	}
	ref, err := url.Parse(href)
	if err != nil {
		return model.DiscoveredFeed{}, false
	}
	return model.DiscoveredFeed{
		URL:   base.ResolveReference(ref).String(),
		Title: attrs["title"],
		Type:  feedType,
	}, true
}

// hasRelToken reports whether the rel attribute contains token.
func hasRelToken(rel, token string) bool {
	for _, field := range strings.Fields(rel) {
		if strings.EqualFold(field, token) {
			return true
		}
	}
	return false
}

// mediaType lowercases a Content-Type or link type and strips parameters.
func mediaType(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.Split(value, ";")[0]))
}

// discoverFromFeed parses body as a feed and returns it at finalURL.
func discoverFromFeed(finalURL string, body []byte) ([]model.DiscoveredFeed, error) {
	feed, err := gofeed.NewParser().Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("discover %s: parse feed: %w", finalURL, err)
	}
	return []model.DiscoveredFeed{discoveredFeed(finalURL, feed)}, nil
}

// discoveredFeed translates a parsed feed into a discovered candidate.
func discoveredFeed(finalURL string, feed *gofeed.Feed) model.DiscoveredFeed {
	feedType := feed.FeedType
	if feedType == "json" {
		feedType = "jsonfeed"
	}
	return model.DiscoveredFeed{URL: finalURL, Title: feed.Title, Type: feedType}
}
