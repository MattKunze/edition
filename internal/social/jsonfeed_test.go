package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestJSONFeedIdentityAndCapabilities(t *testing.T) {
	c := NewJSONFeedConnector(JSONFeedOptions{})
	var _ SocialConnector = c

	if c.Platform() != "jsonfeed" {
		t.Fatalf("Platform() = %q, want jsonfeed", c.Platform())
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

func TestRedactFeedURL(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "feedback all json path token",
			in:   "https://feedback.example/feeds/secret-token-123/all.json",
			want: "https://feedback.example/feeds/***/all.json",
		},
		{
			name: "feedback nested platform path and query token",
			in:   "https://feedback.example/prefix/feeds/tok-abc-999/x/following.json?token=qsecret&limit=50",
			want: "https://feedback.example/prefix/feeds/***/x/following.json?limit=50",
		},
		{
			name: "query token only",
			in:   "https://blog.example/feed.json?token=mysecret",
			want: "https://blog.example/feed.json",
		},
		{
			name: "case insensitive query token",
			in:   "https://blog.example/feed.json?Token=mysecret&view=full",
			want: "https://blog.example/feed.json?view=full",
		},
		{
			name: "public feeds single segment preserved",
			in:   "https://blog.example/feeds/main.json",
			want: "https://blog.example/feeds/main.json",
		},
		{
			name: "userinfo password redacted",
			in:   "https://user:secretpass@blog.example/feed.json",
			want: "https://blog.example/feed.json",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactFeedURL(tc.in)
			if got != tc.want {
				t.Errorf("RedactFeedURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
			for _, secret := range []string{"secret-token-123", "tok-abc-999", "qsecret", "mysecret", "secretpass"} {
				if strings.Contains(got, secret) {
					t.Errorf("RedactFeedURL(%q) leaked secret %q: %q", tc.in, secret, got)
				}
			}
		})
	}
}

func TestJSONFeedValidateFeed(t *testing.T) {
	const secretTok = "super-secret-feed-token-xyz"

	var mode atomic.Value
	mode.Store("valid")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load().(string) {
		case "valid":
			w.Header().Set("Content-Type", "application/feed+json")
			_, _ = w.Write([]byte(`{
				"version": "https://jsonfeed.org/version/1.1",
				"title": "  Feedback All Platforms  ",
				"items": []
			}`))
		case "blank_title":
			_, _ = w.Write([]byte(`{
				"version": "https://jsonfeed.org/version/1.1",
				"title": "   ",
				"items": []
			}`))
		case "v1":
			_, _ = w.Write([]byte(`{
				"version": "https://jsonfeed.org/version/1",
				"title": "Legacy JSON Feed 1.0",
				"items": []
			}`))
		case "status_404":
			http.NotFound(w, r)
		case "bad_json":
			_, _ = w.Write([]byte(`{not json`))
		case "bad_version":
			_, _ = w.Write([]byte(`{"version": "https://example.com/v1", "title": "Bad", "items": []}`))
		case "missing_items":
			_, _ = w.Write([]byte(`{"version": "https://jsonfeed.org/version/1.1", "title": "No Items"}`))
		case "null_items":
			_, _ = w.Write([]byte(`{"version": "https://jsonfeed.org/version/1.1", "title": "Null Items", "items": null}`))
		case "oversized":
			w.Header().Set("Content-Type", "application/feed+json")
			_, _ = w.Write([]byte(`{"version":"https://jsonfeed.org/version/1.1","title":"Huge","items":[],"pad":"`))
			chunk := strings.Repeat("a", 64*1024)
			for i := 0; i < 130; i++ {
				_, _ = w.Write([]byte(chunk))
			}
			_, _ = w.Write([]byte(`"}`))
		}
	}))
	defer srv.Close()

	c := NewJSONFeedConnector(JSONFeedOptions{HTTPClient: srv.Client()})
	ctx := context.Background()

	// Valid feed returns trimmed title.
	title, err := c.ValidateFeed(ctx, srv.URL+"/feeds/"+secretTok+"/all.json")
	if err != nil || title != "Feedback All Platforms" {
		t.Fatalf("ValidateFeed valid = (%q, %v), want (\"Feedback All Platforms\", nil)", title, err)
	}

	// Blank title falls back to hostname.
	mode.Store("blank_title")
	title, err = c.ValidateFeed(ctx, srv.URL+"/feeds/"+secretTok+"/all.json")
	if err != nil || title == "" || strings.Contains(title, secretTok) {
		t.Fatalf("ValidateFeed blank_title = (%q, %v), want non-empty hostname fallback", title, err)
	}

	// JSON Feed 1.0 version prefix also accepted.
	mode.Store("v1")
	title, err = c.ValidateFeed(ctx, srv.URL+"/feeds/"+secretTok+"/all.json")
	if err != nil || title != "Legacy JSON Feed 1.0" {
		t.Fatalf("ValidateFeed v1 = (%q, %v)", title, err)
	}

	// Rejected schemes and invalid feeds never leak secret token.
	invalidSchemes := []string{
		"",
		"ftp://example.com/feeds/" + secretTok + "/all.json",
		"javascript:alert('" + secretTok + "')",
		"/relative/feeds/" + secretTok + "/all.json",
	}
	for _, u := range invalidSchemes {
		if _, err := c.ValidateFeed(ctx, u); err == nil {
			t.Errorf("ValidateFeed(%q) succeeded, want error", u)
		} else if strings.Contains(err.Error(), secretTok) {
			t.Errorf("ValidateFeed(%q) error leaked secret token: %v", u, err)
		}
	}

	for _, badMode := range []string{"status_404", "bad_json", "bad_version", "missing_items", "null_items", "oversized"} {
		mode.Store(badMode)
		_, err := c.ValidateFeed(ctx, srv.URL+"/feeds/"+secretTok+"/all.json?token=querysecret99")
		if err == nil {
			t.Errorf("ValidateFeed(%s) succeeded, want error", badMode)
			continue
		}
		if strings.Contains(err.Error(), secretTok) || strings.Contains(err.Error(), "querysecret99") {
			t.Errorf("ValidateFeed(%s) error leaked token: %v", badMode, err)
		}
	}

	// Unreachable server error also redacts token.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()
	_, err = c.ValidateFeed(ctx, closedURL+"/feeds/"+secretTok+"/all.json?token=querysecret99")
	if err == nil {
		t.Fatal("ValidateFeed unreachable succeeded, want error")
	}
	if strings.Contains(err.Error(), secretTok) || strings.Contains(err.Error(), "querysecret99") {
		t.Fatalf("ValidateFeed unreachable leaked token: %v", err)
	}
}

