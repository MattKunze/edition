package social

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/obra/edition/internal/feeds"
)

const (
	maxJSONFeedBytes  = 8 << 20
	jsonFeedUserAgent = "Edition/1.0"
)

type JSONFeedOptions struct {
	HTTPClient *http.Client
}

type JSONFeedCredentials struct {
	FeedURL         string `json:"feed_url"`
	ETag            string `json:"etag,omitempty"`
	LastModified    string `json:"last_modified,omitempty"`
	TreatAsFollowed bool   `json:"treat_as_followed"`
}

type JSONFeedConnector struct {
	client *http.Client
}

var _ SocialConnector = (*JSONFeedConnector)(nil)

func NewJSONFeedConnector(opts JSONFeedOptions) *JSONFeedConnector {
	return &JSONFeedConnector{
		client: cmp.Or(opts.HTTPClient, &http.Client{Timeout: 30 * time.Second}),
	}
}

func (c *JSONFeedConnector) Platform() string { return "jsonfeed" }
func (c *JSONFeedConnector) Capabilities() Capabilities {
	return Capabilities{HasTimeline: true, HasFollows: false, HasBacklinks: false}
}

func (c *JSONFeedConnector) SyncFollows(context.Context, SourceConfig) ([]NormalizedAccount, error) {
	return nil, nil
}

func (c *JSONFeedConnector) SearchBacklinks(context.Context, SourceConfig, string, int) (BacklinkResult, error) {
	return BacklinkResult{}, nil
}

var (
	reRedactFeedsPath  = regexp.MustCompile(`(/feeds/)[^/?#\s]+(/[^?#\s]*)`)
	reRedactQueryToken = regexp.MustCompile(`(?i)([?&])token=[^&#\s]*(&?)`)
)

// RedactFeedURL removes secret bearer tokens from Feedback /feeds/<token>/...
// paths, ?token=... query values, and URL userinfo before storing or logging.
func RedactFeedURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		redacted := reRedactFeedsPath.ReplaceAllString(trimmed, "${1}***${2}")
		redacted = reRedactQueryToken.ReplaceAllStringFunc(redacted, func(m string) string {
			if strings.HasPrefix(m, "?") && strings.HasSuffix(m, "&") {
				return "?"
			}
			return ""
		})
		return strings.TrimRight(redacted, "?&")
	}

	u.User = nil
	if u.RawQuery != "" {
		q := u.Query()
		changedQuery := false
		for key := range q {
			if strings.EqualFold(key, "token") {
				delete(q, key)
				changedQuery = true
			}
		}
		if changedQuery {
			u.RawQuery = q.Encode()
		}
	}
	return reRedactFeedsPath.ReplaceAllString(u.String(), "${1}***${2}")
}

func extractFeedSecrets(rawURL string) []string {
	var secrets []string
	add := func(s string) {
		if s != "" && s != "***" && !slices.Contains(secrets, s) {
			secrets = append(secrets, s)
		}
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err == nil {
		if u.User != nil {
			if user := u.User.Username(); user != "" {
				add(user)
			}
			if pw, ok := u.User.Password(); ok {
				add(pw)
			}
		}
		segs := strings.Split(u.Path, "/")
		for i := 0; i+2 < len(segs); i++ {
			if segs[i] == "feeds" && len(segs[i+1]) >= 8 {
				add(segs[i+1])
			}
		}
		for k, vals := range u.Query() {
			if strings.EqualFold(k, "token") {
				for _, v := range vals {
					add(v)
				}
			}
		}
	}
	return secrets
}

func redactFeedError(rawFeedURL string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if rawFeedURL != "" {
		msg = strings.ReplaceAll(msg, rawFeedURL, RedactFeedURL(rawFeedURL))
		for _, sec := range extractFeedSecrets(rawFeedURL) {
			msg = strings.ReplaceAll(msg, sec, "***")
		}
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s: %w", msg, context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", msg, context.DeadlineExceeded)
	}
	return errors.New(msg)
}

