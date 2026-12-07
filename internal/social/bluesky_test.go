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

func marshalCreds(t *testing.T, creds BlueskyCredentials) []byte {
	t.Helper()
	b, err := json.Marshal(creds)
	if err != nil {
		t.Fatalf("marshal creds: %v", err)
	}
	return b
}

func TestBlueskyResolveIdentity_PLCAndCustomPDS(t *testing.T) {
	plcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/did:plc:alice123" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":          "did:plc:alice123",
			"alsoKnownAs": []string{"at://alice.example.com"},
			"service": []map[string]any{
				{
					"id":              "#atproto_pds",
					"type":            "AtprotoPersonalDataServer",
					"serviceEndpoint": "https://custom-pds.example/",
				},
			},
		})
	}))
	defer plcSrv.Close()

	idSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xrpc/com.atproto.identity.resolveHandle" {
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("handle"); got != "alice.example.com" {
			t.Fatalf("resolveHandle got handle=%q, want alice.example.com", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"did": "did:plc:alice123"})
	}))
	defer idSrv.Close()

	c := NewBlueskyConnector(BlueskyOptions{
		IdentityURL:     idSrv.URL,
		PLCDirectoryURL: plcSrv.URL,
		DefaultPDSURL:   "https://bsky.social",
	})

	did, pdsURL, handle, err := c.ResolveIdentity(context.Background(), " @Alice.Example.Com ")
	if err != nil {
		t.Fatalf("ResolveIdentity failed: %v", err)
	}
	if did != "did:plc:alice123" {
		t.Errorf("did = %q, want did:plc:alice123", did)
	}
	if pdsURL != "https://custom-pds.example" {
		t.Errorf("pdsURL = %q, want https://custom-pds.example", pdsURL)
	}
	if handle != "alice.example.com" {
		t.Errorf("handle = %q, want alice.example.com", handle)
	}
}

func TestBlueskyResolveIdentity_WellKnownAndDefaultPDSFallback(t *testing.T) {
	plcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "did:plc:domain789",
			"service": []map[string]any{},
		})
	}))
	defer plcSrv.Close()

	idSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer idSrv.Close()

	wellKnownSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/atproto-did" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("did:plc:domain789\n"))
	}))
	defer wellKnownSrv.Close()

	host := strings.TrimPrefix(wellKnownSrv.URL, "http://")
	c := NewBlueskyConnector(BlueskyOptions{
		IdentityURL:     idSrv.URL,
		PLCDirectoryURL: plcSrv.URL,
		DefaultPDSURL:   "https://bsky.social",
		DIDWebScheme:    "http",
	})

	did, pdsURL, handle, err := c.ResolveIdentity(context.Background(), host)
	if err != nil {
		t.Fatalf("ResolveIdentity well-known failed: %v", err)
	}
	if did != "did:plc:domain789" {
		t.Errorf("did = %q, want did:plc:domain789", did)
	}
	if pdsURL != "https://bsky.social" {
		t.Errorf("pdsURL = %q, want https://bsky.social", pdsURL)
	}
	if handle != strings.ToLower(host) {
		t.Errorf("handle = %q, want %q", handle, strings.ToLower(host))
	}
}

