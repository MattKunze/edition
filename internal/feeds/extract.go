package feeds

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"codeberg.org/readeck/go-readability/v2"
	"golang.org/x/net/html"
)

const (
	maxExtractErrorBytes = 200
	maxExcerptRunes      = 360
	extractAcceptHeader  = "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1"
)

// ExtractedPage is the result of turning a web page into readable content.
// Status is "ok", "failed", or "skipped"; failed and skipped pages keep the
// URL-derived fields and a concise ErrorMessage so the bookmark can still be
// stored.
type ExtractedPage struct {
	FinalURL      string
	CanonicalURL  string
	Title         string
	TitleSource   string
	Author        string
	SiteName      string
	Domain        string
	Excerpt       string
	ImageURL      string
	PublishedAt   *time.Time
	ExtractedHTML string
	ExtractedText string
	LinkedURLs    []string
	Status        string
	ErrorMessage  string
}

// ipv4LiteralPattern matches dotted-quad addresses, and ipv6CandidatePattern
// matches bracketed or bare IPv6-shaped tokens, so stored error messages never
// expose internal network addresses.
var (
	ipv4LiteralPattern   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ipv6CandidatePattern = regexp.MustCompile(`\[[0-9A-Fa-f:.]+(?:%[0-9A-Za-z_.-]+)?\]|[0-9A-Fa-f:]*:[0-9A-Fa-f:]*:[0-9A-Fa-f:.]*`)
)

// ExtractFromURL fetches rawURL and extracts readable content from it. Fetch,
// status, content type, and parse problems are reported in the returned page;
// context cancellation surfaces as a failed page too.
func ExtractFromURL(ctx context.Context, client *http.Client, rawURL string) ExtractedPage {
	target := SafeHTTPURL(rawURL)
	if target == "" {
		return ExtractedPage{Status: "failed", ErrorMessage: "invalid url"}
	}
	parsedTarget, err := url.Parse(target)
	if err != nil {
		return ExtractedPage{Status: "failed", ErrorMessage: "invalid url"}
	}
	if client == nil {
		client = http.DefaultClient
	}
	page := baseExtractedPage(parsedTarget)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		page.Status = "failed"
		page.ErrorMessage = "invalid url"
		return page
	}
	request.Header.Set("User-Agent", hydrateUserAgent)
	request.Header.Set("Accept", extractAcceptHeader)

	response, err := client.Do(request)
	if err != nil {
		page.Status = "failed"
		page.ErrorMessage = sanitizeExtractErrorMessage(err)
		return page
	}
	defer response.Body.Close()

	finalURL := parsedTarget
	if response.Request != nil && response.Request.URL != nil {
		finalURL = response.Request.URL
	}
	page = baseExtractedPage(finalURL)

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		page.Status = "failed"
		page.ErrorMessage = fmt.Sprintf("HTTP %d %s", response.StatusCode, http.StatusText(response.StatusCode))
		return page
	}
	if contentType := response.Header.Get("Content-Type"); contentType != "" {
		mediaType, _, parseErr := mime.ParseMediaType(contentType)
		if parseErr != nil {
			mediaType = strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
		}
		if mediaType != "text/html" && mediaType != "application/xhtml+xml" {
			page.Status = "skipped"
			page.ErrorMessage = fmt.Sprintf("unsupported content type %q", mediaType)
			return page
		}
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, hydrateMaxBodyBytes))
	if err != nil {
		page.Status = "failed"
		page.ErrorMessage = sanitizeExtractErrorMessage(err)
		return page
	}
	return ExtractFromHTML(finalURL, string(body))
}

// ExtractFromHTML extracts readable content from htmlBody. Lazy images are
// promoted, relative image and anchor URLs are resolved against pageURL, and
// the rendered markup is sanitized. Callers can pass a full document or a
// pre-extracted article fragment.
func ExtractFromHTML(pageURL *url.URL, htmlBody string) ExtractedPage {
	page := baseExtractedPage(pageURL)

	documentBase := pageURL
	if documentBase == nil {
		documentBase = &url.URL{}
	}
	preparedHTML, documentTitle := prepareHTMLDocument(documentBase, htmlBody)
	if documentTitle != "" {
		page.Title = documentTitle
		page.TitleSource = "extracted"
	}

	article, readErr := readability.FromReader(strings.NewReader(preparedHTML), documentBase)
	cleanHTML, plainText := "", ""
	if readErr == nil {
		var rendered bytes.Buffer
		if err := article.RenderHTML(&rendered); err == nil {
			cleanHTML, plainText = SanitizeHTML(rendered.String())
		}
	}
	// A bare article fragment can defeat readability; sanitize it directly.
	if strings.TrimSpace(plainText) == "" {
		cleanHTML, plainText = SanitizeHTML(preparedHTML)
	}

	page.ExtractedHTML = cleanHTML
	page.ExtractedText = plainText
	if title := strings.TrimSpace(article.Title()); title != "" {
		page.Title = title
		page.TitleSource = "extracted"
	}
	if strings.TrimSpace(plainText) == "" {
		page.Status = "failed"
		page.ErrorMessage = "no readable content found"
		return page
	}

	page.Author = strings.TrimSpace(article.Byline())
	if siteName := strings.TrimSpace(article.SiteName()); siteName != "" {
		page.SiteName = siteName
	}
	if excerpt := strings.TrimSpace(article.Excerpt()); excerpt != "" {
		page.Excerpt = excerpt
	} else if runes := []rune(plainText); len(runes) > maxExcerptRunes {
		page.Excerpt = string(runes[:maxExcerptRunes])
	} else {
		page.Excerpt = plainText
	}
	if image := resolveURL(documentBase, article.ImageURL()); image != "" && !isNonContentImage(image) {
		page.ImageURL = image
	} else {
		page.ImageURL = ExtractLeadImage(page.FinalURL, cleanHTML)
	}
	if published, err := article.PublishedTime(); err == nil && !published.IsZero() {
		utc := published.UTC()
		page.PublishedAt = &utc
	}
	page.LinkedURLs = ExtractLinkedURLs(page.FinalURL, cleanHTML)
	page.Status = "ok"
	return page
}