func (c *JSONFeedConnector) ValidateFeed(ctx context.Context, feedURL string) (string, error) {
	doc, _, _, _, err := c.fetchJSONFeed(ctx, feedURL, "", "", false)
	if err != nil {
		return "", err
	}
	return doc.titleOrHost, nil
}

func (c *JSONFeedConnector) PollTimeline(ctx context.Context, src SourceConfig, _ string, since *time.Time) (TimelinePage, error) {
	var creds JSONFeedCredentials
	if len(src.Credentials) > 0 {
		if err := json.Unmarshal(src.Credentials, &creds); err != nil {
			return TimelinePage{}, errors.New("invalid jsonfeed credentials JSON")
		}
	}
	feedURL := strings.TrimSpace(creds.FeedURL)
	if feedURL == "" {
		return TimelinePage{}, errors.New("missing json feed URL")
	}

	doc, newETag, newLastMod, notModified, err := c.fetchJSONFeed(ctx, feedURL, creds.ETag, creds.LastModified, true)
	if err != nil {
		return TimelinePage{}, err
	}
	if notModified {
		return TimelinePage{}, nil
	}

	if newETag != creds.ETag || newLastMod != creds.LastModified {
		creds.ETag = newETag
		creds.LastModified = newLastMod
		if src.OnCredentialsUpdated != nil {
			encoded, err := json.Marshal(creds)
			if err != nil {
				return TimelinePage{}, errors.New("encode updated jsonfeed credentials")
			}
			if err := src.OnCredentialsUpdated(ctx, encoded); err != nil {
				return TimelinePage{}, redactFeedError(feedURL, fmt.Errorf("persist jsonfeed credentials: %w", err))
			}
		}
	}

	var posts []NormalizedPost
	var newestAt *time.Time
	for _, item := range doc.Items {
		np, ok := normalizeJSONFeedItem(item, doc.feedHost)
		if !ok {
			continue
		}
		if since != nil && !np.PostedAt.IsZero() && np.PostedAt.Before(*since) {
			continue
		}
		if !np.PostedAt.IsZero() && (newestAt == nil || np.PostedAt.After(*newestAt)) {
			t := np.PostedAt
			newestAt = &t
		}
		posts = append(posts, np)
	}
	return TimelinePage{Posts: posts, NewestAt: newestAt}, nil
}

func (c *JSONFeedConnector) fetchJSONFeed(ctx context.Context, rawURL, etag, lastModified string, allowNotModified bool) (*jsonFeedDoc, string, string, bool, error) {
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return nil, "", "", false, errors.New("invalid json feed URL: expected absolute http or https URL")
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return nil, "", "", false, fmt.Errorf("invalid json feed URL scheme %q (expected http or https)", u.Scheme)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trimmed, nil)
	if err != nil {
		return nil, "", "", false, redactFeedError(trimmed, fmt.Errorf("build request: %w", err))
	}
	req.Header.Set("Accept", "application/feed+json, application/json;q=0.9, */*;q=0.8")
	req.Header.Set("User-Agent", jsonFeedUserAgent)
	if allowNotModified && etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if allowNotModified && lastModified != "" {
		req.Header.Set("If-Modified-Since", lastModified)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", "", false, redactFeedError(trimmed, fmt.Errorf("fetch json feed: %w", err))
	}
	defer resp.Body.Close()

	if allowNotModified && resp.StatusCode == http.StatusNotModified {
		return nil, etag, lastModified, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", false, fmt.Errorf("fetch json feed %s: HTTP %d", RedactFeedURL(trimmed), resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONFeedBytes+1))
	if err != nil {
		return nil, "", "", false, redactFeedError(trimmed, fmt.Errorf("read json feed: %w", err))
	}
	if len(body) > maxJSONFeedBytes {
		return nil, "", "", false, fmt.Errorf("json feed %s exceeds 8 MiB limit", RedactFeedURL(trimmed))
	}

	var doc jsonFeedDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, "", "", false, redactFeedError(trimmed, fmt.Errorf("parse json feed: %w", err))
	}
	if !strings.HasPrefix(strings.TrimSpace(doc.Version), "https://jsonfeed.org/version/") {
		return nil, "", "", false, fmt.Errorf("unsupported json feed version %q", doc.Version)
	}
	if doc.Items == nil {
		return nil, "", "", false, errors.New("json feed missing items array")
	}

	doc.feedHost = u.Hostname()
	doc.titleOrHost = cmp.Or(strings.TrimSpace(doc.Title), u.Hostname())
	return &doc, strings.TrimSpace(resp.Header.Get("ETag")), strings.TrimSpace(resp.Header.Get("Last-Modified")), false, nil
}

