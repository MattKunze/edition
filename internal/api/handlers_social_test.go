package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
	"github.com/obra/edition/internal/social"
)

type socialTestEnqueuer struct {
	jobs []string
}

func (e *socialTestEnqueuer) Enqueue(_ context.Context, kind, _ string, _ any) error {
	e.jobs = append(e.jobs, kind)
	return nil
}

type socialTestHarness struct {
	db        *db.DB
	server    *httptest.Server
	bskySrv   *httptest.Server
	socialSvc *service.SocialService
	cookie    *http.Cookie
	bearer    string
}

func newSocialTestHarness(t *testing.T, withSocial bool) *socialTestHarness {
	t.Helper()
	d := db.NewTestDB(t)
	ctx := context.Background()

	var bskyURL string
	bskySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.identity.resolveHandle":
			_ = json.NewEncoder(w).Encode(map[string]string{"did": "did:plc:me"})
		case "/did:plc:me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          "did:plc:me",
				"alsoKnownAs": []string{"at://me.bsky.social"},
				"service": []map[string]any{{
					"id":              "#atproto_pds",
					"type":            "AtprotoPersonalDataServer",
					"serviceEndpoint": bskyURL,
				}},
			})
		case "/xrpc/com.atproto.server.createSession":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"did":        "did:plc:me",
				"handle":     "me.bsky.social",
				"accessJwt":  "tok-1",
				"refreshJwt": "ref-1",
			})
		case "/xrpc/app.bsky.feed.searchPosts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hitsTotal": 42,
				"posts": []map[string]any{{
					"uri":       "at://did:plc:netvoice/app.bsky.feed.post/nv1",
					"indexedAt": "2026-12-07T02:00:00Z",
					"likeCount": 12,
					"author": map[string]any{
						"did":         "did:plc:netvoice",
						"handle":      "netvoice.bsky.social",
						"displayName": "Net Voice",
					},
					"record": map[string]any{
						"text":      "Substantive network voice commentary discovered via backlink search.",
						"createdAt": "2026-12-07T02:00:00Z",
					},
				}},
			})
		case "/feeds/api-secret-tok/all.json":
			w.Header().Set("Content-Type", "application/feed+json")
			_, _ = w.Write([]byte(`{
				"version": "https://jsonfeed.org/version/1.1",
				"title": "Feedback API Test",
				"items": []
			}`))
		case "/feeds/api-fb-tok/sources.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"version": 1,
				"generator": "Feedback",
				"base_url": "https://example.invalid",
				"sources": [
					{"id": 1, "platform": "x", "kind": "following", "title": "X Following", "slug": "following", "stored_item_count": 12},
					{"id": 2, "platform": "linkedin", "kind": "mentions", "title": "LinkedIn Comments", "slug": "comments", "stored_item_count": 3}
				]
			}`))
		case "/feeds/api-fb-err-tok/sources.json":
			http.Error(w, "upstream failure api-fb-err-tok", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(bskySrv.Close)
	bskyURL = bskySrv.URL

	authService := service.NewAuthService(d)
	tokens := service.NewTokenService(d)
	auth, err := api.NewAuthManager("", "", "api-social-test-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	auth = auth.WithAuthStore(authTestStore{auth: authService}).WithTokenVerifier(tokens)

	var socialSvc *service.SocialService
	if withSocial {
		bsky := social.NewBlueskyConnector(social.BlueskyOptions{
			HTTPClient:      bskySrv.Client(),
			IdentityURL:     bskySrv.URL,
			PLCDirectoryURL: bskySrv.URL,
			DefaultPDSURL:   bskySrv.URL,
		})
		jf := social.NewJSONFeedConnector(social.JSONFeedOptions{HTTPClient: bskySrv.Client()})
		fb := social.NewFeedbackConnector(social.JSONFeedOptions{HTTPClient: bskySrv.Client()})
		socialSvc = service.NewSocialService(d, map[string]social.SocialConnector{
			"bluesky":  bsky,
			"jsonfeed": jf,
			"feedback": fb,
		}, &socialTestEnqueuer{}, false)
	}

	stream := service.NewStreamService(d).WithSocial(socialSvc)
	router := api.NewRouter(api.RouterDeps{
		Auth:        auth,
		AuthService: authService,
		Stream:      stream,
		Mutations:   service.NewMutationService(d, nil),
		Feeds:       service.NewFeedService(d, nil, nil, &sqlOPMLCodec{db: d}),
		Topics:      service.NewTopicService(d, nil),
		Tokens:      tokens,
		Social:      socialSvc,
		SPAFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)},
		},
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	client := &http.Client{}
	setupResp, setupPayload := authTestRequest(t, client, http.MethodPost, srv.URL+"/api/auth/setup",
		map[string]string{"username": "jesse", "password": "test-password-123"}, nil, "")
	authTestWantStatus(t, setupResp, setupPayload, http.StatusCreated)
	cookie := authTestSessionCookie(t, setupResp)

	tokResp, tokPayload := authTestRequest(t, client, http.MethodPost, srv.URL+"/api/settings/tokens",
		map[string]string{"name": "cli"}, cookie, "")
	authTestWantStatus(t, tokResp, tokPayload, http.StatusCreated)
	var minted struct {
		Plaintext string `json:"plaintext"`
	}
	authTestDecode(t, tokPayload, &minted)
	if minted.Plaintext == "" {
		t.Fatal("minted token plaintext is empty")
	}
	_ = ctx

	return &socialTestHarness{
		db:        d,
		server:    srv,
		bskySrv:   bskySrv,
		socialSvc: socialSvc,
		cookie:    cookie,
		bearer:    minted.Plaintext,
	}
}

func TestSocialAuthAndPrivilegeSeparation(t *testing.T) {
	h := newSocialTestHarness(t, true)
	client := &http.Client{}

	// Unauthenticated requests must be rejected with 401 on every social endpoint.
	unauthCases := []struct {
		method, path string
	}{
		{http.MethodGet, "/api/social/sources"},
		{http.MethodPost, "/api/social/sources/bluesky"},
		{http.MethodPost, "/api/social/sources/jsonfeed"},
		{http.MethodPost, "/api/social/sources/feedback"},
		{http.MethodPatch, "/api/social/sources/1"},
		{http.MethodDelete, "/api/social/sources/1"},
		{http.MethodPost, "/api/social/sources/1/sync"},
		{http.MethodPost, "/api/social/accounts/1/mute"},
		{http.MethodGet, "/api/stories/article/1/voices"},
		{http.MethodPost, "/api/social/ingest"},
		{http.MethodGet, "/api/stream?scope=social"},
	}
	for _, tc := range unauthCases {
		resp, body := authTestRequest(t, client, tc.method, h.server.URL+tc.path, nil, nil, "")
		authTestWantStatus(t, resp, body, http.StatusUnauthorized)
	}

	// Bearer tokens must be forbidden (403) on RequireSession endpoints.
	sessionOnlyCases := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/social/sources", nil},
		{http.MethodPost, "/api/social/sources/bluesky", map[string]string{"handle": "me.bsky.social", "app_password": "pw"}},
		{http.MethodPost, "/api/social/sources/jsonfeed", map[string]string{"feed_url": "https://example.com/feed.json"}},
		{http.MethodPost, "/api/social/sources/feedback", map[string]string{"url": "https://example.com/feeds/tok/all.opml"}},
		{http.MethodPatch, "/api/social/sources/1", map[string]any{"enabled": false}},
		{http.MethodDelete, "/api/social/sources/1", nil},
		{http.MethodPost, "/api/social/sources/1/sync", nil},
		{http.MethodPost, "/api/social/accounts/1/mute", map[string]any{"muted": true}},
	}
	for _, tc := range sessionOnlyCases {
		resp, body := authTestRequest(t, client, tc.method, h.server.URL+tc.path, tc.body, nil, h.bearer)
		authTestWantStatus(t, resp, body, http.StatusForbidden)
	}

	// Session cookie: initial GET /api/social/sources returns non-nil empty arrays and no-store.
	resp, body := authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/social/sources", nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("GET /api/social/sources Cache-Control = %q, want no-store", cc)
	}
	if !strings.Contains(string(body), `"sources":[]`) || !strings.Contains(string(body), `"muted_accounts":[]`) {
		t.Errorf("GET /api/social/sources body = %s, want non-nil empty slices", body)
	}

	// Session cookie: connect Bluesky -> 201 + no-store.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/bluesky",
		map[string]any{"handle": "me.bsky.social", "app_password": "app-pw"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusCreated)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("POST /api/social/sources/bluesky Cache-Control = %q, want no-store", cc)
	}
	var connectOut struct {
		Source model.SocialSource `json:"source"`
	}
	authTestDecode(t, body, &connectOut)
	if connectOut.Source.ID <= 0 || connectOut.Source.Handle != "me.bsky.social" {
		t.Fatalf("connected source = %+v", connectOut.Source)
	}
	srcID := connectOut.Source.ID

	// Session cookie: PATCH /api/social/sources/{id} -> 200 + no-store.
	resp, body = authTestRequest(t, client, http.MethodPatch, fmt.Sprintf("%s/api/social/sources/%d", h.server.URL, srcID),
		map[string]any{"voice_scope": "follows_only", "include_replies": true}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("PATCH /api/social/sources/{id} Cache-Control = %q, want no-store", cc)
	}
	var patchOut struct {
		Source model.SocialSource `json:"source"`
	}
	authTestDecode(t, body, &patchOut)
	if patchOut.Source.Config.VoiceScope != "follows_only" || !patchOut.Source.Config.IncludeReplies {
		t.Errorf("patched config = %+v", patchOut.Source.Config)
	}

	// Switch back to follows_and_network for voices test later.
	resp, body = authTestRequest(t, client, http.MethodPatch, fmt.Sprintf("%s/api/social/sources/%d", h.server.URL, srcID),
		map[string]any{"voice_scope": "follows_and_network"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)

	// Session cookie: POST /api/social/sources/{id}/sync -> 202 {"status":"queued"} + no-store.
	resp, body = authTestRequest(t, client, http.MethodPost, fmt.Sprintf("%s/api/social/sources/%d/sync", h.server.URL, srcID),
		nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusAccepted)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("POST /api/social/sources/{id}/sync Cache-Control = %q, want no-store", cc)
	}
	if !strings.Contains(string(body), `"queued"`) {
		t.Errorf("sync body = %s, want status queued", body)
	}

	// Bearer token: POST /api/social/ingest -> 200.
	now := time.Now().UTC()
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/ingest", map[string]any{
		"posts": []model.SocialIngestPost{{
			Platform: "bluesky",
			RemoteID: "at://did:plc:alice/app.bsky.feed.post/p1",
			PostURL:  "https://bsky.app/profile/alice.example/post/p1",
			Author: model.SocialIngestAuthor{
				RemoteID:   "did:plc:alice",
				Handle:     "alice.example",
				IsFollowed: true,
			},
			Text: "Substantive engineering analysis of this new database paper.",
			OutboundURLs: []model.SocialIngestLink{{
				URL:   "https://news.example/db-paper",
				Title: "Database Paper",
			}},
			PostedAt: now,
		}},
	}, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)
	var ingestOut service.SocialIngestResult
	authTestDecode(t, body, &ingestOut)
	if ingestOut.Ingested != 1 || ingestOut.ArticlesCreated != 1 || ingestOut.AttachmentsCreated != 1 {
		t.Fatalf("ingest result = %+v, want 1/1/1", ingestOut)
	}

	var artID, acctID int64
	if err := h.db.QueryRow(context.Background(), `SELECT id FROM articles WHERE canonical_url = 'https://news.example/db-paper'`).Scan(&artID); err != nil {
		t.Fatalf("query promoted article: %v", err)
	}
	if err := h.db.QueryRow(context.Background(), `SELECT id FROM social_accounts WHERE remote_id = 'did:plc:alice'`).Scan(&acctID); err != nil {
		t.Fatalf("query alice account: %v", err)
	}

	// Bearer token: GET /api/stories/article/{id}/voices -> 200 + no-store.
	resp, body = authTestRequest(t, client, http.MethodGet, fmt.Sprintf("%s/api/stories/article/%d/voices?refresh=1", h.server.URL, artID),
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("GET /api/stories/.../voices Cache-Control = %q, want no-store", cc)
	}
	var voicesOut model.StoryVoicesSummary
	authTestDecode(t, body, &voicesOut)
	if voicesOut.FollowedCount != 1 || len(voicesOut.InlineVoices) == 0 {
		t.Errorf("voices = %+v, want FollowedCount=1 and inline voices", voicesOut)
	}

	// Bearer token: GET /api/stream?scope=social -> 200.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/stream?scope=social&filter=unread&sort=ranked",
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)
	var streamOut model.StreamPage
	authTestDecode(t, body, &streamOut)
	if len(streamOut.Items) != 1 || streamOut.Items[0].ID != artID {
		t.Errorf("social stream = %+v, want article %d", streamOut.Items, artID)
	}

	// Session cookie: POST /api/social/accounts/{id}/mute -> 200 + no-store.
	resp, body = authTestRequest(t, client, http.MethodPost, fmt.Sprintf("%s/api/social/accounts/%d/mute", h.server.URL, acctID),
		map[string]any{"muted": true}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("POST /api/social/accounts/{id}/mute Cache-Control = %q, want no-store", cc)
	}
	var muteOut struct {
		Account model.SocialAccount `json:"account"`
	}
	authTestDecode(t, body, &muteOut)
	if !muteOut.Account.Muted {
		t.Errorf("mute account = %+v, want Muted=true", muteOut.Account)
	}

	// Muted account appears in GET /api/social/sources.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/social/sources", nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	var listOut struct {
		Sources       []model.SocialSource  `json:"sources"`
		MutedAccounts []model.SocialAccount `json:"muted_accounts"`
	}
	authTestDecode(t, body, &listOut)
	if len(listOut.Sources) != 1 || len(listOut.MutedAccounts) != 1 || listOut.MutedAccounts[0].ID != acctID {
		t.Errorf("sources list = %+v, want 1 source and alice muted", listOut)
	}

	// Session cookie: DELETE /api/social/sources/{id} -> 200 {"status":"ok"} and preserves articles.
	resp, body = authTestRequest(t, client, http.MethodDelete, fmt.Sprintf("%s/api/social/sources/%d", h.server.URL, srcID),
		nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("DELETE /api/social/sources/{id} Cache-Control = %q, want no-store", cc)
	}
	if !strings.Contains(string(body), `"ok"`) {
		t.Errorf("delete body = %s, want status ok", body)
	}
	var count int
	if err := h.db.QueryRow(context.Background(), `SELECT count(*) FROM articles WHERE id = ?`, artID).Scan(&count); err != nil || count != 1 {
		t.Errorf("promoted article count after disconnect = %d (err=%v), want 1", count, err)
	}
}

func TestSocialHandlersValidationAndContracts(t *testing.T) {
	ctx := context.Background()

	// 1. Nil SocialService returns 503 on all 8 endpoints.
	nilH := newSocialTestHarness(t, false)
	client := &http.Client{}
	nilCases := []struct {
		method, path string
		cookie       *http.Cookie
		bearer       string
		body         any
	}{
		{http.MethodGet, "/api/social/sources", nilH.cookie, "", nil},
		{http.MethodPost, "/api/social/sources/bluesky", nilH.cookie, "", map[string]string{"handle": "a", "app_password": "b"}},
		{http.MethodPost, "/api/social/sources/jsonfeed", nilH.cookie, "", map[string]string{"feed_url": "https://example.com/feed.json"}},
		{http.MethodPost, "/api/social/sources/feedback", nilH.cookie, "", map[string]string{"url": "https://example.com/feeds/tok/all.opml"}},
		{http.MethodPatch, "/api/social/sources/1", nilH.cookie, "", map[string]any{"enabled": false}},
		{http.MethodDelete, "/api/social/sources/1", nilH.cookie, "", nil},
		{http.MethodPost, "/api/social/sources/1/sync", nilH.cookie, "", nil},
		{http.MethodPost, "/api/social/accounts/1/mute", nilH.cookie, "", map[string]any{"muted": true}},
		{http.MethodGet, "/api/stories/article/1/voices", nil, nilH.bearer, nil},
		{http.MethodPost, "/api/social/ingest", nil, nilH.bearer, map[string]any{"posts": []any{}}},
	}
	for _, tc := range nilCases {
		resp, body := authTestRequest(t, client, tc.method, nilH.server.URL+tc.path, tc.body, tc.cookie, tc.bearer)
		authTestWantStatus(t, resp, body, http.StatusServiceUnavailable)
	}

	// 2. Validation and uncapped voices + OPML exclusion with live SocialService.
	h := newSocialTestHarness(t, true)

	// Missing posts field -> 400.
	resp, body := authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/ingest",
		map[string]any{}, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusBadRequest)

	// Empty non-nil posts slice -> 200 with zero counts.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/ingest",
		map[string]any{"posts": []any{}}, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)
	var emptyIngest service.SocialIngestResult
	authTestDecode(t, body, &emptyIngest)
	if emptyIngest.Ingested != 0 || emptyIngest.ArticlesCreated != 0 || emptyIngest.AttachmentsCreated != 0 {
		t.Errorf("empty ingest = %+v, want all zeros", emptyIngest)
	}

	// >100 posts -> 400.
	tooMany := make([]model.SocialIngestPost, 101)
	for i := range tooMany {
		tooMany[i] = model.SocialIngestPost{
			Platform: "bluesky",
			RemoteID: fmt.Sprintf("at://did:plc:u%d/app.bsky.feed.post/1", i),
			PostURL:  fmt.Sprintf("https://bsky.app/profile/u%d.example/post/1", i),
			Author:   model.SocialIngestAuthor{RemoteID: fmt.Sprintf("did:plc:u%d", i), Handle: fmt.Sprintf("u%d.example", i)},
			PostedAt: time.Now().UTC(),
		}
	}
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/ingest",
		map[string]any{"posts": tooMany}, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusBadRequest)

	// Missing muted field -> 400.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/accounts/1/mute",
		map[string]any{}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusBadRequest)

	// Unknown social source/account IDs -> 404.
	resp, body = authTestRequest(t, client, http.MethodPatch, h.server.URL+"/api/social/sources/9999",
		map[string]any{"enabled": false}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusNotFound)
	resp, body = authTestRequest(t, client, http.MethodDelete, h.server.URL+"/api/social/sources/9999",
		nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusNotFound)
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/9999/sync",
		nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusNotFound)
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/accounts/9999/mute",
		map[string]any{"muted": true}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusNotFound)

	// Invalid kind on /api/stories/{kind}/{id}/voices -> 400.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/stories/feed/1/voices",
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusBadRequest)

	// Invalid id -> 400.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/stories/cluster/0/voices",
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusBadRequest)

	// Missing cluster -> 404.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/stories/cluster/9999/voices",
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusNotFound)

	// Seed a cluster with 5 substantive followed voices: /voices must return all 5 (NOT capped to 3).
	var rssFeedID int64
	if err := h.db.WriteQueryRow(ctx, `INSERT INTO feeds (kind, url, title) VALUES ('rss', 'https://rss.example/feed.xml', 'RSS Feed') RETURNING id`).Scan(&rssFeedID); err != nil {
		t.Fatalf("insert rss feed: %v", err)
	}
	now := time.Now().UTC()
	var artID int64
	if err := h.db.WriteQueryRow(ctx, `INSERT INTO articles (feed_id, guid, url, canonical_url, title, published_at) VALUES (?, 'g1', 'https://rss.example/story', 'https://rss.example/story', 'Big Story', ?) RETURNING id`,
		rssFeedID, db.FormatTime(now)).Scan(&artID); err != nil {
		t.Fatalf("insert article: %v", err)
	}
	var clusterID int64
	if err := h.db.WriteQueryRow(ctx, `INSERT INTO story_clusters (headline, first_published_at, last_published_at, article_count, distinct_feed_count) VALUES ('Big Story', ?, ?, 1, 1) RETURNING id`,
		db.FormatTime(now), db.FormatTime(now)).Scan(&clusterID); err != nil {
		t.Fatalf("insert cluster: %v", err)
	}
	if _, err := h.db.Exec(ctx, `INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?)`, clusterID, artID); err != nil {
		t.Fatalf("link cluster article: %v", err)
	}

	fivePosts := make([]model.SocialIngestPost, 5)
	for i := range fivePosts {
		fivePosts[i] = model.SocialIngestPost{
			Platform: "bluesky",
			RemoteID: fmt.Sprintf("at://did:plc:f%d/app.bsky.feed.post/p1", i),
			PostURL:  fmt.Sprintf("https://bsky.app/profile/f%d.example/post/p1", i),
			Author: model.SocialIngestAuthor{
				RemoteID:   fmt.Sprintf("did:plc:f%d", i),
				Handle:     fmt.Sprintf("f%d.example", i),
				IsFollowed: true,
			},
			Text:         fmt.Sprintf("Detailed engineering commentary #%d explaining the tradeoffs in this story.", i+1),
			OutboundURLs: []model.SocialIngestLink{{URL: "https://rss.example/story"}},
			LikeCount:    10 - i,
			PostedAt:     now.Add(-time.Duration(i) * time.Minute),
		}
	}
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/ingest",
		map[string]any{"posts": fivePosts}, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)

	// /api/stories/cluster/{id}/voices returns all 5 inline voices.
	resp, body = authTestRequest(t, client, http.MethodGet, fmt.Sprintf("%s/api/stories/cluster/%d/voices", h.server.URL, clusterID),
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)
	var fullVoices model.StoryVoicesSummary
	authTestDecode(t, body, &fullVoices)
	if len(fullVoices.InlineVoices) != 5 {
		t.Errorf("GET /api/stories/cluster/%d/voices InlineVoices = %d, want 5 (uncapped)", clusterID, len(fullVoices.InlineVoices))
	}

	// /api/stream?scope=social caps InlineVoices at 3.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/stream?scope=social&filter=unread&sort=ranked",
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)
	var streamPage model.StreamPage
	authTestDecode(t, body, &streamPage)
	if len(streamPage.Items) != 1 || streamPage.Items[0].Voices == nil || len(streamPage.Items[0].Voices.InlineVoices) != 3 {
		t.Errorf("stream Voices = %+v, want 3 inline voices", streamPage.Items)
	}

	// /api/feeds/opml excludes edition://social-links (kind = 'social').
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/feeds/opml",
		nil, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusOK)
	if strings.Contains(string(body), "edition://social-links") {
		t.Errorf("OPML export leaked edition://social-links: %s", body)
	}
	if !strings.Contains(string(body), "https://rss.example/feed.xml") {
		t.Errorf("OPML export missing RSS feed: %s", body)
	}
}

func TestConnectJSONFeedHandler(t *testing.T) {
	h := newSocialTestHarness(t, true)
	client := &http.Client{}

	// Connect valid JSON Feed -> 201 Created + Cache-Control: no-store + redacted service_url.
	resp, body := authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/jsonfeed",
		map[string]any{
			"feed_url": h.bskySrv.URL + "/feeds/api-secret-tok/all.json?token=api-query-tok",
			"label":    "My Feedback",
		}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusCreated)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("POST /api/social/sources/jsonfeed Cache-Control = %q, want no-store", cc)
	}
	if strings.Contains(string(body), "api-secret-tok") || strings.Contains(string(body), "api-query-tok") {
		t.Fatalf("connect response leaked secret token: %s", body)
	}
	var out struct {
		Source model.SocialSource `json:"source"`
	}
	authTestDecode(t, body, &out)
	if out.Source.Platform != "jsonfeed" || out.Source.AuthMode != "feed_url" ||
		out.Source.Handle != "My Feedback" || out.Source.ServiceURL != h.bskySrv.URL+"/feeds/***/all.json" {
		t.Fatalf("unexpected source: %+v", out.Source)
	}

	// GET /api/social/sources also redacts token.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/social/sources", nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	if strings.Contains(string(body), "api-secret-tok") || strings.Contains(string(body), "api-query-tok") {
		t.Fatalf("GET /api/social/sources leaked secret token: %s", body)
	}

	// Unreachable / 404 feed -> 400 Bad Request without leaking token.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/jsonfeed",
		map[string]any{"feed_url": h.bskySrv.URL + "/feeds/api-secret-tok/missing.json"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusBadRequest)
	if strings.Contains(string(body), "api-secret-tok") {
		t.Fatalf("400 response leaked secret token: %s", body)
	}

	// Invalid JSON body -> 400.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/jsonfeed",
		map[string]any{"feed_url": "not-a-url"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusBadRequest)
}

func TestFeedbackSocialAPI(t *testing.T) {
	h := newSocialTestHarness(t, true)
	client := &http.Client{}

	// Auth boundaries: unauthenticated -> 401, bearer -> 403, nil service -> 503.
	resp, body := authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/feedback",
		map[string]any{"url": h.bskySrv.URL + "/feeds/api-fb-tok/all.opml"}, nil, "")
	authTestWantStatus(t, resp, body, http.StatusUnauthorized)

	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/feedback",
		map[string]any{"url": h.bskySrv.URL + "/feeds/api-fb-tok/all.opml"}, nil, h.bearer)
	authTestWantStatus(t, resp, body, http.StatusForbidden)

	nilH := newSocialTestHarness(t, false)
	resp, body = authTestRequest(t, client, http.MethodPost, nilH.server.URL+"/api/social/sources/feedback",
		map[string]any{"url": h.bskySrv.URL + "/feeds/api-fb-tok/all.opml"}, nilH.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusServiceUnavailable)

	// Bad input -> 400.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/feedback",
		map[string]any{"url": "not-a-url"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusBadRequest)
	var errOut struct {
		Error string `json:"error"`
	}
	authTestDecode(t, body, &errOut)
	if errOut.Error == "" || errOut.Error == "invalid input" || !strings.Contains(errOut.Error, "invalid feedback URL") {
		t.Fatalf("bad URL error = %q, want specific invalid feedback URL detail", errOut.Error)
	}

	// Mismatched token -> 400 with diagnostic detail and no raw token.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/feedback",
		map[string]any{"url": h.bskySrv.URL + "/feeds/api-fb-tok-a/all.opml", "token": "api-fb-tok-b"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusBadRequest)
	if strings.Contains(string(body), "api-fb-tok-a") || strings.Contains(string(body), "api-fb-tok-b") {
		t.Fatalf("mismatched token error leaked token: %s", body)
	}
	authTestDecode(t, body, &errOut)
	if !strings.Contains(errOut.Error, "does not match") {
		t.Fatalf("mismatched token error = %q, want mismatch diagnostic", errOut.Error)
	}

	// Upstream error -> 400 without leaking token.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/feedback",
		map[string]any{"url": h.bskySrv.URL + "/feeds/api-fb-err-tok/all.opml"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusBadRequest)
	if strings.Contains(string(body), "api-fb-err-tok") {
		t.Fatalf("error response leaked token: %s", body)
	}
	authTestDecode(t, body, &errOut)
	if !strings.Contains(errOut.Error, "fetch feedback manifest") || !strings.Contains(errOut.Error, "HTTP 500") {
		t.Fatalf("upstream 500 error = %q, want fetch feedback manifest HTTP 500 detail", errOut.Error)
	}

	// Upstream 404 (wrong token) -> 400 with HTTP 404 detail and no raw token.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/feedback",
		map[string]any{"url": h.bskySrv.URL + "/feeds/api-fb-404-tok/all.opml"}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusBadRequest)
	if strings.Contains(string(body), "api-fb-404-tok") {
		t.Fatalf("404 error response leaked token: %s", body)
	}
	authTestDecode(t, body, &errOut)
	if !strings.Contains(errOut.Error, "fetch feedback manifest") || !strings.Contains(errOut.Error, "HTTP 404") {
		t.Fatalf("upstream 404 error = %q, want fetch feedback manifest HTTP 404 detail", errOut.Error)
	}

	// Valid connect via tokenized all.opml -> 201 Created + zero token + discovered_sources.
	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/social/sources/feedback",
		map[string]any{
			"url":   h.bskySrv.URL + "/feeds/api-fb-tok/all.opml",
			"label": "My Feedback",
		}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusCreated)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	if strings.Contains(string(body), "api-fb-tok") {
		t.Fatalf("connect response leaked token: %s", body)
	}
	var out struct {
		Source model.SocialSource `json:"source"`
	}
	authTestDecode(t, body, &out)
	if out.Source.Platform != "feedback" || out.Source.Handle != "My Feedback" ||
		out.Source.ServiceURL != strings.ToLower(h.bskySrv.URL) ||
		len(out.Source.Config.DiscoveredSources) != 2 {
		t.Fatalf("unexpected source: %+v", out.Source)
	}

	// PATCH disabled_sources -> 200 OK.
	resp, body = authTestRequest(t, client, http.MethodPatch, fmt.Sprintf("%s/api/social/sources/%d", h.server.URL, out.Source.ID),
		map[string]any{"disabled_sources": []string{"x/following"}}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	authTestDecode(t, body, &out)
	if len(out.Source.Config.DisabledSources) != 1 || out.Source.Config.DisabledSources[0] != "x/following" {
		t.Fatalf("patched disabled_sources = %+v, want [x/following]", out.Source.Config.DisabledSources)
	}

	// GET /api/social/sources returns discovered_sources and disabled_sources without token.
	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/social/sources", nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	if strings.Contains(string(body), "api-fb-tok") {
		t.Fatalf("list response leaked token: %s", body)
	}
	var listOut struct {
		Sources []model.SocialSource `json:"sources"`
	}
	authTestDecode(t, body, &listOut)
	if len(listOut.Sources) != 1 || len(listOut.Sources[0].Config.DiscoveredSources) != 2 {
		t.Fatalf("list sources = %+v, want 1 source with 2 discovered_sources", listOut.Sources)
	}
}

// TestMarkAllSocialReadHTTP proves POST /api/stream/mark-all-read with
// scope=social and all=true marks the social stream, returns the affected
// article ids, and drives the sidebar social unread count to zero.
func TestMarkAllSocialReadHTTP(t *testing.T) {
	h := newSocialTestHarness(t, true)
	ctx := context.Background()
	client := &http.Client{}
	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)

	var legacyFeedID int64
	if err := h.db.QueryRow(ctx, `SELECT id FROM feeds WHERE url = 'edition://social-links'`).Scan(&legacyFeedID); err != nil {
		t.Fatalf("load legacy social feed: %v", err)
	}
	var rssFeedID int64
	if err := h.db.WriteQueryRow(ctx, `INSERT INTO feeds (kind, url, title) VALUES ('rss', 'https://mark-social-api.example/feed', 'Mark Social API') RETURNING id`).Scan(&rssFeedID); err != nil {
		t.Fatalf("insert rss feed: %v", err)
	}

	insertAPITestArticle := func(feedID int64, guid string, publishedAt time.Time) int64 {
		t.Helper()
		var id int64
		if err := h.db.WriteQueryRow(ctx, `INSERT INTO articles (feed_id, guid, url, title, published_at) VALUES (?, ?, ?, ?, ?) RETURNING id`,
			feedID, guid, "https://example.com/"+guid, "Article "+guid, db.FormatTime(publishedAt)).Scan(&id); err != nil {
			t.Fatalf("insert article %q: %v", guid, err)
		}
		return id
	}
	socialArticle := insertAPITestArticle(legacyFeedID, "api-social-feed", past)
	followedArticle := insertAPITestArticle(rssFeedID, "api-social-followed", past)
	futureArticle := insertAPITestArticle(rssFeedID, "api-social-future", future)
	clusterMember := insertAPITestArticle(rssFeedID, "api-social-cluster-member", past)
	clusterSibling := insertAPITestArticle(rssFeedID, "api-social-cluster-sibling", past)
	unrelatedArticle := insertAPITestArticle(rssFeedID, "api-social-unrelated", past)

	var clusterID int64
	if err := h.db.WriteQueryRow(ctx, `
		INSERT INTO story_clusters (headline, first_published_at, last_published_at, article_count)
		VALUES ('API social cluster', ?, ?, 2)
		RETURNING id`, db.FormatTime(past), db.FormatTime(past)).Scan(&clusterID); err != nil {
		t.Fatalf("insert cluster: %v", err)
	}
	if _, err := h.db.Exec(ctx, `
		INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?), (?, ?)`,
		clusterID, clusterMember, clusterID, clusterSibling); err != nil {
		t.Fatalf("link cluster articles: %v", err)
	}

	var accountID int64
	if err := h.db.WriteQueryRow(ctx, `
		INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted)
		VALUES ('bluesky', 'did:api-followed', 'api-followed.example', 1, 0)
		RETURNING id`).Scan(&accountID); err != nil {
		t.Fatalf("insert social account: %v", err)
	}
	var postID int64
	if err := h.db.WriteQueryRow(ctx, `
		INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at)
		VALUES ('bluesky', 'post:api-followed', ?, 'https://bsky.app/profile/api-followed.example/post/1', 'Followed share', 'timeline', ?)
		RETURNING id`, accountID, db.FormatTime(past)).Scan(&postID); err != nil {
		t.Fatalf("insert social post: %v", err)
	}
	if _, err := h.db.Exec(ctx, `
		INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind) VALUES
			(?, ?, 'https://example.com/api-social-followed', 'link'),
			(?, ?, 'https://example.com/api-social-future', 'link'),
			(?, ?, 'https://example.com/api-social-cluster-member', 'link')`,
		postID, followedArticle, postID, futureArticle, postID, clusterMember); err != nil {
		t.Fatalf("seed social attachments: %v", err)
	}

	resp, body := authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/sidebar", nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	var sidebar model.SidebarData
	authTestDecode(t, body, &sidebar)
	if sidebar.SocialUnread != 4 {
		t.Fatalf("SocialUnread before = %d, want 4", sidebar.SocialUnread)
	}

	resp, body = authTestRequest(t, client, http.MethodPost, h.server.URL+"/api/stream/mark-all-read",
		map[string]any{"scope": "social", "all": true}, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	var marked struct {
		AffectedArticleIDs []int64 `json:"affected_article_ids"`
	}
	authTestDecode(t, body, &marked)
	want := []int64{socialArticle, followedArticle, futureArticle, clusterMember, clusterSibling}
	slices.Sort(want)
	if !slices.Equal(marked.AffectedArticleIDs, want) {
		t.Fatalf("affected_article_ids = %v, want %v", marked.AffectedArticleIDs, want)
	}

	resp, body = authTestRequest(t, client, http.MethodGet, h.server.URL+"/api/sidebar", nil, h.cookie, "")
	authTestWantStatus(t, resp, body, http.StatusOK)
	var sidebarAfter model.SidebarData
	authTestDecode(t, body, &sidebarAfter)
	if sidebarAfter.SocialUnread != 0 {
		t.Errorf("SocialUnread after mark-all social = %d, want 0", sidebarAfter.SocialUnread)
	}
	var unrelatedRead bool
	if err := h.db.QueryRow(ctx, `SELECT is_read FROM articles WHERE id = ?`, unrelatedArticle).Scan(&unrelatedRead); err != nil {
		t.Fatalf("load unrelated article read state: %v", err)
	}
	if unrelatedRead {
		t.Error("mark-all social marked an unrelated RSS article read")
	}
}
