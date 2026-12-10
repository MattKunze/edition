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
	"strconv"
	"strings"
	"time"
)

// FeedbackSyncState holds conditional-GET headers and watermarks for one Feedback sub-source.
type FeedbackSyncState struct {
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	LastSyncedAt string `json:"last_synced_at,omitempty"`
	LastPostAt   string `json:"last_post_at,omitempty"`
}

// FeedbackCredentials stores encrypted Feedback connection credentials and per-source sync state.
type FeedbackCredentials struct {
	BaseURL     string                       `json:"base_url"`
	FeedToken   string                       `json:"feed_token"`
	SourceETags map[string]FeedbackSyncState `json:"source_etags,omitempty"`
}

// FeedbackManifestSource describes one enabled source advertised by GET /feeds/{token}/sources.json.
type FeedbackManifestSource struct {
	ID              int64      `json:"id"`
	Platform        string     `json:"platform"`
	Kind            string     `json:"kind"`
	Title           string     `json:"title"`
	Slug            string     `json:"slug"`
	JSONURL         string     `json:"json_url"`
	AtomURL         string     `json:"atom_url"`
	StoredItemCount int        `json:"stored_item_count"`
	LastPolledAt    *time.Time `json:"last_polled_at,omitempty"`
}

// FeedbackManifest is the response payload from Feedback's /feeds/{token}/sources.json endpoint.
type FeedbackManifest struct {
	Version   int                      `json:"version"`
	Generator string                   `json:"generator"`
	BaseURL   string                   `json:"base_url"`
	Sources   []FeedbackManifestSource `json:"sources"`
}

// FeedbackConnector polls a Feedback instance via its token-gated manifest and per-source JSON Feeds.
type FeedbackConnector struct {
	jf *JSONFeedConnector
}

var _ SocialConnector = (*FeedbackConnector)(nil)

func NewFeedbackConnector(opts JSONFeedOptions) *FeedbackConnector {
	return &FeedbackConnector{
		jf: NewJSONFeedConnector(opts),
	}
}

func (c *FeedbackConnector) Platform() string { return "feedback" }

func (c *FeedbackConnector) Capabilities() Capabilities {
	return Capabilities{HasTimeline: true, HasFollows: false, HasBacklinks: false}
}

func (c *FeedbackConnector) SyncFollows(context.Context, SourceConfig) ([]NormalizedAccount, error) {
	return nil, nil
}

func (c *FeedbackConnector) SearchBacklinks(context.Context, SourceConfig, string, int) (BacklinkResult, error) {
	return BacklinkResult{}, nil
}

// ParseFeedbackInput normalizes either a tokenized Feedback URL (/feeds/<token>/...)
// or a bare base URL paired with an explicit feed token.
func ParseFeedbackInput(rawURL, rawToken string) (baseURL, feedToken string, err error) {
	trimmedURL := strings.TrimSpace(rawURL)
	trimmedToken := strings.TrimSpace(rawToken)
	if trimmedURL == "" {
		return "", "", errors.New("feedback URL is required")
	}

	u, err := url.Parse(trimmedURL)
	if err != nil {
		return "", "", redactFeedbackError(trimmedURL, trimmedToken, fmt.Errorf("invalid feedback URL: %w", err))
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", redactFeedbackError(trimmedURL, trimmedToken, fmt.Errorf("invalid feedback URL scheme %q (expected http or https)", u.Scheme))
	}
	if u.Hostname() == "" {
		return "", "", errors.New("invalid feedback URL: expected absolute http or https URL with host")
	}

	var urlToken string
	basePath := strings.TrimRight(u.Path, "/")
	segs := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	for i := 0; i+1 < len(segs); i++ {
		if segs[i] != "feeds" {
			continue
		}
		if segs[i+1] == "" {
			return "", "", errors.New("missing token in feedback URL path")
		}
		decodedTok, uerr := url.PathUnescape(segs[i+1])
		if uerr != nil {
			return "", "", redactFeedbackError(trimmedURL, trimmedToken, fmt.Errorf("invalid feedback URL token: %w", uerr))
		}
		urlToken = strings.TrimSpace(decodedTok)
		if urlToken == "" {
			return "", "", errors.New("missing token in feedback URL path")
		}
		if i == 0 {
			basePath = ""
		} else {
			decodedBase, berr := url.PathUnescape("/" + strings.Join(segs[:i], "/"))
			if berr != nil {
				return "", "", redactFeedbackError(trimmedURL, trimmedToken, fmt.Errorf("invalid feedback base path: %w", berr))
			}
			basePath = strings.TrimRight(decodedBase, "/")
		}
		break
	}

	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	u.User = nil
	u.Path = basePath
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	u.RawFragment = ""
	baseURL = strings.TrimRight(u.String(), "/")

	if urlToken != "" && trimmedToken != "" && urlToken != trimmedToken {
		return "", "", errors.New("feedback URL token does not match provided feed token")
	}
	feedToken = cmp.Or(urlToken, trimmedToken)
	if feedToken == "" {
		return "", "", errors.New("feedback feed token is required")
	}
	if strings.ContainsAny(feedToken, "\r\n") {
		return "", "", errors.New("invalid feedback feed token")
	}
	return baseURL, feedToken, nil
}

func normalizeFeedbackBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("feedback base URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("invalid feedback base URL: expected absolute http or https URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("invalid feedback base URL scheme %q (expected http or https)", u.Scheme)
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	u.User = nil
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	u.RawFragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

var reRedactFeedbackPath = regexp.MustCompile(`(/feeds/)[^/?#\s"]+`)

func redactFeedbackError(rawURL, token string, err error) error {
	if err == nil {
		return nil
	}
	redacted := redactFeedError(rawURL, err)
	msg := reRedactFeedsPath.ReplaceAllString(redacted.Error(), "${1}***${2}")
	msg = reRedactFeedbackPath.ReplaceAllString(msg, "${1}***")
	if tok := strings.TrimSpace(token); len(tok) >= 4 {
		msg = strings.ReplaceAll(msg, tok, "***")
		if escaped := url.PathEscape(tok); len(escaped) >= 4 && escaped != tok {
			msg = strings.ReplaceAll(msg, escaped, "***")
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

// FetchManifest fetches and validates GET <baseURL>/feeds/<token>/sources.json.
func (c *FeedbackConnector) FetchManifest(ctx context.Context, baseURL, token string) (FeedbackManifest, error) {
	cleanBase, err := normalizeFeedbackBaseURL(baseURL)
	if err != nil {
		return FeedbackManifest{}, err
	}
	tok := strings.TrimSpace(token)
	if tok == "" {
		return FeedbackManifest{}, errors.New("feedback feed token is required")
	}

	manifestURL := cleanBase + "/feeds/" + url.PathEscape(tok) + "/sources.json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return FeedbackManifest{}, redactFeedbackError(manifestURL, tok, fmt.Errorf("build manifest request: %w", err))
	}
	req.Header.Set("Accept", "application/json;q=0.9, */*;q=0.8")
	req.Header.Set("User-Agent", jsonFeedUserAgent)

	resp, err := c.jf.client.Do(req)
	if err != nil {
		return FeedbackManifest{}, redactFeedbackError(manifestURL, tok, fmt.Errorf("fetch feedback manifest: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return FeedbackManifest{}, fmt.Errorf("fetch feedback manifest %s: HTTP %d", RedactFeedURL(manifestURL), resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONFeedBytes+1))
	if err != nil {
		return FeedbackManifest{}, redactFeedbackError(manifestURL, tok, fmt.Errorf("read feedback manifest: %w", err))
	}
	if len(body) > maxJSONFeedBytes {
		return FeedbackManifest{}, fmt.Errorf("feedback manifest %s exceeds 8 MiB limit", RedactFeedURL(manifestURL))
	}

	var manifest FeedbackManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return FeedbackManifest{}, redactFeedbackError(manifestURL, tok, fmt.Errorf("parse feedback manifest: %w", err))
	}
	if manifest.Version != 1 {
		return FeedbackManifest{}, fmt.Errorf("unsupported feedback manifest version %d", manifest.Version)
	}
	if manifest.Sources == nil {
		return FeedbackManifest{}, errors.New("feedback manifest missing sources array")
	}

	for i := range manifest.Sources {
		manifest.Sources[i].Platform = strings.ToLower(strings.TrimSpace(manifest.Sources[i].Platform))
		manifest.Sources[i].Kind = strings.ToLower(strings.TrimSpace(manifest.Sources[i].Kind))
		manifest.Sources[i].Title = strings.TrimSpace(manifest.Sources[i].Title)
		manifest.Sources[i].Slug = strings.TrimSpace(manifest.Sources[i].Slug)
		manifest.Sources[i].JSONURL = strings.TrimSpace(manifest.Sources[i].JSONURL)
		manifest.Sources[i].AtomURL = strings.TrimSpace(manifest.Sources[i].AtomURL)
	}
	return manifest, nil
}

// PollSourceFeed fetches one Feedback sub-source JSON Feed using a URL built strictly
// from baseURL, token, platform, slug, and limit (never trusting cross-origin manifest URLs).
func (c *FeedbackConnector) PollSourceFeed(ctx context.Context, baseURL, token, platform, slug, kind string, limit int, state FeedbackSyncState) ([]NormalizedPost, FeedbackSyncState, bool, error) {
	cleanBase, err := normalizeFeedbackBaseURL(baseURL)
	if err != nil {
		return nil, state, false, err
	}
	tok := strings.TrimSpace(token)
	if tok == "" {
		return nil, state, false, errors.New("feedback feed token is required")
	}
	trimmedPlat := strings.TrimSpace(platform)
	trimmedSlug := strings.TrimSpace(slug)
	if trimmedPlat == "" || trimmedSlug == "" {
		return nil, state, false, errors.New("feedback source platform and slug are required")
	}
	if limit <= 0 {
		limit = 100
	}

	feedURL := cleanBase + "/feeds/" + url.PathEscape(tok) + "/" + url.PathEscape(trimmedPlat) + "/" + url.PathEscape(trimmedSlug) + ".json?limit=" + strconv.Itoa(limit)
	doc, newETag, newLastMod, notModified, err := c.jf.fetchJSONFeed(ctx, feedURL, state.ETag, state.LastModified, true)
	if err != nil {
		return nil, state, false, redactFeedbackError(feedURL, tok, err)
	}
	if notModified {
		return nil, state, true, nil
	}

	nextState := state
	nextState.ETag = newETag
	nextState.LastModified = newLastMod
	nextState.LastSyncedAt = time.Now().UTC().Format(time.RFC3339Nano)

	var newestPost time.Time
	if state.LastPostAt != "" {
		if parsed, perr := time.Parse(time.RFC3339Nano, state.LastPostAt); perr == nil {
			newestPost = parsed.UTC()
		}
	}

	normPlat := strings.ToLower(trimmedPlat)
	normKind := strings.ToLower(strings.TrimSpace(kind))
	posts := make([]NormalizedPost, 0, len(doc.Items))
	for _, item := range doc.Items {
		np, ok := normalizeJSONFeedItem(item, doc.feedHost)
		if !ok {
			continue
		}
		if (item.Feedback == nil || strings.TrimSpace(item.Feedback.Platform) == "") && normPlat != "" {
			np.Platform = normPlat
			np.Author.Platform = normPlat
		}
		np.SourceKind = normKind
		if !np.PostedAt.IsZero() && (newestPost.IsZero() || np.PostedAt.After(newestPost)) {
			newestPost = np.PostedAt
		}
		posts = append(posts, np)
	}
	if !newestPost.IsZero() {
		nextState.LastPostAt = newestPost.UTC().Format(time.RFC3339Nano)
	}
	return posts, nextState, false, nil
}

// PollTimeline implements SocialConnector across all manifest sources for callers using the generic interface.
func (c *FeedbackConnector) PollTimeline(ctx context.Context, src SourceConfig, _ string, since *time.Time) (TimelinePage, error) {
	var creds FeedbackCredentials
	if len(src.Credentials) > 0 {
		if err := json.Unmarshal(src.Credentials, &creds); err != nil {
			return TimelinePage{}, errors.New("invalid feedback credentials JSON")
		}
	}
	if strings.TrimSpace(creds.BaseURL) == "" || strings.TrimSpace(creds.FeedToken) == "" {
		return TimelinePage{}, errors.New("missing feedback credentials")
	}

	manifest, err := c.FetchManifest(ctx, creds.BaseURL, creds.FeedToken)
	if err != nil {
		return TimelinePage{}, err
	}

	etags := make(map[string]FeedbackSyncState, len(creds.SourceETags))
	for k, v := range creds.SourceETags {
		etags[k] = v
	}

	var allPosts []NormalizedPost
	var newestAt *time.Time
	var firstErr error
	succeeded := 0
	credsChanged := false

	for _, ms := range manifest.Sources {
		key := ms.Platform + "/" + ms.Slug
		prevState := etags[key]
		posts, nextState, notModified, serr := c.PollSourceFeed(ctx, creds.BaseURL, creds.FeedToken, ms.Platform, ms.Slug, ms.Kind, 100, prevState)
		if serr != nil {
			if firstErr == nil {
				firstErr = serr
			}
			continue
		}
		succeeded++
		if !notModified && nextState != prevState {
			etags[key] = nextState
			credsChanged = true
		}
		for _, np := range posts {
			if since != nil && !np.PostedAt.IsZero() && np.PostedAt.Before(*since) {
				continue
			}
			if !np.PostedAt.IsZero() && (newestAt == nil || np.PostedAt.After(*newestAt)) {
				t := np.PostedAt
				newestAt = &t
			}
			allPosts = append(allPosts, np)
		}
	}

	if len(manifest.Sources) > 0 && succeeded == 0 && firstErr != nil {
		return TimelinePage{}, firstErr
	}

	if credsChanged && src.OnCredentialsUpdated != nil {
		creds.SourceETags = etags
		encoded, err := json.Marshal(creds)
		if err != nil {
			return TimelinePage{}, errors.New("encode updated feedback credentials")
		}
		if err := src.OnCredentialsUpdated(ctx, encoded); err != nil {
			return TimelinePage{}, redactFeedbackError(creds.BaseURL, creds.FeedToken, fmt.Errorf("persist feedback credentials: %w", err))
		}
	}
	return TimelinePage{Posts: allPosts, NewestAt: newestAt}, nil
}