// FallbackTitleForURL renders the cleaned host and path of rawURL, without
// query or fragment, for use as a bookmark title when no better title exists.
func FallbackTitleForURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	path := strings.TrimRight(parsed.Path, "/")
	if path == "" {
		return host
	}
	return host + path
}

// baseExtractedPage fills the URL-derived fields shared by every status.
func baseExtractedPage(pageURL *url.URL) ExtractedPage {
	page := ExtractedPage{LinkedURLs: []string{}}
	if pageURL == nil {
		return page
	}
	finalURL := strings.TrimSpace(pageURL.String())
	if finalURL == "" || pageURL.Host == "" {
		return page
	}
	page.FinalURL = finalURL
	page.CanonicalURL = CanonicalizeURL(finalURL)
	page.Domain = strings.TrimPrefix(strings.ToLower(pageURL.Hostname()), "www.")
	page.SiteName = page.Domain
	page.Title = FallbackTitleForURL(finalURL)
	page.TitleSource = "fallback"
	return page
}

// prepareHTMLDocument promotes lazy images, resolves relative image and
// anchor URLs, and returns the rendered document plus its head title.
func prepareHTMLDocument(pageURL *url.URL, htmlBody string) (string, string) {
	doc, err := html.Parse(strings.NewReader(htmlBody))
	if err != nil {
		return htmlBody, ""
	}

	documentTitle := ""
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch node.Data {
			case "title":
				if documentTitle != "" {
					break
				}
				var text strings.Builder
				for child := node.FirstChild; child != nil; child = child.NextSibling {
					if child.Type == html.TextNode {
						text.WriteString(child.Data)
					}
				}
				documentTitle = strings.TrimSpace(text.String())
			case "img":
				src := nodeAttr(node, "src")
				if src == "" || strings.HasPrefix(strings.ToLower(src), "data:") {
					candidates := []string{nodeAttr(node, "data-src")}
					for _, set := range []string{nodeAttr(node, "data-srcset"), nodeAttr(node, "srcset")} {
						for _, entry := range strings.Split(set, ",") {
							if fields := strings.Fields(entry); len(fields) > 0 {
								candidates = append(candidates, fields[0])
							}
						}
					}
					for _, candidate := range candidates {
						if resolved := resolveURL(pageURL, candidate); resolved != "" {
							setAttr(node, "src", resolved)
							break
						}
					}
				}
				if resolved := resolveURL(pageURL, nodeAttr(node, "src")); resolved != "" {
					setAttr(node, "src", resolved)
				}
			case "a":
				if resolved := resolveURL(pageURL, nodeAttr(node, "href")); resolved != "" {
					setAttr(node, "href", resolved)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	var out strings.Builder
	if err := html.Render(&out, doc); err != nil {
		return htmlBody, documentTitle
	}
	return out.String(), documentTitle
}

// resolveURL resolves raw against base when it is relative and returns it only
// when the result is a safe absolute http(s) URL. Non-http schemes are left
// for the sanitizer.
func resolveURL(base *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") {
		return ""
	}
	reference, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if reference.Scheme == "" {
		if base == nil || base.Scheme == "" || base.Host == "" {
			return ""
		}
		reference = base.ResolveReference(reference)
	}
	return SafeHTTPURL(reference.String())
}

// redactIPLiterals replaces IPv4 literals and validated IPv6 literals with a
// fixed marker. Candidate colon groups are parsed as addresses so times and
// other colon-separated text survive.
func redactIPLiterals(message string) string {
	message = ipv6CandidatePattern.ReplaceAllStringFunc(message, func(candidate string) string {
		bracketed := strings.HasPrefix(candidate, "[")
		host := strings.TrimSuffix(strings.TrimPrefix(candidate, "["), "]")
		if zone := strings.IndexByte(host, '%'); zone >= 0 {
			host = host[:zone]
		}
		suffix := ""
		for host != "" && net.ParseIP(host) == nil {
			last := host[len(host)-1]
			if last != ':' && last != '.' {
				return candidate
			}
			suffix = string(last) + suffix
			host = host[:len(host)-1]
		}
		if host == "" || net.ParseIP(host) == nil {
			return candidate
		}
		if bracketed {
			suffix = ""
		}
		return "[redacted]" + suffix
	})
	return ipv4LiteralPattern.ReplaceAllString(message, "[redacted]")
}

// sanitizeExtractErrorMessage collapses whitespace, removes internal IP
// addresses, and caps network error text at maxExtractErrorBytes.
func sanitizeExtractErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	message := strings.Join(strings.Fields(err.Error()), " ")
	if strings.Contains(message, "blocked address") || strings.Contains(message, "blocked redirect") {
		return "request blocked"
	}
	message = redactIPLiterals(message)
	if len(message) > maxExtractErrorBytes {
		cut := maxExtractErrorBytes
		for cut > 0 && !utf8.RuneStart(message[cut]) {
			cut--
		}
		message = strings.TrimSpace(message[:cut])
	}
	return message
}