func normalizeJSONFeedItem(item jsonFeedItem, feedHost string) (NormalizedPost, bool) {
	postURL := feeds.SafeHTTPURL(item.URL)
	if postURL == "" {
		postURL = feeds.SafeHTTPURL(item.ID)
	}
	text := strings.TrimSpace(item.ContentText)
	if text == "" && strings.TrimSpace(item.ContentHTML) != "" {
		_, plain := feeds.SanitizeHTML(item.ContentHTML)
		text = strings.TrimSpace(plain)
	}
	if text == "" {
		text = cmp.Or(strings.TrimSpace(item.Summary), strings.TrimSpace(item.Title))
	}

	var authorMeta jsonFeedAuthor
	if len(item.Authors) > 0 {
		authorMeta = item.Authors[0]
	} else if item.Author != nil {
		authorMeta = *item.Author
	}

	var links []ExtractedLink
	linkIdx := make(map[string]int)
	addLink := func(l ExtractedLink) {
		clean := feeds.SafeHTTPURL(l.URL)
		if clean == "" {
			return
		}
		l.URL = clean
		l.Title = strings.TrimSpace(l.Title)
		l.Description = strings.TrimSpace(l.Description)
		l.ImageURL = feeds.SafeHTTPURL(l.ImageURL)
		if idx, ok := linkIdx[clean]; ok {
			links[idx].Title = cmp.Or(links[idx].Title, l.Title)
			links[idx].Description = cmp.Or(links[idx].Description, l.Description)
			links[idx].ImageURL = cmp.Or(links[idx].ImageURL, l.ImageURL)
			links[idx].IsQuoteLink = links[idx].IsQuoteLink && l.IsQuoteLink
			return
		}
		linkIdx[clean] = len(links)
		links = append(links, l)
	}

	postedAt := parseJSONFeedTime(item.DatePublished, item.DateModified)
	ext := feeds.SafeHTTPURL(item.ExternalURL)

	if fb := item.Feedback; fb != nil {
		plat := strings.ToLower(strings.TrimSpace(fb.Platform))
		if plat == "" {
			plat = "jsonfeed"
		}
		rid := cmp.Or(strings.TrimSpace(fb.RemoteID), strings.TrimSpace(item.ID), postURL)
		if rid == "" {
			return NormalizedPost{}, false
		}

		explicitHandle := normalizeHandle(fb.AuthorHandle)
		handle := explicitHandle
		displayName := strings.TrimSpace(cmp.Or(fb.AuthorName, authorMeta.Name))
		profileURL := feeds.SafeHTTPURL(cmp.Or(fb.AuthorURL, authorMeta.URL))
		avatarURL := feeds.SafeHTTPURL(cmp.Or(fb.AuthorAvatarURL, authorMeta.Avatar))
		if handle == "" {
			handle = deriveFallbackHandle(profileURL, displayName, feedHost)
		}
		authorRemoteID := cmp.Or(explicitHandle, profileURL, handle, strings.ToLower(displayName), "unknown")

		var repostedBy []string
		addReposter := func(raw string) {
			if norm := normalizeHandle(raw); norm != "" && !slices.Contains(repostedBy, norm) {
				repostedBy = append(repostedBy, norm)
			}
		}
		addReposter(fb.RepostedByHandle)
		for _, r := range fb.RepostedBy {
			addReposter(r)
		}
		if len(repostedBy) == 0 && strings.TrimSpace(fb.RepostedByName) != "" {
			addReposter(fb.RepostedByName)
		}

		isReply := hasTag(item.Tags, "reply")
		if fb.IsReply != nil {
			isReply = *fb.IsReply
		}
		replyRoot := ""
		if isReply {
			replyRoot = cmp.Or(strings.TrimSpace(fb.ReplyRootRemoteID), strings.TrimSpace(fb.ConversationID))
		}

		for _, u := range fb.OutboundURLs {
			target := cmp.Or(feeds.SafeHTTPURL(u.ResolvedURL), feeds.SafeHTTPURL(u.RawURL))
			addLink(ExtractedLink{
				URL:         target,
				Title:       u.Title,
				Description: u.Description,
			})
		}
		if ext != "" && !sameFeedURL(ext, postURL) && !hasCanonicalLink(links, ext) {
			addLink(ExtractedLink{URL: ext})
		}

		var quotedText, quotedURL, quotedAuthor string
		if qp := fb.QuotedPost; qp != nil {
			quotedText = cmp.Or(strings.TrimSpace(qp.BodyText), strings.TrimSpace(qp.Text))
			quotedURL = feeds.SafeHTTPURL(cmp.Or(qp.Permalink, qp.URL))
			quotedAuthor = normalizeHandle(qp.AuthorHandle)
			for _, u := range qp.OutboundURLs {
				target := cmp.Or(feeds.SafeHTTPURL(u.ResolvedURL), feeds.SafeHTTPURL(u.RawURL))
				addLink(ExtractedLink{
					URL:         target,
					Title:       u.Title,
					Description: u.Description,
					IsQuoteLink: true,
				})
			}
		}

		var likes, reposts, replies, quotes int
		if fb.Metrics != nil {
			likes = fb.Metrics.Likes
			reposts = fb.Metrics.Reposts
			replies = fb.Metrics.Replies
			quotes = fb.Metrics.Quotes
		}

		return NormalizedPost{
			Platform:           plat,
			RemoteID:           rid,
			PostURL:            postURL,
			Author:             NormalizedAccount{Platform: plat, RemoteID: authorRemoteID, Handle: handle, DisplayName: displayName, AvatarURL: avatarURL, ProfileURL: profileURL},
			Text:               text,
			QuotedText:         quotedText,
			QuotedURL:          quotedURL,
			QuotedAuthorHandle: quotedAuthor,
			ReplyRootRemoteID:  replyRoot,
			IsReply:            isReply,
			RepostedBy:         repostedBy,
			OutboundURLs:       links,
			LikeCount:          likes,
			RepostCount:        reposts,
			ReplyCount:         replies,
			QuoteCount:         quotes,
			PostedAt:           postedAt,
		}, true
	}

	rid := cmp.Or(strings.TrimSpace(item.ID), postURL)
	if rid == "" {
		return NormalizedPost{}, false
	}
	displayName := strings.TrimSpace(authorMeta.Name)
	profileURL := feeds.SafeHTTPURL(authorMeta.URL)
	avatarURL := feeds.SafeHTTPURL(authorMeta.Avatar)
	handle := deriveFallbackHandle(profileURL, displayName, feedHost)
	authorRemoteID := cmp.Or(profileURL, handle, strings.ToLower(displayName), feedHost, "unknown")

	if ext != "" && !sameFeedURL(ext, postURL) {
		addLink(ExtractedLink{
			URL:         ext,
			Title:       strings.TrimSpace(item.Title),
			Description: strings.TrimSpace(item.Summary),
		})
	}

	return NormalizedPost{
		Platform:     "jsonfeed",
		RemoteID:     rid,
		PostURL:      postURL,
		Author:       NormalizedAccount{Platform: "jsonfeed", RemoteID: authorRemoteID, Handle: handle, DisplayName: displayName, AvatarURL: avatarURL, ProfileURL: profileURL},
		Text:         text,
		OutboundURLs: links,
		PostedAt:     postedAt,
	}, true
}