func TestBlueskyResolveIdentity_DIDWebAndDirectDID(t *testing.T) {
	didWebSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/did.json" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":          "did:web:bob.example",
			"alsoKnownAs": []string{"at://Bob.Example"},
			"service": []map[string]any{
				{
					"id":              "#atproto_pds",
					"type":            "AtprotoPersonalDataServer",
					"serviceEndpoint": "https://bob-pds.example/",
				},
			},
		})
	}))
	defer didWebSrv.Close()

	c := NewBlueskyConnector(BlueskyOptions{
		DIDWebBaseURL: didWebSrv.URL,
		DefaultPDSURL: "https://bsky.social",
	})

	did, pdsURL, handle, err := c.ResolveIdentity(context.Background(), "did:web:bob.example")
	if err != nil {
		t.Fatalf("ResolveIdentity did:web failed: %v", err)
	}
	if did != "did:web:bob.example" {
		t.Errorf("did = %q, want did:web:bob.example", did)
	}
	if pdsURL != "https://bob-pds.example" {
		t.Errorf("pdsURL = %q, want https://bob-pds.example", pdsURL)
	}
	if handle != "bob.example" {
		t.Errorf("handle = %q, want bob.example", handle)
	}

	// Also verify did:web via DIDWebScheme without DIDWebBaseURL (percent-encoded port).
	hostPort := strings.ReplaceAll(strings.TrimPrefix(didWebSrv.URL, "http://"), ":", "%3A")
	cScheme := NewBlueskyConnector(BlueskyOptions{
		DIDWebScheme:  "http",
		DefaultPDSURL: "https://bsky.social",
	})
	did2, pds2, _, err := cScheme.ResolveIdentity(context.Background(), "did:web:"+hostPort)
	if err != nil || did2 != "did:web:"+strings.ToLower(hostPort) || pds2 != "https://bob-pds.example" {
		t.Fatalf("ResolveIdentity did:web scheme failed: did=%q pds=%q err=%v", did2, pds2, err)
	}
}