func TestJSONFeedPollTimeline_ConditionalGetAndETagPersistence(t *testing.T) {
	const secretTok = "poll-secret-tok"
	var calls atomic.Int32
	var gotINM, gotIMS string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		gotINM = r.Header.Get("If-None-Match")
		gotIMS = r.Header.Get("If-Modified-Since")
		switch n {
		case 1:
			w.Header().Set("ETag", `"etag-v1"`)
			w.Header().Set("Last-Modified", "Wed, 09 Dec 2026 04:00:00 GMT")
			_, _ = w.Write([]byte(`{
				"version": "https://jsonfeed.org/version/1.1",
				"title": "Feed",
				"items": [{
					"id": "p1",
					"url": "https://x.com/a/status/1",
					"content_text": "First post",
					"date_published": "2026-12-09T04:00:00Z",
					"authors": [{"name": "Alice", "url": "https://x.com/a"}]
				}]
			}`))
		case 2:
			if gotINM != `"etag-v1"` || gotIMS != "Wed, 09 Dec 2026 04:00:00 GMT" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNotModified)
		case 3:
			w.Header().Set("ETag", `"etag-v2"`)
			w.Header().Set("Last-Modified", "Wed, 09 Dec 2026 04:05:00 GMT")
			_, _ = w.Write([]byte(`{
				"version": "https://jsonfeed.org/version/1.1",
				"title": "Feed",
				"items": []
			}`))
		}
	}))
	defer srv.Close()

	c := NewJSONFeedConnector(JSONFeedOptions{HTTPClient: srv.Client()})
	feedURL := srv.URL + "/feeds/" + secretTok + "/all.json"
	creds, _ := json.Marshal(JSONFeedCredentials{FeedURL: feedURL, TreatAsFollowed: true})

	var persisted []byte
	var persistCount int
	src := SourceConfig{
		SourceID:    1,
		Platform:    "jsonfeed",
		Credentials: creds,
		OnCredentialsUpdated: func(_ context.Context, b []byte) error {
			persistCount++
			persisted = append([]byte(nil), b...)
			return nil
		},
	}

	// Poll 1: 200 OK sets ETag & LastModified.
	page1, err := c.PollTimeline(context.Background(), src, "", nil)
	if err != nil {
		t.Fatalf("PollTimeline 1 failed: %v", err)
	}
	if len(page1.Posts) != 1 || persistCount != 1 {
		t.Fatalf("PollTimeline 1 = (%d posts, %d persist), want (1, 1)", len(page1.Posts), persistCount)
	}
	var updatedCreds JSONFeedCredentials
	if err := json.Unmarshal(persisted, &updatedCreds); err != nil {
		t.Fatalf("unmarshal persisted creds: %v", err)
	}
	if updatedCreds.ETag != `"etag-v1"` || updatedCreds.LastModified != "Wed, 09 Dec 2026 04:00:00 GMT" ||
		updatedCreds.FeedURL != feedURL || !updatedCreds.TreatAsFollowed {
		t.Fatalf("persisted creds = %+v", updatedCreds)
	}

	// Poll 2: 304 Not Modified returns empty TimelinePage{}, nil without re-persisting.
	src.Credentials = persisted
	page2, err := c.PollTimeline(context.Background(), src, "", nil)
	if err != nil {
		t.Fatalf("PollTimeline 2 (304) failed: %v", err)
	}
	if len(page2.Posts) != 0 || page2.NewestAt != nil || persistCount != 1 {
		t.Fatalf("PollTimeline 2 = (%+v, persist=%d), want empty page and persist=1", page2, persistCount)
	}

	// Poll 3: 200 OK with new ETag updates credentials again.
	page3, err := c.PollTimeline(context.Background(), src, "", nil)
	if err != nil {
		t.Fatalf("PollTimeline 3 failed: %v", err)
	}
	if len(page3.Posts) != 0 || persistCount != 2 {
		t.Fatalf("PollTimeline 3 = (%d posts, persist=%d), want 0 posts and persist=2", len(page3.Posts), persistCount)
	}
	_ = json.Unmarshal(persisted, &updatedCreds)
	if updatedCreds.ETag != `"etag-v2"` {
		t.Errorf("updated ETag = %q, want \"etag-v2\"", updatedCreds.ETag)
	}
}