func normalizeHandle(raw string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
}

func deriveFallbackHandle(profileURL, displayName, feedHost string) string {
	if strings.HasPrefix(displayName, "@") && !strings.ContainsAny(displayName, " \t") {
		if h := normalizeHandle(displayName); h != "" {
			return h
		}
	}
	if profileURL != "" {
		if u, err := url.Parse(profileURL); err == nil {
			segs := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(segs) > 0 && strings.HasPrefix(segs[0], "@") {
				if h := normalizeHandle(segs[0]); h != "" {
					return h
				}
			}
			if h := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www.")); h != "" {
				return h
			}
		}
	}
	if h := normalizeHandle(displayName); h != "" {
		return h
	}
	return cmp.Or(strings.ToLower(strings.TrimPrefix(feedHost, "www.")), "unknown")
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), want) {
			return true
		}
	}
	return false
}

func sameFeedURL(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ca, cb := feeds.CanonicalizeURL(a), feeds.CanonicalizeURL(b)
	return ca != "" && ca == cb
}

func hasCanonicalLink(links []ExtractedLink, target string) bool {
	ct := feeds.CanonicalizeURL(target)
	for _, l := range links {
		if l.URL == target || (ct != "" && feeds.CanonicalizeURL(l.URL) == ct) {
			return true
		}
	}
	return false
}