func TestBlueskySession_CreateRefreshRetryAndRedaction(t *testing.T) {
	const appPass = "super-secret-app-password"
	const initialAccess = "expired-access-jwt-secret"
	const initialRefresh = "valid-refresh-jwt-secret"
	const rotatedAccess = "rotated-access-jwt-secret"
	const rotatedRefresh = "rotated-refresh-jwt-secret"

	var refreshCalls atomic.Int32
	var createCalls atomic.Int32
	var followsCalls atomic.Int32
	var mode atomic.Value
	mode.Store("401_then_refresh")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			createCalls.Add(1)
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad body", http.StatusBadRequest)
				return
			}
			if body["password"] != appPass {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "AuthenticationRequired", "message": "Invalid identifier or password"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"did":        "did:plc:me",
				"handle":     "Me.Bsky.Social",
				"accessJwt":  "recreated-access-jwt",
				"refreshJwt": "recreated-refresh-jwt",
			})
		case "/xrpc/com.atproto.server.refreshSession":
			refreshCalls.Add(1)
			if mode.Load().(string) == "refresh_fails_fallback_create" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "ExpiredToken", "message": "Refresh expired"})
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+initialRefresh {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"did":        "did:plc:me",
				"handle":     "me.bsky.social",
				"accessJwt":  rotatedAccess,
				"refreshJwt": rotatedRefresh,
			})
		case "/xrpc/app.bsky.graph.getFollows":
			n := followsCalls.Add(1)
			auth := r.Header.Get("Authorization")
			curMode := mode.Load().(string)
			if curMode == "401_then_refresh" && n == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "ExpiredToken", "message": "Expired"})
				return
			}
			if curMode == "400_expired_then_refresh" && n == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "ExpiredToken", "message": "Token has expired"})
				return
			}
			if curMode == "refresh_fails_fallback_create" && auth != "Bearer recreated-access-jwt" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if curMode != "refresh_fails_fallback_create" && auth != "Bearer "+rotatedAccess {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"follows": []map[string]any{},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewBlueskyConnector(BlueskyOptions{})
	ctx := context.Background()

	// 1. CreateSession succeeds and normalizes handle.
	creds, err := c.CreateSession(ctx, srv.URL, "me.bsky.social", appPass)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if creds.Handle != "me.bsky.social" || creds.DID != "did:plc:me" || creds.PDSURL != srv.URL {
		t.Fatalf("unexpected creds: %+v", creds)
	}

	// 2. CreateSession error redacts password.
	_, err = c.CreateSession(ctx, srv.URL, "me.bsky.social", "wrong-secret-pw-999")
	if err == nil {
		t.Fatal("expected error for wrong password")
	}
	if strings.Contains(err.Error(), "wrong-secret-pw-999") {
		t.Fatalf("error leaked app password: %v", err)
	}

	// 3. RefreshSession error redacts refresh JWT.
	_, err = c.RefreshSession(ctx, srv.URL, "bad-refresh-jwt-secret")
	if err == nil {
		t.Fatal("expected error for bad refresh token")
	}
	if strings.Contains(err.Error(), "bad-refresh-jwt-secret") {
		t.Fatalf("error leaked refresh JWT: %v", err)
	}

	// 4. Auto-retry on 401 + OnCredentialsUpdated callback.
	refreshCalls.Store(0)
	var updatedCreds BlueskyCredentials
	src := SourceConfig{
		SourceID:   1,
		Platform:   "bluesky",
		AccountID:  "did:plc:me",
		Handle:     "me.bsky.social",
		ServiceURL: srv.URL,
		Credentials: marshalCreds(t, BlueskyCredentials{
			Handle:      "me.bsky.social",
			DID:         "did:plc:me",
			PDSURL:      srv.URL,
			AppPassword: appPass,
			AccessJWT:   initialAccess,
			RefreshJWT:  initialRefresh,
		}),
		OnCredentialsUpdated: func(_ context.Context, credsJSON []byte) error {
			return json.Unmarshal(credsJSON, &updatedCreds)
		},
	}
	if _, err := c.SyncFollows(ctx, src); err != nil {
		t.Fatalf("SyncFollows 401 retry failed: %v", err)
	}
	if refreshCalls.Load() != 1 || updatedCreds.AccessJWT != rotatedAccess || updatedCreds.RefreshJWT != rotatedRefresh {
		t.Fatalf("expected 1 refresh with rotated JWTs, calls=%d updated=%+v", refreshCalls.Load(), updatedCreds)
	}

	// 5. Auto-retry on 400 ExpiredToken.
	followsCalls.Store(0)
	refreshCalls.Store(0)
	mode.Store("400_expired_then_refresh")
	if _, err := c.SyncFollows(ctx, src); err != nil {
		t.Fatalf("SyncFollows 400 ExpiredToken retry failed: %v", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected 1 refresh on 400 ExpiredToken, got %d", refreshCalls.Load())
	}

	// 6. Fallback to CreateSession when RefreshSession fails.
	followsCalls.Store(0)
	createCalls.Store(0)
	mode.Store("refresh_fails_fallback_create")
	if _, err := c.SyncFollows(ctx, src); err != nil {
		t.Fatalf("SyncFollows fallback to CreateSession failed: %v", err)
	}
	if createCalls.Load() != 1 || updatedCreds.AccessJWT != "recreated-access-jwt" {
		t.Fatalf("expected CreateSession fallback, calls=%d updated=%+v", createCalls.Load(), updatedCreds)
	}

	// 7. Complete auth failure never leaks any secret token or password.
	badSrc := SourceConfig{
		AccountID:  "did:plc:me",
		ServiceURL: srv.URL,
		Credentials: marshalCreds(t, BlueskyCredentials{
			DID:         "did:plc:me",
			PDSURL:      srv.URL,
			AppPassword: "wrong-password-do-not-leak",
			AccessJWT:   "bad-access-do-not-leak",
			RefreshJWT:  "bad-refresh-do-not-leak",
		}),
	}
	_, err = c.SyncFollows(ctx, badSrc)
	if err == nil {
		t.Fatal("expected error when both refresh and createSession fail")
	}
	for _, secret := range []string{"wrong-password-do-not-leak", "bad-access-do-not-leak", "bad-refresh-do-not-leak"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked secret %q: %v", secret, err)
		}
	}
}

