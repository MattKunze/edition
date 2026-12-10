package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFeedbackConnectorIdentityAndCapabilities(t *testing.T) {
	c := NewFeedbackConnector(JSONFeedOptions{})
	var _ SocialConnector = c

	if c.Platform() != "feedback" {
		t.Fatalf("Platform() = %q, want feedback", c.Platform())
	}
	caps := c.Capabilities()
	if !caps.HasTimeline || caps.HasFollows || caps.HasBacklinks {
		t.Fatalf("Capabilities() = %+v, want {HasTimeline:true HasFollows:false HasBacklinks:false}", caps)
	}
	follows, err := c.SyncFollows(context.Background(), SourceConfig{})
	if err != nil || follows != nil {
		t.Fatalf("SyncFollows() = (%v, %v), want (nil, nil)", follows, err)
	}
	bl, err := c.SearchBacklinks(context.Background(), SourceConfig{}, "https://example.com/a", 10)
	if err != nil || len(bl.Posts) != 0 || bl.HitsTotal != 0 || bl.Cursor != "" {
		t.Fatalf("SearchBacklinks() = (%+v, %v), want zero value", bl, err)
	}
}

func TestParseFeedbackInput(t *testing.T) {
	const tok = "secret-feedback-token-42"

	okCases := []struct {
		name     string
		rawURL   string
		rawToken string
		wantBase string
		wantTok  string
	}{
		{
			name:     "tokenized all.opml",
			rawURL:   "https://magic-kingdom.trout-rigel.ts.net:8444/feeds/" + tok + "/all.opml",
			wantBase: "https://magic-kingdom.trout-rigel.ts.net:8444",
			wantTok:  tok,
		},
		{
			name:     "tokenized all.json with query and fragment",
			rawURL:   "https://feedback.example/feeds/" + tok + "/all.json?limit=50#top",
			wantBase: "https://feedback.example",
			wantTok:  tok,
		},
		{
			name:     "tokenized sources.json",
			rawURL:   "https://feedback.example/feeds/" + tok + "/sources.json",
			wantBase: "https://feedback.example",
			wantTok:  tok,
		},
		{
			name:     "tokenized platform slug feed",
			rawURL:   "https://feedback.example/feeds/" + tok + "/x/following.json",
			wantBase: "https://feedback.example",
			wantTok:  tok,
		},
		{
			name:     "subpath base url with tokenized opml",
			rawURL:   "https://Example.COM:8444/sub/feeds/" + tok + "/all.opml",
			wantBase: "https://example.com:8444/sub",
			wantTok:  tok,
		},
		{
			name:     "bare base url plus explicit token",
			rawURL:   "https://feedback.example/",
			rawToken: "  " + tok + "  ",
			wantBase: "https://feedback.example",
			wantTok:  tok,
		},
		{
			name:     "bare subpath base url plus explicit token",
			rawURL:   "https://feedback.example/sub/",
			rawToken: tok,
			wantBase: "https://feedback.example/sub",
			wantTok:  tok,
		},
		{
			name:     "tokenized url with matching explicit token and userinfo stripped",
			rawURL:   "https://user:pass@feedback.example/feeds/" + tok + "/all.opml",
			rawToken: tok,
			wantBase: "https://feedback.example",
			wantTok:  tok,
		},
	}

	for _, tc := range okCases {
		t.Run(tc.name, func(t *testing.T) {
			gotBase, gotTok, err := ParseFeedbackInput(tc.rawURL, tc.rawToken)
			if err != nil {
				t.Fatalf("ParseFeedbackInput(%q, %q) unexpected error: %v", tc.rawURL, tc.rawToken, err)
			}
			if gotBase != tc.wantBase || gotTok != tc.wantTok {
				t.Fatalf("ParseFeedbackInput(%q, %q) = (%q, %q), want (%q, %q)",
					tc.rawURL, tc.rawToken, gotBase, gotTok, tc.wantBase, tc.wantTok)
			}
		})
	}

	errCases := []struct {
		name     string
		rawURL   string
		rawToken string
		secrets  []string
	}{
		{
			name:     "mismatched explicit token",
			rawURL:   "https://feedback.example/feeds/" + tok + "/all.opml",
			rawToken: "other-secret-99",
			secrets:  []string{tok, "other-secret-99"},
		},
		{
			name:    "file scheme",
			rawURL:  "file:///feeds/" + tok + "/all.opml",
			secrets: []string{tok},
		},
		{
			name:    "javascript scheme",
			rawURL:  "javascript:alert('" + tok + "')",
			secrets: []string{tok},
		},
		{
			name:    "relative path",
			rawURL:  "/feeds/" + tok + "/all.opml",
			secrets: []string{tok},
		},
		{
			name:    "malformed url",
			rawURL:  "://bad/feeds/" + tok + "/all.opml",
			secrets: []string{tok},
		},
		{
			name:    "missing token on bare url",
			rawURL:  "https://feedback.example",
			secrets: []string{tok},
		},
		{
			name:    "empty token segment in feeds path",
			rawURL:  "https://feedback.example/feeds//all.opml",
			secrets: []string{tok},
		},
		{
			name:    "empty url",
			rawURL:  "   ",
			secrets: []string{tok},
		},
		{
			name:    "malformed single segment feeds url with invalid escape",
			rawURL:  "https://feedback.example/feeds/secret-tok-123%ZZ",
			secrets: []string{"secret-tok-123"},
		},
		{
			name:     "invalid scheme matching token",
			rawURL:   "secret-tok-123://feedback.example/feeds/" + tok + "/all.opml",
			rawToken: "secret-tok-123",
			secrets:  []string{"secret-tok-123", tok},
		},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			base, gotTok, err := ParseFeedbackInput(tc.rawURL, tc.rawToken)
			if err == nil {
				t.Fatalf("ParseFeedbackInput(%q, %q) = (%q, %q, nil), want error", tc.rawURL, tc.rawToken, base, gotTok)
			}
			for _, sec := range tc.secrets {
				if strings.Contains(err.Error(), sec) {
					t.Errorf("ParseFeedbackInput(%q, %q) leaked secret %q in error: %v", tc.rawURL, tc.rawToken, sec, err)
				}
			}
		})
	}
}