func parseJSONFeedTime(primary, fallback string) time.Time {
	layouts := []string{time.RFC3339Nano, time.RFC3339, time.RFC1123Z, time.RFC1123}
	for _, raw := range []string{primary, fallback} {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		for _, layout := range layouts {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC()
			}
		}
	}
	return time.Time{}
}

type jsonFeedDoc struct {
	Version string         `json:"version"`
	Title   string         `json:"title"`
	Items   []jsonFeedItem `json:"items"`

	feedHost    string
	titleOrHost string
}

type jsonFeedAuthor struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Avatar string `json:"avatar"`
}

type jsonFeedItem struct {
	ID            string            `json:"id"`
	URL           string            `json:"url"`
	ExternalURL   string            `json:"external_url"`
	Title         string            `json:"title"`
	ContentHTML   string            `json:"content_html"`
	ContentText   string            `json:"content_text"`
	Summary       string            `json:"summary"`
	DatePublished string            `json:"date_published"`
	DateModified  string            `json:"date_modified"`
	Authors       []jsonFeedAuthor  `json:"authors"`
	Author        *jsonFeedAuthor   `json:"author"`
	Tags          []string          `json:"tags"`
	Feedback      *feedbackItemMeta `json:"_feedback"`
}

type feedbackItemMeta struct {
	Platform          string              `json:"platform"`
	RemoteID          string              `json:"remote_id"`
	ConversationID    string              `json:"conversation_id"`
	ReplyRootRemoteID string              `json:"reply_root_remote_id"`
	AuthorHandle      string              `json:"author_handle"`
	AuthorName        string              `json:"author_name"`
	AuthorURL         string              `json:"author_url"`
	AuthorAvatarURL   string              `json:"author_avatar_url"`
	RepostedByHandle  string              `json:"reposted_by_handle"`
	RepostedByName    string              `json:"reposted_by_name"`
	RepostedBy        []string            `json:"reposted_by"`
	IsReply           *bool               `json:"is_reply"`
	Metrics           *feedbackMetrics    `json:"metrics"`
	OutboundURLs      []feedbackOutbound  `json:"outbound_urls"`
	QuotedPost        *feedbackQuotedPost `json:"quoted_post"`
}

type feedbackMetrics struct {
	Replies int `json:"replies"`
	Reposts int `json:"reposts"`
	Likes   int `json:"likes"`
	Quotes  int `json:"quotes"`
}

type feedbackOutbound struct {
	RawURL      string `json:"raw_url"`
	ResolvedURL string `json:"resolved_url"`
	DisplayURL  string `json:"display_url"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type feedbackQuotedPost struct {
	RemoteID     string             `json:"remote_id"`
	AuthorHandle string             `json:"author_handle"`
	AuthorName   string             `json:"author_name"`
	AuthorURL    string             `json:"author_url"`
	BodyText     string             `json:"body_text"`
	Text         string             `json:"text"`
	Permalink    string             `json:"permalink"`
	URL          string             `json:"url"`
	OutboundURLs []feedbackOutbound `json:"outbound_urls"`
}