func TestBlueskySyncFollows_PaginationAndDedup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xrpc/app.bsky.graph.getFollows" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("actor") != "did:plc:me" || r.URL.Query().Get("limit") != "100" {
			t.Fatalf("unexpected query: %s", r.URL.RawQuery)
		}
		switch r.URL.Query().Get("cursor") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cursor": "page2",
				"follows": []map[string]any{
					{
						"did":         "did:plc:f1",
						"handle":      "Alice.Bsky.Social",
						"displayName": "Alice",
						"avatar":      "https://cdn.bsky.app/img/avatar/a1.jpg",
					},
					{
						"did":         "did:plc:f2",
						"handle":      "bob.example",
						"displayName": "Bob",
					},
				},
			})
		case "page2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"follows": []map[string]any{
					{
						"did":         "did:plc:f2", // duplicate
						"handle":      "bob.example",
						"displayName": "Bob",
					},
					{
						"did":         "did:plc:f3",
						"handle":      "carol.bsky.social",
						"displayName": "Carol",
					},
				},
			})
		default:
			t.Fatalf("unexpected cursor %q", r.URL.Query().Get("cursor"))
		}
	}))
	defer srv.Close()

	c := NewBlueskyConnector(BlueskyOptions{})
	src := SourceConfig{
		AccountID: "did:plc:me",
		Credentials: marshalCreds(t, BlueskyCredentials{
			DID:       "did:plc:me",
			PDSURL:    srv.URL,
			AccessJWT: "ok",
		}),
	}

	follows, err := c.SyncFollows(context.Background(), src)
	if err != nil {
		t.Fatalf("SyncFollows failed: %v", err)
	}
	if len(follows) != 3 {
		t.Fatalf("len(follows) = %d, want 3: %+v", len(follows), follows)
	}
	if follows[0].Handle != "alice.bsky.social" || follows[0].ProfileURL != "https://bsky.app/profile/alice.bsky.social" || follows[0].Platform != "bluesky" {
		t.Errorf("unexpected follow[0]: %+v", follows[0])
	}
	if follows[0].AvatarURL != "https://cdn.bsky.app/img/avatar/a1.jpg" {
		t.Errorf("avatar not preserved: %+v", follows[0])
	}
	if follows[2].RemoteID != "did:plc:f3" {
		t.Errorf("unexpected follow[2]: %+v", follows[2])
	}
}

func TestBlueskyPollTimeline_PaginationSinceAndWatermark(t *testing.T) {
	var pageCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xrpc/app.bsky.feed.getTimeline" {
			http.NotFound(w, r)
			return
		}
		pageCalls.Add(1)
		switch r.URL.Query().Get("cursor") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cursor": "cur-p2",
				"feed": []map[string]any{
					{
						"post": map[string]any{
							"uri":       "at://did:plc:a/app.bsky.feed.post/p1",
							"indexedAt": "2026-12-07T01:55:00Z",
							"author":    map[string]any{"did": "did:plc:a", "handle": "a.bsky.social"},
							"record":    map[string]any{"text": "Old post reposted recently", "createdAt": "2026-12-06T12:00:00Z"},
						},
						"reason": map[string]any{
							"$type":     "app.bsky.feed.defs#reasonRepost",
							"indexedAt": "2026-12-07T01:59:00Z",
							"by":        map[string]any{"did": "did:plc:r1", "handle": "rep1.bsky.social"},
						},
					},
				},
			})
		case "cur-p2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cursor": "cur-p3",
				"feed": []map[string]any{
					{
						"post": map[string]any{
							"uri":       "at://did:plc:b/app.bsky.feed.post/p2",
							"indexedAt": "2026-12-07T01:50:00Z",
							"author":    map[string]any{"did": "did:plc:b", "handle": "b.bsky.social"},
							"record":    map[string]any{"text": "After since", "createdAt": "2026-12-07T01:50:00Z"},
						},
					},
					{
						"post": map[string]any{
							"uri":       "at://did:plc:c/app.bsky.feed.post/p3",
							"indexedAt": "2026-12-07T01:00:00Z",
							"author":    map[string]any{"did": "did:plc:c", "handle": "c.bsky.social"},
							"record":    map[string]any{"text": "At since boundary", "createdAt": "2026-12-07T01:00:00Z"},
						},
					},
				},
			})
		default:
			t.Fatalf("unexpected page 3 request with cursor %q", r.URL.Query().Get("cursor"))
		}
	}))
	defer srv.Close()

	c := NewBlueskyConnector(BlueskyOptions{})
	since := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	src := SourceConfig{
		Credentials: marshalCreds(t, BlueskyCredentials{DID: "did:plc:me", PDSURL: srv.URL, AccessJWT: "ok"}),
	}

	page, err := c.PollTimeline(context.Background(), src, "", &since)
	if err != nil {
		t.Fatalf("PollTimeline failed: %v", err)
	}
	if pageCalls.Load() != 2 {
		t.Fatalf("expected 2 pages fetched, got %d", pageCalls.Load())
	}
	if len(page.Posts) != 2 {
		t.Fatalf("len(Posts) = %d, want 2: %+v", len(page.Posts), page.Posts)
	}
	if page.NextCursor != "cur-p3" {
		t.Errorf("NextCursor = %q, want cur-p3", page.NextCursor)
	}
	wantNewest := time.Date(2026, 12, 7, 1, 59, 0, 0, time.UTC)
	if page.NewestAt == nil || !page.NewestAt.Equal(wantNewest) {
		t.Errorf("NewestAt = %v, want %v", page.NewestAt, wantNewest)
	}
}

