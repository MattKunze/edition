package social

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type BlueskyOptions struct {
	HTTPClient                                                               *http.Client
	IdentityURL, PLCDirectoryURL, DefaultPDSURL, DIDWebScheme, DIDWebBaseURL string
}

type BlueskyConnector struct {
	client                                                                   *http.Client
	identityURL, plcDirectoryURL, defaultPDSURL, didWebScheme, didWebBaseURL string
}

var _ SocialConnector = (*BlueskyConnector)(nil)

func NewBlueskyConnector(opts BlueskyOptions) *BlueskyConnector {
	return &BlueskyConnector{
		client:          cmp.Or(opts.HTTPClient, &http.Client{Timeout: 30 * time.Second}),
		identityURL:     strings.TrimRight(cmp.Or(opts.IdentityURL, "https://public.api.bsky.app"), "/"),
		plcDirectoryURL: strings.TrimRight(cmp.Or(opts.PLCDirectoryURL, "https://plc.directory"), "/"),
		defaultPDSURL:   strings.TrimRight(cmp.Or(opts.DefaultPDSURL, "https://bsky.social"), "/"),
		didWebScheme:    cmp.Or(opts.DIDWebScheme, "https"),
		didWebBaseURL:   strings.TrimRight(strings.TrimSpace(opts.DIDWebBaseURL), "/"),
	}
}

func (c *BlueskyConnector) Platform() string           { return "bluesky" }
func (c *BlueskyConnector) Capabilities() Capabilities { return Capabilities{true, true, true} }

func (c *BlueskyConnector) ResolveIdentity(ctx context.Context, handle string) (string, string, string, error) {
	norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
	if norm == "" {
		return "", "", "", errors.New("bluesky handle or DID is required")
	}
	did, normHandle := norm, ""
	if !strings.HasPrefix(norm, "did:") {
		normHandle = norm
		var res struct{ DID string }
		if err := c.doJSON(ctx, http.MethodGet, c.identityURL+"/xrpc/com.atproto.identity.resolveHandle?handle="+url.QueryEscape(normHandle), "", nil, &res); err == nil && strings.HasPrefix(res.DID, "did:") {
			did = res.DID
		} else if strings.Contains(normHandle, ".") {
			if req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, c.didWebScheme+"://"+normHandle+"/.well-known/atproto-did", nil); rerr == nil {
				if resp, derr := c.client.Do(req); derr == nil {
					b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
					resp.Body.Close()
					if s := strings.TrimSpace(string(b)); resp.StatusCode == http.StatusOK && strings.HasPrefix(s, "did:") {
						did = s
					}
				}
			}
		}
		if did == norm && !strings.HasPrefix(did, "did:") {
			return "", "", "", fmt.Errorf("failed to resolve Bluesky handle %q", normHandle)
		}
	}
	docURL := c.plcDirectoryURL + "/" + url.PathEscape(did)
	if rest, ok := strings.CutPrefix(did, "did:web:"); ok {
		parts := strings.Split(rest, ":")
		host, err := url.PathUnescape(parts[0])
		if parts[0] == "" || err != nil {
			return "", "", "", fmt.Errorf("invalid did:web %q", did)
		}
		docPath := "/.well-known/did.json"
		if len(parts) > 1 {
			docPath = "/" + strings.Join(parts[1:], "/") + "/did.json"
		}
		docURL = cmp.Or(c.didWebBaseURL, c.didWebScheme+"://"+host) + docPath
	} else if !strings.HasPrefix(did, "did:plc:") {
		return "", "", "", fmt.Errorf("unsupported DID method in %q", did)
	}
	var doc struct {
		AlsoKnownAs []string
		Service     []struct{ ID, Type, ServiceEndpoint string }
	}
	if err := c.doJSON(ctx, http.MethodGet, docURL, "", nil, &doc); err != nil {
		return "", "", "", fmt.Errorf("resolve DID document: %w", err)
	}
	pdsURL := c.defaultPDSURL
	for _, s := range doc.Service {
		if valid := safeHTTPURL(s.ServiceEndpoint, false); valid != "" && (s.Type == "AtprotoPersonalDataServer" || s.ID == "#atproto_pds") {
			pdsURL = strings.TrimRight(valid, "/")
			break
		}
	}
	for _, aka := range doc.AlsoKnownAs {
		if rest, ok := strings.CutPrefix(strings.ToLower(aka), "at://"); normHandle == "" && ok {
			normHandle = strings.TrimSpace(rest)
		}
	}
	return did, pdsURL, normHandle, nil
}

