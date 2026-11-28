package feeds

import (
	"net"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// trackingQueryParams are query parameter names that never identify content.
var trackingQueryParams = map[string]bool{
	"fbclid":  true,
	"gclid":   true,
	"mc_cid":  true,
	"mc_eid":  true,
	"ref":     true,
	"ref_src": true,
	"igshid":  true,
	"si":      true,
}

// mediaExtensions are file extensions that point at assets, not articles.
var mediaExtensions = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".svg":  true,
	".mp4":  true,
}

// MaxIndexedURLLength bounds canonical and extracted URLs well below Postgres's
// 2712-byte B-tree and GIN index tuple limit. Oversized URLs are tracking or
// redirect blobs rather than real article links.
const MaxIndexedURLLength = 2048

// CanonicalizeURL normalizes a URL for deduplication: it lowercases the scheme
// and host, drops fragments and tracking parameters, trims a non-root trailing
// slash, and removes default ports. Input that is not an absolute URL comes
// back unchanged unless it exceeds MaxIndexedURLLength, in which case an empty
// string is returned.
func CanonicalizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		if len(raw) > MaxIndexedURLLength {
			return ""
		}
		return raw
	}

	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port == "" {
		if strings.Contains(host, ":") {
			u.Host = "[" + host + "]"
		} else {
			u.Host = host
		}
	} else {
		u.Host = net.JoinHostPort(host, port)
	}

	u.Fragment = ""
	u.RawFragment = ""

	query := u.Query()
	for key := range query {
		if strings.HasPrefix(key, "utm_") || trackingQueryParams[key] {
			delete(query, key)
		}
	}
	u.RawQuery = query.Encode()
	u.ForceQuery = false

	if u.Path != "" && u.Path != "/" {
		u.Path = strings.TrimRight(u.Path, "/")
	}

	out := u.String()
	if len(out) > MaxIndexedURLLength {
		return ""
	}
	return out
}

// SafeHTTPURL returns raw trimmed when it is an absolute http or https URL
// with a host, and "" otherwise. Only web links are safe to store as an
// article URL and render into an href attribute.
func SafeHTTPURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return trimmed
	default:
		return ""
	}
}