func TestJSONFeedPollTimeline_FeedbackGenericSinceAndHTMLFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"version": "https://jsonfeed.org/version/1.1",
			"title": "Combined Social Feed",
			"items": [
				{
					"id": "urn:feedback:x:1001",
					"url": "https://x.com/alice/status/1001",
					"external_url": "https://article.example/deep-dive",
					"title": "Alice: Read this piece",
					"content_text": "Read this piece on concurrency",
					"content_html": "<p>Read this piece on concurrency</p>",
					"date_published": "2026-12-09T04:10:00Z",
					"authors": [{
						"name": "Alice (@alice)",
						"url": "https://x.com/alice",
						"avatar": "https://cdn.example/alice.jpg"
					}],
					"tags": ["x", "repost"],
					"_feedback": {
						"platform": "X",
						"remote_id": "1001",
						"conversation_id": "1001",
						"author_handle": "@Alice",
						"author_name": "Alice",
						"reposted_by_handle": "@Bob",
						"reposted_by_name": "Bob",
						"metrics": {"replies": 2, "reposts": 5, "likes": 19, "quotes": 3},
						"outbound_urls": [
							{
								"raw_url": "https://t.co/short",
								"resolved_url": "https://article.example/deep-dive",
								"title": "Deep Dive",
								"description": "Great read"
							},
							{
								"raw_url": "https://rawonly.example/notes",
								"resolved_url": "",
								"title": "Raw Notes"
							}
						],
						"quoted_post": {
							"remote_id": "900",
							"author_handle": "@Carol",
							"author_name": "Carol",
							"author_url": "https://x.com/carol",
							"body_text": "Quoted perspective here",
							"permalink": "https://x.com/carol/status/900",
							"outbound_urls": [
								{"resolved_url": "https://quoted.example/paper", "title": "Quoted Paper"}
							]
						}
					}
				},
				{
					"id": "urn:feedback:threads:2002",
					"url": "https://www.threads.net/@dana/post/2002",
					"external_url": "https://extra-external.example/post",
					"title": "Dana: Reply title",
					"content_html": "<p>Reply &amp; <strong>notes</strong></p><script>evil()</script>",
					"date_modified": "2026-12-09T04:05:00Z",
					"authors": [{"name": "Dana", "url": "https://www.threads.net/@dana"}],
					"tags": ["threads", "reply"],
					"_feedback": {
						"platform": "threads",
						"remote_id": "2002",
						"conversation_id": "2000",
						"author_handle": "dana",
						"author_name": "Dana",
						"author_url": "https://threads.net/@dana",
						"metrics": {"replies": 1, "likes": 7}
					}
				},
				{
					"id": "generic-item-3",
					"url": "https://blog.example/posts/3",
					"external_url": "https://external.example/linked-essay",
					"title": "Linked Essay Title",
					"content_html": "<p>Generic <em>HTML</em> summary &amp; commentary.</p>",
					"date_published": "2026-12-09T04:00:00Z",
					"authors": [{
						"name": "Simon Willison",
						"url": "https://simonwillison.net/",
						"avatar": "https://simonwillison.net/avatar.png"
					}]
				},
				{
					"id": "generic-same-external-4",
					"url": "https://blog.example/posts/4",
					"external_url": "https://blog.example/posts/4",
					"title": "Self-linked title fallback",
					"date_published": "2026-12-09T04:00:00Z",
					"authors": [{"name": "Standalone Author"}]
				},
				{
					"id": "too-old-5",
					"url": "https://x.com/old/status/5",
					"content_text": "Strictly older than since",
					"date_published": "2026-12-09T03:59:59Z",
					"_feedback": {"platform": "x", "remote_id": "5", "author_handle": "old"}
				}
			]
		}`))
	}))
	defer srv.Close()

	c := NewJSONFeedConnector(JSONFeedOptions{HTTPClient: srv.Client()})
	creds, _ := json.Marshal(JSONFeedCredentials{FeedURL: srv.URL + "/feeds/tok/all.json", TreatAsFollowed: true})
	since := time.Date(2026, 12, 9, 4, 0, 0, 0, time.UTC)

	page, err := c.PollTimeline(context.Background(), SourceConfig{
		Platform:    "jsonfeed",
		Credentials: creds,
	}, "", &since)
	if err != nil {
		t.Fatalf("PollTimeline failed: %v", err)
	}
	if len(page.Posts) != 4 {
		t.Fatalf("len(Posts) = %d, want 4 (strictly older item filtered, equal-to-since kept): %+v", len(page.Posts), page.Posts)
	}
	wantNewest := time.Date(2026, 12, 9, 4, 10, 0, 0, time.UTC)
	if page.NewestAt == nil || !page.NewestAt.Equal(wantNewest) {
		t.Errorf("NewestAt = %v, want %v", page.NewestAt, wantNewest)
	}

	// 1. Feedback X item with _feedback, repost, metrics, quote, and deduplicated external_url.
	p1 := page.Posts[0]
	if p1.Platform != "x" || p1.RemoteID != "1001" || p1.PostURL != "https://x.com/alice/status/1001" {
		t.Errorf("p1 identity = %+v", p1)
	}
	if p1.Author.Platform != "x" || p1.Author.RemoteID != "alice" || p1.Author.Handle != "alice" ||
		p1.Author.DisplayName != "Alice" || p1.Author.AvatarURL != "https://cdn.example/alice.jpg" ||
		p1.Author.ProfileURL != "https://x.com/alice" {
		t.Errorf("p1 author = %+v", p1.Author)
	}
	if p1.Text != "Read this piece on concurrency" || p1.IsReply {
		t.Errorf("p1 text/isReply = (%q, %v)", p1.Text, p1.IsReply)
	}
	if !slices.Equal(p1.RepostedBy, []string{"bob"}) {
		t.Errorf("p1 RepostedBy = %v, want [bob]", p1.RepostedBy)
	}
	if p1.QuotedText != "Quoted perspective here" || p1.QuotedURL != "https://x.com/carol/status/900" || p1.QuotedAuthorHandle != "carol" {
		t.Errorf("p1 quote = (%q, %q, %q)", p1.QuotedText, p1.QuotedURL, p1.QuotedAuthorHandle)
	}
	if p1.LikeCount != 19 || p1.RepostCount != 5 || p1.ReplyCount != 2 || p1.QuoteCount != 3 {
		t.Errorf("p1 counts = (%d,%d,%d,%d)", p1.LikeCount, p1.RepostCount, p1.ReplyCount, p1.QuoteCount)
	}
	if len(p1.OutboundURLs) != 3 {
		t.Fatalf("p1 OutboundURLs = %+v, want 3 (2 main + 1 quoted; external_url deduped)", p1.OutboundURLs)
	}
	if p1.OutboundURLs[0].URL != "https://article.example/deep-dive" || p1.OutboundURLs[0].Title != "Deep Dive" || p1.OutboundURLs[0].Description != "Great read" || p1.OutboundURLs[0].IsQuoteLink {
		t.Errorf("p1 link[0] = %+v", p1.OutboundURLs[0])
	}
	if p1.OutboundURLs[1].URL != "https://rawonly.example/notes" || p1.OutboundURLs[1].IsQuoteLink {
		t.Errorf("p1 link[1] = %+v", p1.OutboundURLs[1])
	}
	if p1.OutboundURLs[2].URL != "https://quoted.example/paper" || !p1.OutboundURLs[2].IsQuoteLink {
		t.Errorf("p1 link[2] = %+v", p1.OutboundURLs[2])
	}

	// 2. Feedback Threads reply item: ContentHTML stripped cleanly, tags:["reply"] -> IsReply=true, ProfileURL prefers _feedback.author_url, ExternalURL added when absent from outbound_urls, DateModified fallback.
	p2 := page.Posts[1]
	if p2.Platform != "threads" || p2.RemoteID != "2002" || !p2.IsReply || p2.ReplyRootRemoteID != "2000" {
		t.Errorf("p2 identity/reply = %+v", p2)
	}
	if p2.Author.ProfileURL != "https://threads.net/@dana" {
		t.Errorf("p2 ProfileURL = %q, want https://threads.net/@dana", p2.Author.ProfileURL)
	}
	if strings.Contains(p2.Text, "evil()") || p2.Text != "Reply & notes" {
		t.Errorf("p2 stripped Text = %q, want \"Reply & notes\"", p2.Text)
	}
	if len(p2.OutboundURLs) != 1 || p2.OutboundURLs[0].URL != "https://extra-external.example/post" {
		t.Errorf("p2 OutboundURLs = %+v", p2.OutboundURLs)
	}
	if !p2.PostedAt.Equal(time.Date(2026, 12, 9, 4, 5, 0, 0, time.UTC)) {
		t.Errorf("p2 PostedAt = %v", p2.PostedAt)
	}

	// 3. Generic JSON Feed 1.1 item (exactly at since boundary).
	p3 := page.Posts[2]
	if p3.Platform != "jsonfeed" || p3.RemoteID != "generic-item-3" || p3.PostURL != "https://blog.example/posts/3" {
		t.Errorf("p3 identity = %+v", p3)
	}
	if p3.Author.Platform != "jsonfeed" || p3.Author.DisplayName != "Simon Willison" ||
		p3.Author.ProfileURL != "https://simonwillison.net/" || p3.Author.AvatarURL != "https://simonwillison.net/avatar.png" ||
		p3.Author.RemoteID == "" || p3.Author.Handle == "" {
		t.Errorf("p3 author = %+v", p3.Author)
	}
	if p3.Text != "Generic HTML summary & commentary." {
		t.Errorf("p3 Text = %q", p3.Text)
	}
	if len(p3.OutboundURLs) != 1 || p3.OutboundURLs[0].URL != "https://external.example/linked-essay" || p3.OutboundURLs[0].Title != "Linked Essay Title" {
		t.Errorf("p3 OutboundURLs = %+v", p3.OutboundURLs)
	}

	// 4. Generic JSON Feed 1.1 with ExternalURL == URL does not duplicate post URL into OutboundURLs, falls back to Title.
	p4 := page.Posts[3]
	if len(p4.OutboundURLs) != 0 {
		t.Errorf("p4 OutboundURLs = %+v, want empty when ExternalURL == URL", p4.OutboundURLs)
	}
	if p4.Text != "Self-linked title fallback" {
		t.Errorf("p4 Text = %q, want title fallback", p4.Text)
	}
}