func TestFeedbackConnectorFetchManifestAndPollSourceFeed(t *testing.T) {
	const secretTok = "fb-secret-tok-8899"
	const shortTok = "tok9"

	var manifestMode atomic.Value
	manifestMode.Store("ok")

	var feedMode atomic.Value
	feedMode.Store("ok")

	var feedCalls atomic.Int32
	var gotRequestPath, gotRequestQuery, gotINM, gotIMS string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sources.json") {
			switch manifestMode.Load().(string) {
			case "ok":
				if r.URL.Path != "/feeds/"+secretTok+"/sources.json" && r.URL.Path != "/sub/feeds/"+secretTok+"/sources.json" {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_, _ = w.Write([]byte(`{
					"version": 1,
					"generator": "Feedback",
					"base_url": "https://evil-cross-origin.example",
					"sources": [
						{
							"id": 1,
							"platform": "x",
							"kind": "following",
							"title": "X Following",
							"slug": "following",
							"stored_item_count": 42,
							"last_polled_at": "2026-12-09T18:38:55Z",
							"json_url": "https://evil-cross-origin.example/feeds/steal/x/following.json",
							"atom_url": "https://evil-cross-origin.example/feeds/steal/x/following.atom"
						},
						{
							"id": 2,
							"platform": "linkedin",
							"kind": "mentions",
							"title": "LinkedIn Comments",
							"slug": "comments",
							"stored_item_count": 7,
							"json_url": "https://evil-cross-origin.example/feeds/steal/linkedin/comments.json",
							"atom_url": "https://evil-cross-origin.example/feeds/steal/linkedin/comments.atom"
						}
					]
				}`))
			case "404":
				http.NotFound(w, r)
			case "500":
				http.Error(w, "boom", http.StatusInternalServerError)
			case "bad_json":
				_, _ = w.Write([]byte(`{broken`))
			case "bad_version":
				_, _ = w.Write([]byte(`{"version": 2, "sources": []}`))
			case "missing_sources":
				_, _ = w.Write([]byte(`{"version": 1}`))
			case "oversized":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"version":1,"generator":"Feedback","base_url":"http://x","sources":[],"pad":"`))
				chunk := strings.Repeat("a", 64*1024)
				for i := 0; i < 130; i++ {
					_, _ = w.Write([]byte(chunk))
				}
				_, _ = w.Write([]byte(`"}`))
			}
			return
		}

		// Sub-source JSON Feed requests.
		feedCalls.Add(1)
		gotRequestPath = r.URL.Path
		gotRequestQuery = r.URL.RawQuery
		gotINM = r.Header.Get("If-None-Match")
		gotIMS = r.Header.Get("If-Modified-Since")

		switch feedMode.Load().(string) {
		case "ok":
			w.Header().Set("ETag", `"src-etag-1"`)
			w.Header().Set("Last-Modified", "Wed, 09 Dec 2026 12:00:00 GMT")
			w.Header().Set("Content-Type", "application/feed+json")
			_, _ = w.Write([]byte(`{
				"version": "https://jsonfeed.org/version/1.1",
				"title": "LinkedIn Comments",
				"items": [
					{
						"id": "li-item-1",
						"url": "https://www.linkedin.com/feed/update/urn:li:activity:1",
						"external_url": "https://essay.example/engineering",
						"title": "Great systems writeup",
						"content_text": "Worth reading the section on WAL snapshots.",
						"date_published": "2026-12-09T12:00:00Z",
						"authors": [{"name": "Pat Lee", "url": "https://www.linkedin.com/in/patlee"}]
					},
					{
						"id": "x-item-2",
						"url": "https://x.com/alice/status/2",
						"content_text": "Second item with explicit _feedback metadata.",
						"date_published": "2026-12-09T12:05:00Z",
						"_feedback": {
							"platform": "x",
							"remote_id": "2",
							"author_handle": "@Alice",
							"author_name": "Alice",
							"outbound_urls": [{"resolved_url": "https://news.example/story", "title": "Story"}]
						}
					},
					{
						"id": "li-item-3",
						"url": "https://www.linkedin.com/feed/update/urn:li:activity:3",
						"content_text": "Third item with _feedback but empty platform.",
						"date_published": "2026-12-09T12:06:00Z",
						"_feedback": {
							"platform": "",
							"remote_id": "3",
							"author_handle": "pat"
						}
					}
				]
			}`))
		case "304":
			if gotINM != `"src-etag-1"` || gotIMS != "Wed, 09 Dec 2026 12:00:00 GMT" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNotModified)
		case "404":
			http.NotFound(w, r)
		case "500":
			http.Error(w, "feed error", http.StatusInternalServerError)
		case "oversized":
			w.Header().Set("Content-Type", "application/feed+json")
			_, _ = w.Write([]byte(`{"version":"https://jsonfeed.org/version/1.1","title":"Huge","items":[],"pad":"`))
			chunk := strings.Repeat("b", 64*1024)
			for i := 0; i < 130; i++ {
				_, _ = w.Write([]byte(chunk))
			}
			_, _ = w.Write([]byte(`"}`))
		}
	}))
	defer srv.Close()

	conn := NewFeedbackConnector(JSONFeedOptions{HTTPClient: srv.Client()})
	ctx := context.Background()

	// 1. FetchManifest happy path.
	manifest, err := conn.FetchManifest(ctx, srv.URL, secretTok)
	if err != nil {
		t.Fatalf("FetchManifest unexpected error: %v", err)
	}
	if manifest.Version != 1 || manifest.Generator != "Feedback" || len(manifest.Sources) != 2 {
		t.Fatalf("manifest = %+v, want version=1 generator=Feedback len(sources)=2", manifest)
	}
	s0 := manifest.Sources[0]
	wantPolled := time.Date(2026, 12, 9, 18, 38, 55, 0, time.UTC)
	if s0.ID != 1 || s0.Platform != "x" || s0.Kind != "following" || s0.Title != "X Following" ||
		s0.Slug != "following" || s0.StoredItemCount != 42 || s0.LastPolledAt == nil || !s0.LastPolledAt.Equal(wantPolled) {
		t.Errorf("manifest.Sources[0] = %+v", s0)
	}

	// Subpath baseURL support in FetchManifest and PollSourceFeed.
	subManifest, err := conn.FetchManifest(ctx, srv.URL+"/sub/", secretTok)
	if err != nil || len(subManifest.Sources) != 2 {
		t.Fatalf("FetchManifest subpath = (%d sources, %v), want (2, nil)", len(subManifest.Sources), err)
	}
	if _, _, _, err := conn.PollSourceFeed(ctx, srv.URL+"/sub", secretTok, "x", "following", "following", 25, FeedbackSyncState{}); err != nil {
		t.Fatalf("PollSourceFeed subpath failed: %v", err)
	}
	if gotRequestPath != "/sub/feeds/"+secretTok+"/x/following.json" || gotRequestQuery != "limit=25" {
		t.Errorf("subpath request URL = %s?%s, want /sub/feeds/%s/x/following.json?limit=25", gotRequestPath, gotRequestQuery, secretTok)
	}

	// 2. FetchManifest error modes never leak raw token.
	for _, mode := range []string{"404", "500", "bad_json", "bad_version", "missing_sources", "oversized"} {
		manifestMode.Store(mode)
		_, err := conn.FetchManifest(ctx, srv.URL, secretTok)
		if err == nil {
			t.Errorf("FetchManifest(%s) succeeded, want error", mode)
			continue
		}
		if strings.Contains(err.Error(), secretTok) {
			t.Errorf("FetchManifest(%s) leaked secret token: %v", mode, err)
		}
	}
	manifestMode.Store("ok")

	// 3. PollSourceFeed uses strictly baseURL + /feeds/<token>/<platform>/<slug>.json?limit=<limit>,
	// ignores manifest cross-origin JSONURL, tags SourceKind, and falls back Platform to manifest platform.
	posts, nextState, notModified, err := conn.PollSourceFeed(
		ctx, srv.URL, secretTok, "linkedin", "comments", "mentions", 50, FeedbackSyncState{},
	)
	if err != nil {
		t.Fatalf("PollSourceFeed 1 failed: %v", err)
	}
	if notModified {
		t.Fatal("PollSourceFeed 1 notModified = true, want false")
	}
	if gotRequestPath != "/feeds/"+secretTok+"/linkedin/comments.json" || gotRequestQuery != "limit=50" {
		t.Errorf("request URL = %s?%s, want /feeds/%s/linkedin/comments.json?limit=50", gotRequestPath, gotRequestQuery, secretTok)
	}
	if nextState.ETag != `"src-etag-1"` || nextState.LastModified != "Wed, 09 Dec 2026 12:00:00 GMT" {
		t.Errorf("nextState = %+v, want ETag and LastModified saved", nextState)
	}
	if len(posts) != 3 {
		t.Fatalf("len(posts) = %d, want 3", len(posts))
	}

	// Item 0 has no _feedback -> falls back Platform and Author.Platform to "linkedin", tags SourceKind = "mentions".
	p0 := posts[0]
	if p0.Platform != "linkedin" || p0.Author.Platform != "linkedin" || p0.SourceKind != "mentions" {
		t.Errorf("p0 platform/author/kind = (%q, %q, %q), want (linkedin, linkedin, mentions)",
			p0.Platform, p0.Author.Platform, p0.SourceKind)
	}
	if p0.RemoteID != "li-item-1" || len(p0.OutboundURLs) != 1 || p0.OutboundURLs[0].URL != "https://essay.example/engineering" {
		t.Errorf("p0 normalized fields unexpected: %+v", p0)
	}

	// Item 1 has explicit _feedback.platform = "x" -> preserves "x" and still tags SourceKind = "mentions".
	p1 := posts[1]
	if p1.Platform != "x" || p1.Author.Platform != "x" || p1.SourceKind != "mentions" || p1.Author.Handle != "alice" {
		t.Errorf("p1 = %+v", p1)
	}

	// Item 2 has _feedback with empty platform -> falls back Platform and Author.Platform to "linkedin".
	p2 := posts[2]
	if p2.Platform != "linkedin" || p2.Author.Platform != "linkedin" || p2.SourceKind != "mentions" || p2.Author.Handle != "pat" {
		t.Errorf("p2 = %+v", p2)
	}

	// 4. Conditional GET -> 304 Not Modified.
	feedMode.Store("304")
	posts304, state304, notMod304, err := conn.PollSourceFeed(
		ctx, srv.URL, secretTok, "linkedin", "comments", "mentions", 100, nextState,
	)
	if err != nil {
		t.Fatalf("PollSourceFeed 304 failed: %v", err)
	}
	if !notMod304 || len(posts304) != 0 {
		t.Fatalf("PollSourceFeed 304 = (%d posts, notModified=%v), want (0, true)", len(posts304), notMod304)
	}
	if state304.ETag != nextState.ETag || state304.LastModified != nextState.LastModified {
		t.Errorf("state304 = %+v, want ETag/LastModified preserved", state304)
	}

	// 5. PollSourceFeed error modes & 8 MiB limit never leak token (both long and short token).
	for _, tok := range []string{secretTok, shortTok} {
		for _, mode := range []string{"404", "500", "oversized"} {
			feedMode.Store(mode)
			_, _, _, err := conn.PollSourceFeed(ctx, srv.URL, tok, "linkedin", "comments", "mentions", 100, FeedbackSyncState{})
			if err == nil {
				t.Errorf("PollSourceFeed(%s, %s) succeeded, want error", tok, mode)
				continue
			}
			if strings.Contains(err.Error(), tok) {
				t.Errorf("PollSourceFeed(%s, %s) leaked token: %v", tok, mode, err)
			}
		}
	}

	// 6. Unreachable host error redacts token on both FetchManifest and PollSourceFeed.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	if _, err := conn.FetchManifest(ctx, closedURL, secretTok); err == nil {
		t.Fatal("FetchManifest unreachable succeeded, want error")
	} else if strings.Contains(err.Error(), secretTok) {
		t.Fatalf("FetchManifest unreachable leaked token: %v", err)
	}
	if _, _, _, err := conn.PollSourceFeed(ctx, closedURL, secretTok, "x", "following", "following", 100, FeedbackSyncState{}); err == nil {
		t.Fatal("PollSourceFeed unreachable succeeded, want error")
	} else if strings.Contains(err.Error(), secretTok) {
		t.Fatalf("PollSourceFeed unreachable leaked token: %v", err)
	}

	// VerifyPollSourceFeed also exercises PollTimeline through SocialConnector cleanly.
	feedMode.Store("ok")
	credsBytes, _ := json.Marshal(FeedbackCredentials{BaseURL: srv.URL, FeedToken: secretTok})
	var persistedCreds []byte
	page, err := conn.PollTimeline(ctx, SourceConfig{
		Platform:    "feedback",
		Credentials: credsBytes,
		OnCredentialsUpdated: func(_ context.Context, raw []byte) error {
			persistedCreds = append([]byte(nil), raw...)
			return nil
		},
	}, "", nil)
	if err != nil {
		t.Fatalf("PollTimeline failed: %v", err)
	}
	if len(page.Posts) == 0 {
		t.Fatalf("PollTimeline returned 0 posts")
	}
	var updated FeedbackCredentials
	if err := json.Unmarshal(persistedCreds, &updated); err != nil {
		t.Fatalf("unmarshal persisted creds: %v", err)
	}
	if updated.SourceETags["linkedin/comments"].ETag != `"src-etag-1"` {
		t.Errorf("persisted SourceETags = %+v", updated.SourceETags)
	}
}