func TestBlueskyPollTimeline_RepostCollapsingAndReplies(t *testing.T) {
	makeRepost := func(repHandle string, idx string) map[string]any {
		return map[string]any{
			"post": map[string]any{
				"uri":         "at://did:plc:orig/app.bsky.feed.post/xyz",
				"indexedAt":   "2026-12-07T01:00:00Z",
				"likeCount":   42,
				"repostCount": 9,
				"replyCount":  4,
				"quoteCount":  3,
				"author":      map[string]any{"did": "did:plc:orig", "handle": "Orig.Bsky.Social", "displayName": "Orig"},
				"record":      map[string]any{"text": "Original post", "createdAt": "2026-12-07T01:00:00Z"},
			},
			"reason": map[string]any{
				"$type":     "app.bsky.feed.defs#reasonRepost",
				"indexedAt": idx,
				"by":        map[string]any{"did": "did:plc:" + repHandle, "handle": repHandle},
			},
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("cursor") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cursor": "p2",
				"feed": []map[string]any{
					makeRepost("Rep1.Bsky.Social", "2026-12-07T01:55:00Z"),
					makeRepost("rep2.bsky.social", "2026-12-07T01:54:00Z"),
					makeRepost("rep1.bsky.social", "2026-12-07T01:53:00Z"), // duplicate reposter
					{
						"post": map[string]any{
							"uri":       "at://did:plc:reply1/app.bsky.feed.post/r1",
							"indexedAt": "2026-12-07T01:52:00Z",
							"author":    map[string]any{"did": "did:plc:reply1", "handle": "replier.example"},
							"record": map[string]any{
								"text":      "This is a reply",
								"createdAt": "2026-12-07T01:52:00Z",
								"reply": map[string]any{
									"root":   map[string]any{"uri": "at://did:plc:root/app.bsky.feed.post/root1"},
									"parent": map[string]any{"uri": "at://did:plc:root/app.bsky.feed.post/root1"},
								},
							},
						},
					},
				},
			})
		case "p2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"feed": []map[string]any{
					makeRepost("rep3.bsky.social", "2026-12-07T01:50:00Z"),
					makeRepost("rep4.bsky.social", "2026-12-07T01:49:00Z"),
					makeRepost("rep5.bsky.social", "2026-12-07T01:48:00Z"),
				},
			})
		}
	}))
	defer srv.Close()

	c := NewBlueskyConnector(BlueskyOptions{})
	src := SourceConfig{
		Credentials: marshalCreds(t, BlueskyCredentials{DID: "did:plc:me", PDSURL: srv.URL, AccessJWT: "ok"}),
	}

	page, err := c.PollTimeline(context.Background(), src, "", nil)
	if err != nil {
		t.Fatalf("PollTimeline failed: %v", err)
	}
	if len(page.Posts) != 2 {
		t.Fatalf("len(Posts) = %d, want 2 (1 collapsed repost + 1 reply): %+v", len(page.Posts), page.Posts)
	}
	orig := page.Posts[0]
	if orig.RemoteID != "at://did:plc:orig/app.bsky.feed.post/xyz" {
		t.Errorf("orig.RemoteID = %q", orig.RemoteID)
	}
	if orig.PostURL != "https://bsky.app/profile/orig.bsky.social/post/xyz" {
		t.Errorf("orig.PostURL = %q", orig.PostURL)
	}
	if orig.LikeCount != 42 || orig.RepostCount != 9 || orig.ReplyCount != 4 || orig.QuoteCount != 3 {
		t.Errorf("unexpected counts: %+v", orig)
	}
	wantReposters := []string{"rep1.bsky.social", "rep2.bsky.social", "rep3.bsky.social", "rep4.bsky.social", "rep5.bsky.social"}
	if len(orig.RepostedBy) != len(wantReposters) {
		t.Fatalf("RepostedBy = %v, want %v", orig.RepostedBy, wantReposters)
	}
	for i, w := range wantReposters {
		if orig.RepostedBy[i] != w {
			t.Errorf("RepostedBy[%d] = %q, want %q", i, orig.RepostedBy[i], w)
		}
	}

	rep := page.Posts[1]
	if !rep.IsReply || rep.ReplyRootRemoteID != "at://did:plc:root/app.bsky.feed.post/root1" {
		t.Errorf("unexpected reply metadata: isReply=%v root=%q", rep.IsReply, rep.ReplyRootRemoteID)
	}
}