// ExtractLinkedURLs returns the external article links in an HTML fragment.
// Hrefs are resolved against articleURL, same-host links, social share intents,
// and media files are dropped, and the survivors are canonicalized and
// deduplicated in first-seen order.
func ExtractLinkedURLs(articleURL string, htmlBody string) []string {
	base, err := url.Parse(articleURL)
	if err != nil {
		return []string{}
	}
	doc, err := html.Parse(strings.NewReader(htmlBody))
	if err != nil {
		return []string{}
	}

	links := []string{}
	seen := make(map[string]bool)
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "a" {
			if href, ok := anchorHref(node); ok {
				if canonical, ok := externalLink(base, href); ok && !seen[canonical] {
					seen[canonical] = true
					links = append(links, canonical)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	return links
}

// anchorHref returns the href attribute of an anchor, if present.
func anchorHref(node *html.Node) (string, bool) {
	for _, attr := range node.Attr {
		if strings.EqualFold(attr.Key, "href") {
			return strings.TrimSpace(attr.Val), true
		}
	}
	return "", false
}

// IsSpecificStoryURL reports whether raw points at a specific page rather than
// a bare publisher homepage such as https://www.ft.com/.
func IsSpecificStoryURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return false
	}
	return (u.Path != "" && u.Path != "/") || u.RawQuery != ""
}

// externalLink resolves href against base and returns its canonical form when
// it points at a different host and is not a share intent or media asset.
func externalLink(base *url.URL, href string) (string, bool) {
	if href == "" || strings.HasPrefix(href, "#") {
		return "", false
	}
	ref, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	if scheme := strings.ToLower(ref.Scheme); scheme != "" && scheme != "http" && scheme != "https" {
		return "", false
	}

	resolved := base.ResolveReference(ref)
	if scheme := strings.ToLower(resolved.Scheme); scheme != "http" && scheme != "https" {
		return "", false
	}
	if strings.EqualFold(resolved.Hostname(), base.Hostname()) {
		return "", false
	}
	if isShareIntent(resolved.Hostname(), resolved.Path) || isMediaPath(resolved.Path) {
		return "", false
	}

	canonical := CanonicalizeURL(resolved.String())
	if canonical == "" || len(canonical) > MaxIndexedURLLength || !IsSpecificStoryURL(canonical) {
		return "", false
	}
	return canonical, true
}

func isShareIntent(host, urlPath string) bool {
	switch strings.ToLower(host) {
	case "twitter.com", "x.com":
		return strings.HasPrefix(urlPath, "/intent")
	case "facebook.com":
		return strings.HasPrefix(urlPath, "/sharer")
	}
	return false
}

func isMediaPath(urlPath string) bool {
	return mediaExtensions[strings.ToLower(path.Ext(urlPath))]
}

// leadImageSkipSubstrings mark tracking beacons, ad inventory, UI chrome,
// spacers, and avatars rather than editorial artwork.
var leadImageSkipSubstrings = []string{
	"feedburner.com",
	"doubleclick.net",
	"/pixel",
	"spacer",
	"/pml.png",
	"gravatar.com/avatar",
}

// minLeadImageEdge is the smallest explicit width or height attribute that
// still counts as content. Smaller images are pixels, badges, and emojis.
const minLeadImageEdge = 64

// ExtractLeadImage returns the first content-sized image in an article's HTML
// body, resolved against articleURL and restricted to safe http(s) URLs.
// Tracking pixels, ad beacons, spacers, avatars, and .ico/.svg icons are
// skipped. Returns "" when no image qualifies.
func ExtractLeadImage(articleURL, htmlBody string) string {
	if strings.TrimSpace(htmlBody) == "" {
		return ""
	}
	doc, err := html.Parse(strings.NewReader(htmlBody))
	if err != nil {
		return ""
	}
	base, _ := url.Parse(articleURL)

	lead := ""
	var walk func(*html.Node) bool
	walk = func(node *html.Node) bool {
		if node.Type == html.ElementNode && node.Data == "img" {
			if candidate := leadImageCandidate(base, node); candidate != "" {
				lead = candidate
				return true
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if walk(child) {
				return true
			}
		}
		return false
	}
	walk(doc)
	return lead
}

// leadImageCandidate resolves one img element to a usable lead image URL.
func leadImageCandidate(base *url.URL, node *html.Node) string {
	if isTinyImage(node) {
		return ""
	}
	src := nodeAttr(node, "src")
	if src == "" || strings.HasPrefix(strings.ToLower(src), "data:") {
		src = nodeAttr(node, "data-src")
	}
	if src == "" {
		return ""
	}
	ref, err := url.Parse(src)
	if err != nil {
		return ""
	}
	if base != nil {
		ref = base.ResolveReference(ref)
	}
	candidate := SafeHTTPURL(ref.String())
	if candidate == "" || len(candidate) > MaxIndexedURLLength || isNonContentImage(candidate) {
		return ""
	}
	return candidate
}

// isTinyImage reports whether an img declares an explicit width or height
// small enough to be a pixel, badge, or emoji.
func isTinyImage(node *html.Node) bool {
	for _, name := range []string{"width", "height"} {
		value := nodeAttr(node, name)
		if value == "" {
			continue
		}
		size, err := strconv.Atoi(value)
		if err == nil && size > 0 && size < minLeadImageEdge {
			return true
		}
	}
	return false
}

// isNonContentImage reports whether a resolved URL points at a beacon, ad,
// spacer, avatar, or icon rather than editorial artwork.
func isNonContentImage(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	target := strings.ToLower(u.Host + u.Path)
	for _, fragment := range leadImageSkipSubstrings {
		if strings.Contains(target, fragment) {
			return true
		}
	}
	lowerPath := strings.ToLower(u.Path)
	return strings.HasSuffix(lowerPath, ".ico") || strings.HasSuffix(lowerPath, ".svg")
}

// nodeAttr returns a trimmed attribute value by case-insensitive name.
func nodeAttr(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if strings.EqualFold(attr.Key, name) {
			return strings.TrimSpace(attr.Val)
		}
	}
	return ""
}