func (c *BlueskyConnector) CreateSession(ctx context.Context, pdsURL, identifier, appPassword string) (*BlueskyCredentials, error) {
	creds, err := c.sessionPost(ctx, pdsURL, "createSession", "", map[string]string{"identifier": identifier, "password": appPassword})
	if err == nil {
		creds.AppPassword = appPassword
	}
	return creds, err
}

func (c *BlueskyConnector) RefreshSession(ctx context.Context, pdsURL, refreshJWT string) (*BlueskyCredentials, error) {
	if strings.TrimSpace(refreshJWT) == "" {
		return nil, errors.New("missing refresh JWT")
	}
	return c.sessionPost(ctx, pdsURL, "refreshSession", refreshJWT, nil)
}

func (c *BlueskyConnector) sessionPost(ctx context.Context, pdsURL, method, bearer string, payload any) (*BlueskyCredentials, error) {
	pds := strings.TrimRight(cmp.Or(pdsURL, c.defaultPDSURL), "/")
	var out struct{ DID, Handle, AccessJWT, RefreshJWT string }
	if err := c.doJSON(ctx, http.MethodPost, pds+"/xrpc/com.atproto.server."+method, bearer, payload, &out); err != nil {
		return nil, fmt.Errorf("%s failed: %w", method, err)
	}
	return &BlueskyCredentials{Handle: strings.ToLower(strings.TrimSpace(out.Handle)), DID: out.DID, PDSURL: pds, AccessJWT: out.AccessJWT, RefreshJWT: out.RefreshJWT}, nil
}

func (c *BlueskyConnector) SyncFollows(ctx context.Context, src SourceConfig) ([]NormalizedAccount, error) {
	creds, pds, err := parseCreds(src, c.defaultPDSURL)
	if err != nil {
		return nil, err
	}
	actor := cmp.Or(creds.DID, src.AccountID, creds.Handle, src.Handle)
	if actor == "" {
		return nil, errors.New("missing Bluesky actor for getFollows")
	}
	var out []NormalizedAccount
	seen := make(map[string]bool)
	for page, cursor := 0, ""; page < 50; page++ {
		path := "/xrpc/app.bsky.graph.getFollows?actor=" + url.QueryEscape(actor) + "&limit=100"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var resp struct {
			Cursor  string
			Follows []bskyActorView
		}
		if err := c.authGet(ctx, &src, &creds, pds, path, &resp); err != nil {
			return nil, err
		}
		for _, f := range resp.Follows {
			if f.DID != "" && !seen[f.DID] {
				seen[f.DID] = true
				out = append(out, normalizeActor(f))
			}
		}
		if cursor = resp.Cursor; cursor == "" || len(resp.Follows) == 0 {
			break
		}
	}
	return out, nil
}