func TestBlueskyPollTimeline_OutboundLinksAllFourShapesAndFiltering(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"feed": []map[string]any{
				// Post 1: external#view + facet duplicate + filtered self/bad URLs
				{
					"post": map[string]any{
						"uri":       "at://did:plc:u1/app.bsky.feed.post/1",
						"indexedAt": "2026-12-07T01:55:00Z",
						"author":    map[string]any{"did": "did:plc:u1", "handle": "u1.example", "avatar": "https://cdn.bsky.app/img/avatar/u1.png"},
						"record": map[string]any{
							"text":      "Check out https://news.example/story and https://facet-only.example/deep",
							"createdAt": "2026-12-07T01:55:00Z",
							"facets": []map[string]any{
								{
									"features": []map[string]any{
										{"$type": "app.bsky.richtext.facet#link", "uri": "https://news.example/story"},
										{"$type": "app.bsky.richtext.facet#link", "uri": "https://facet-only.example/deep"},
										{"$type": "app.bsky.richtext.facet#link", "uri": "https://bsky.app/profile/other"},
										{"$type": "app.bsky.richtext.facet#link", "uri": "https://sub.bsky.app/thing"},
										{"$type": "app.bsky.richtext.facet#link", "uri": "https://cdn.bsky.app/img/foo.png"},
										{"$type": "app.bsky.richtext.facet#link", "uri": "https://bsky.social/about"},
										{"$type": "app.bsky.richtext.facet#link", "uri": "ftp://files.example/archive.tar"},
										{"$type": "app.bsky.richtext.facet#link", "uri": "javascript:alert(1)"},
									},
								},
							},
						},
						"embed": map[string]any{
							"$type": "app.bsky.embed.external#view",
							"external": map[string]any{
								"uri":         "https://news.example/story",
								"title":       "Story Title",
								"description": "Story Desc",
								"thumb":       "https://cdn.bsky.app/img/feed_thumbnail/thumb1.jpg",
							},
						},
					},
				},
				// Post 2: recordWithMedia#view (media external + quoted viewRecord with quoted link)
				{
					"post": map[string]any{
						"uri":       "at://did:plc:u2/app.bsky.feed.post/2",
						"indexedAt": "2026-12-07T01:54:00Z",
						"author":    map[string]any{"did": "did:plc:u2", "handle": "u2.example"},
						"record": map[string]any{
							"text":      "Adding a quote and a media card",
							"createdAt": "2026-12-07T01:54:00Z",
						},
						"embed": map[string]any{
							"$type": "app.bsky.embed.recordWithMedia#view",
							"media": map[string]any{
								"$type": "app.bsky.embed.external#view",
								"external": map[string]any{
									"uri":         "https://media.example/report",
									"title":       "Media Report",
									"description": "Report Desc",
									"thumb":       "https://cdn.bsky.app/img/feed_thumbnail/thumb2.jpg",
								},
							},
							"record": map[string]any{
								"record": map[string]any{
									"$type":  "app.bsky.embed.record#viewRecord",
									"uri":    "at://did:plc:q1/app.bsky.feed.post/qpost1",
									"author": map[string]any{"did": "did:plc:q1", "handle": "QuotedAuthor.Example"},
									"value": map[string]any{
										"text": "Original quoted commentary",
										"facets": []map[string]any{
											{"features": []map[string]any{{"$type": "app.bsky.richtext.facet#link", "uri": "https://quoted-facet.example/item"}}},
										},
									},
									"embeds": []map[string]any{
										{
											"$type": "app.bsky.embed.external#view",
											"external": map[string]any{
												"uri":   "https://quoted-card.example/article",
												"title": "Quoted Card",
											},
										},
									},
								},
							},
						},
					},
				},
				// Post 3: embed.record#view + main facet overlaps quoted link (IsQuoteLink false wins)
				{
					"post": map[string]any{
						"uri":       "at://did:plc:u3/app.bsky.feed.post/3",
						"indexedAt": "2026-12-07T01:53:00Z",
						"author":    map[string]any{"did": "did:plc:u3", "handle": "u3.example"},
						"record": map[string]any{
							"text":      "See https://shared.example/post",
							"createdAt": "2026-12-07T01:53:00Z",
							"facets": []map[string]any{
								{"features": []map[string]any{{"$type": "app.bsky.richtext.facet#link", "uri": "https://shared.example/post"}}},
							},
						},
						"embed": map[string]any{
							"$type": "app.bsky.embed.record#view",
							"record": map[string]any{
								"$type":  "app.bsky.embed.record#viewRecord",
								"uri":    "at://did:plc:q2/app.bsky.feed.post/qpost2",
								"author": map[string]any{"did": "did:plc:q2", "handle": "q2.example"},
								"value":  map[string]any{"text": "Quoted text 2"},
								"embeds": []map[string]any{
									{
										"$type": "app.bsky.embed.external#view",
										"external": map[string]any{
											"uri":   "https://shared.example/post",
											"title": "Shared Card Title",
										},
									},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	c := NewBlueskyConnector(BlueskyOptions{})
	src := SourceConfig{
		Credentials: marshalCreds(t, BlueskyCredentials{DID: "did:plc:me", PDSURL: srv.URL, AccessJWT: "ok"}),
	}

	page, err := c.PollTimeline(context.Background(), src, "", nil)
	if err != nil {
		t.Fatalf("PollTimeline failed: %v", err)
	}
	if len(page.Posts) != 3 {
		t.Fatalf("len(Posts) = %d, want 3", len(page.Posts))
	}

	// Verify Post 1
	p1 := page.Posts[0]
	if p1.Author.AvatarURL != "https://cdn.bsky.app/img/avatar/u1.png" {
		t.Errorf("AvatarURL stripped unexpectedly: %q", p1.Author.AvatarURL)
	}
	if len(p1.OutboundURLs) != 2 {
		t.Fatalf("p1 OutboundURLs = %+v, want 2 items", p1.OutboundURLs)
	}
	if p1.OutboundURLs[0].URL != "https://news.example/story" || p1.OutboundURLs[0].Title != "Story Title" ||
		p1.OutboundURLs[0].ImageURL != "https://cdn.bsky.app/img/feed_thumbnail/thumb1.jpg" || p1.OutboundURLs[0].IsQuoteLink {
		t.Errorf("unexpected p1.OutboundURLs[0]: %+v", p1.OutboundURLs[0])
	}
	if p1.OutboundURLs[1].URL != "https://facet-only.example/deep" || p1.OutboundURLs[1].IsQuoteLink {
		t.Errorf("unexpected p1.OutboundURLs[1]: %+v", p1.OutboundURLs[1])
	}

	// Verify Post 2
	p2 := page.Posts[1]
	if p2.QuotedText != "Original quoted commentary" || p2.QuotedAuthorHandle != "quotedauthor.example" ||
		p2.QuotedURL != "https://bsky.app/profile/quotedauthor.example/post/qpost1" {
		t.Errorf("unexpected quote metadata on p2: %+v", p2)
	}
	if len(p2.OutboundURLs) != 3 {
		t.Fatalf("p2 OutboundURLs = %+v, want 3 items", p2.OutboundURLs)
	}
	if p2.OutboundURLs[0].URL != "https://media.example/report" || p2.OutboundURLs[0].IsQuoteLink {
		t.Errorf("unexpected p2.OutboundURLs[0]: %+v", p2.OutboundURLs[0])
	}
	if p2.OutboundURLs[1].URL != "https://quoted-card.example/article" || !p2.OutboundURLs[1].IsQuoteLink || p2.OutboundURLs[1].Title != "Quoted Card" {
		t.Errorf("unexpected p2.OutboundURLs[1]: %+v", p2.OutboundURLs[1])
	}
	if p2.OutboundURLs[2].URL != "https://quoted-facet.example/item" || !p2.OutboundURLs[2].IsQuoteLink {
		t.Errorf("unexpected p2.OutboundURLs[2]: %+v", p2.OutboundURLs[2])
	}

	// Verify Post 3: deduplicated shared URL merges metadata and keeps IsQuoteLink=false
	p3 := page.Posts[2]
	if len(p3.OutboundURLs) != 1 {
		t.Fatalf("p3 OutboundURLs = %+v, want 1", p3.OutboundURLs)
	}
	if p3.OutboundURLs[0].URL != "https://shared.example/post" || p3.OutboundURLs[0].IsQuoteLink || p3.OutboundURLs[0].Title != "Shared Card Title" {
		t.Errorf("unexpected p3.OutboundURLs[0]: %+v", p3.OutboundURLs[0])
	}
}

func TestBlueskySearchBacklinks(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.server.refreshSession":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"did":        "did:plc:me",
				"handle":     "me.bsky.social",
				"accessJwt":  "new-access",
				"refreshJwt": "new-refresh",
			})
		case "/xrpc/app.bsky.feed.searchPosts":
			if calls.Add(1) == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			q := r.URL.Query()
			if q.Get("q") != "https://example.com/article" || q.Get("url") != "https://example.com/article" || q.Get("sort") != "top" {
				t.Fatalf("unexpected query params: %s", r.URL.RawQuery)
			}
			if q.Get("limit") != "25" && q.Get("limit") != "100" {
				t.Fatalf("unexpected limit: %q", q.Get("limit"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hitsTotal": 47,
				"cursor":    "next-25",
				"posts": []map[string]any{
					{
						"uri":         "at://did:plc:s1/app.bsky.feed.post/s1",
						"indexedAt":   "2026-12-07T01:40:00Z",
						"likeCount":   15,
						"repostCount": 2,
						"replyCount":  1,
						"quoteCount":  1,
						"author":      map[string]any{"did": "did:plc:s1", "handle": "searcher.example", "displayName": "Searcher"},
						"record":      map[string]any{"text": "Great piece", "createdAt": "2026-12-07T01:40:00Z"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewBlueskyConnector(BlueskyOptions{})
	var persisted bool
	src := SourceConfig{
		Credentials: marshalCreds(t, BlueskyCredentials{
			DID:        "did:plc:me",
			PDSURL:     srv.URL,
			AccessJWT:  "stale",
			RefreshJWT: "refresh-1",
		}),
		OnCredentialsUpdated: func(_ context.Context, _ []byte) error {
			persisted = true
			return nil
		},
	}

	res, err := c.SearchBacklinks(context.Background(), src, "https://example.com/article", 0)
	if err != nil {
		t.Fatalf("SearchBacklinks failed: %v", err)
	}
	if !persisted {
		t.Error("expected OnCredentialsUpdated to be called")
	}
	if res.HitsTotal != 47 || res.Cursor != "next-25" || len(res.Posts) != 1 {
		t.Fatalf("unexpected BacklinkResult: %+v", res)
	}
	if res.Posts[0].PostURL != "https://bsky.app/profile/searcher.example/post/s1" || res.Posts[0].LikeCount != 15 {
		t.Errorf("unexpected post[0]: %+v", res.Posts[0])
	}

	// Verify limit > 100 is capped at 100.
	res2, err := c.SearchBacklinks(context.Background(), src, "https://example.com/article", 500)
	if err != nil {
		t.Fatalf("SearchBacklinks limit cap failed: %v", err)
	}
	if len(res2.Posts) != 1 {
		t.Fatalf("unexpected res2: %+v", res2)
	}
}