func (c *BlueskyConnector) PollTimeline(ctx context.Context, src SourceConfig, cursor string, since *time.Time) (TimelinePage, error) {
	creds, pds, err := parseCreds(src, c.defaultPDSURL)
	if err != nil {
		return TimelinePage{}, err
	}
	posts, indexByURI, newestAt, nextCursor := []NormalizedPost(nil), make(map[string]int), (*time.Time)(nil), cursor
	for page := 0; page < 5; page++ {
		path := "/xrpc/app.bsky.feed.getTimeline?limit=100"
		if nextCursor != "" {
			path += "&cursor=" + url.QueryEscape(nextCursor)
		}
		var resp struct {
			Cursor string
			Feed   []bskyFeedItem
		}
		if err := c.authGet(ctx, &src, &creds, pds, path, &resp); err != nil {
			return TimelinePage{}, err
		}
		hitSince := false
		for _, item := range resp.Feed {
			effTime, reposter := parseBSKYTime(item.Post.Record.CreatedAt, item.Post.IndexedAt), ""
			if r := item.Reason; r != nil && r.Type == "app.bsky.feed.defs#reasonRepost" {
				reposter = strings.ToLower(strings.TrimSpace(r.By.Handle))
				effTime = cmp.Or(parseBSKYTime(r.IndexedAt, ""), effTime)
			}
			if !effTime.IsZero() && (newestAt == nil || effTime.After(*newestAt)) {
				newestAt = &effTime
			}
			if since != nil && !effTime.IsZero() && !effTime.After(*since) {
				hitSince = true
				continue
			}
			if idx, ok := indexByURI[item.Post.URI]; ok {
				if reposter != "" && !slices.Contains(posts[idx].RepostedBy, reposter) {
					posts[idx].RepostedBy = append(posts[idx].RepostedBy, reposter)
				}
				continue
			}
			np := normalizePost(item.Post)
			if reposter != "" {
				np.RepostedBy = []string{reposter}
			}
			indexByURI[np.RemoteID], posts = len(posts), append(posts, np)
		}
		if nextCursor = resp.Cursor; hitSince || nextCursor == "" || len(resp.Feed) == 0 {
			break
		}
	}
	return TimelinePage{Posts: posts, NextCursor: nextCursor, NewestAt: newestAt}, nil
}

func (c *BlueskyConnector) SearchBacklinks(ctx context.Context, src SourceConfig, canonicalURL string, limit int) (BacklinkResult, error) {
	creds, pds, err := parseCreds(src, c.defaultPDSURL)
	if err != nil {
		return BacklinkResult{}, err
	}
	if limit <= 0 {
		limit = 25
	}
	path := "/xrpc/app.bsky.feed.searchPosts?q=" + url.QueryEscape(canonicalURL) + "&url=" + url.QueryEscape(canonicalURL) + "&sort=top&limit=" + strconv.Itoa(min(limit, 100))
	var resp struct {
		Posts     []bskyPostView
		HitsTotal int
		Cursor    string
	}
	if err := c.authGet(ctx, &src, &creds, pds, path, &resp); err != nil {
		return BacklinkResult{}, err
	}
	posts := make([]NormalizedPost, 0, len(resp.Posts))
	for _, p := range resp.Posts {
		posts = append(posts, normalizePost(p))
	}
	return BacklinkResult{Posts: posts, HitsTotal: resp.HitsTotal, Cursor: resp.Cursor}, nil
}

func (c *BlueskyConnector) authGet(ctx context.Context, src *SourceConfig, creds *BlueskyCredentials, pds, pathAndQuery string, out any) error {
	endpoint := pds + pathAndQuery
	if creds.AccessJWT != "" {
		err := c.doJSON(ctx, http.MethodGet, endpoint, creds.AccessJWT, nil, out)
		var xerr *xrpcError
		if err == nil || !errors.As(err, &xerr) || (xerr.Status != 401 && (xerr.Status != 400 || xerr.Code != "ExpiredToken")) {
			return err
		}
	}
	refreshed, refreshErr := (*BlueskyCredentials)(nil), error(nil)
	if creds.RefreshJWT != "" {
		refreshed, refreshErr = c.RefreshSession(ctx, pds, creds.RefreshJWT)
	}
	if refreshed == nil && creds.AppPassword != "" {
		refreshed, refreshErr = c.CreateSession(ctx, pds, cmp.Or(creds.DID, creds.Handle, src.AccountID, src.Handle), creds.AppPassword)
	}
	if refreshed == nil {
		return cmp.Or(refreshErr, errors.New("bluesky session expired"))
	}
	creds.AccessJWT, creds.RefreshJWT, creds.PDSURL = refreshed.AccessJWT, refreshed.RefreshJWT, pds
	creds.DID, creds.Handle = cmp.Or(refreshed.DID, creds.DID), cmp.Or(refreshed.Handle, creds.Handle)
	if src.OnCredentialsUpdated != nil {
		if encoded, err := json.Marshal(creds); err != nil {
			return errors.New("encode updated credentials")
		} else if err := src.OnCredentialsUpdated(ctx, encoded); err != nil {
			return fmt.Errorf("persist refreshed credentials: %w", err)
		}
	}
	return c.doJSON(ctx, http.MethodGet, endpoint, creds.AccessJWT, nil, out)
}

func (c *BlueskyConnector) doJSON(ctx context.Context, method, endpoint, bearer string, payload, out any) error {
	var rdr io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return errors.New("encode request JSON")
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, rdr)
	if err != nil {
		return errors.New("build HTTP request")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("request %s: %w", req.URL.Path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		xerr := &xrpcError{Status: resp.StatusCode}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(xerr)
		return xerr
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

type xrpcError struct {
	Status  int
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (e *xrpcError) Error() string {
	return fmt.Sprintf("atproto HTTP %d (%s): %s", e.Status, e.Code, e.Message)
}

func parseCreds(src SourceConfig, defaultPDS string) (BlueskyCredentials, string, error) {
	var creds BlueskyCredentials
	if len(src.Credentials) > 0 && json.Unmarshal(src.Credentials, &creds) != nil {
		return BlueskyCredentials{}, "", errors.New("invalid bluesky credentials JSON")
	}
	return creds, strings.TrimRight(cmp.Or(creds.PDSURL, src.ServiceURL, defaultPDS), "/"), nil
}

func normalizeActor(a bskyActorView) NormalizedAccount {
	h, prof := strings.ToLower(strings.TrimSpace(a.Handle)), ""
	if actor := cmp.Or(h, a.DID); actor != "" {
		prof = "https://bsky.app/profile/" + actor
	}
	return NormalizedAccount{"bluesky", a.DID, h, strings.TrimSpace(a.DisplayName), safeHTTPURL(a.Avatar, false), prof}
}

func normalizePost(p bskyPostView) NormalizedPost {
	author := normalizeActor(p.Author)
	np := NormalizedPost{
		Platform: "bluesky", RemoteID: p.URI, PostURL: atPostURL(p.URI, author.Handle), Author: author,
		Text: p.Record.Text, LikeCount: p.LikeCount, RepostCount: p.RepostCount, ReplyCount: p.ReplyCount,
		QuoteCount: p.QuoteCount, PostedAt: parseBSKYTime(p.Record.CreatedAt, p.IndexedAt),
	}
	if p.Record.Reply != nil {
		np.IsReply, np.ReplyRootRemoteID = true, p.Record.Reply.Root.URI
	}
	links, linkIdx := []ExtractedLink(nil), make(map[string]int)
	var addLinks func([]bskyEmbedView, []bskyFacet, bool)
	addLinks = func(embeds []bskyEmbedView, facets []bskyFacet, isQuote bool) {
		add := func(l ExtractedLink) {
			if clean := safeHTTPURL(l.URL, true); clean != "" {
				l.URL, l.ImageURL = clean, safeHTTPURL(l.ImageURL, false)
				if i, ok := linkIdx[clean]; ok {
					links[i].Title, links[i].Description, links[i].ImageURL, links[i].IsQuoteLink = cmp.Or(links[i].Title, l.Title), cmp.Or(links[i].Description, l.Description), cmp.Or(links[i].ImageURL, l.ImageURL), links[i].IsQuoteLink && l.IsQuoteLink
				} else {
					linkIdx[clean], links = len(links), append(links, l)
				}
			}
		}
		for i := range embeds {
			if e := &embeds[i]; e.Type == "app.bsky.embed.external#view" && e.External != nil {
				add(ExtractedLink{e.External.URI, e.External.Title, e.External.Description, e.External.Thumb, isQuote})
			} else if e.Type == "app.bsky.embed.recordWithMedia#view" && e.Media != nil {
				addLinks([]bskyEmbedView{*e.Media}, nil, isQuote)
			}
		}
		for _, f := range facets {
			for _, feat := range f.Features {
				if feat.Type == "app.bsky.richtext.facet#link" && feat.URI != "" {
					add(ExtractedLink{URL: feat.URI, IsQuoteLink: isQuote})
				}
			}
		}
	}
	var q *bskyRecordView
	if p.Embed != nil {
		addLinks([]bskyEmbedView{*p.Embed}, nil, false)
		if p.Embed.Type == "app.bsky.embed.record#view" {
			q = p.Embed.Record
		} else if p.Embed.Type == "app.bsky.embed.recordWithMedia#view" && p.Embed.Record != nil {
			q = p.Embed.Record.Record
		}
	}
	addLinks(nil, p.Record.Facets, false)
	if q != nil && (q.Type == "" || q.Type == "app.bsky.embed.record#viewRecord") && q.URI != "" {
		qh := strings.ToLower(strings.TrimSpace(q.Author.Handle))
		np.QuotedText, np.QuotedAuthorHandle, np.QuotedURL = q.Value.Text, qh, atPostURL(q.URI, qh)
		addLinks(q.Embeds, q.Value.Facets, true)
	}
	np.OutboundURLs = links
	return np
}
func parseBSKYTime(primary, fallback string) time.Time {
	for _, raw := range []string{primary, fallback} {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw)); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
func atPostURL(atURI, handle string) string {
	if !strings.HasPrefix(atURI, "at://") {
		return safeHTTPURL(atURI, false)
	}
	if parts := strings.Split(strings.TrimPrefix(atURI, "at://"), "/"); len(parts) >= 3 && parts[1] == "app.bsky.feed.post" && parts[2] != "" {
		return "https://bsky.app/profile/" + cmp.Or(handle, parts[0]) + "/post/" + parts[2]
	}
	return ""
}

func safeHTTPURL(raw string, blockSocial bool) string {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") {
		return ""
	}
	if h := strings.ToLower(u.Hostname()); blockSocial && (h == "bsky.app" || strings.HasSuffix(h, ".bsky.app") || h == "bsky.social" || strings.HasSuffix(h, ".bsky.social")) {
		return ""
	}
	return trimmed
}

type bskyActorView struct{ DID, Handle, DisplayName, Avatar string }
type bskyFacet struct {
	Features []struct {
		Type string `json:"$type"`
		URI  string
	}
}
type bskyPostRecord struct {
	Text, CreatedAt string
	Facets          []bskyFacet
	Reply           *struct{ Root struct{ URI string } }
}
type bskyEmbedView struct {
	Type     string `json:"$type"`
	External *struct{ URI, Title, Description, Thumb string }
	Media    *bskyEmbedView
	Record   *bskyRecordView
}
type bskyRecordView struct {
	Type   string `json:"$type"`
	URI    string
	Author bskyActorView
	Value  bskyPostRecord
	Embeds []bskyEmbedView
	Record *bskyRecordView
}
type bskyFeedItem struct {
	Post   bskyPostView
	Reason *struct {
		Type      string `json:"$type"`
		IndexedAt string
		By        bskyActorView
	}
}
type bskyPostView struct {
	URI, IndexedAt                                 string
	Author                                         bskyActorView
	Record                                         bskyPostRecord
	Embed                                          *bskyEmbedView
	LikeCount, RepostCount, ReplyCount, QuoteCount int
}
