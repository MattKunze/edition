package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/jobs"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
	"github.com/obra/edition/internal/social"
)

type socialJob struct {
	kind      string
	dedupeKey string
	payload   json.RawMessage
}

type socialEnqueuer struct {
	mu   sync.Mutex
	jobs []socialJob
}

func (e *socialEnqueuer) Enqueue(_ context.Context, kind, dedupeKey string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.jobs = append(e.jobs, socialJob{kind: kind, dedupeKey: dedupeKey, payload: raw})
	return nil
}

func (e *socialEnqueuer) snapshot() []socialJob {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]socialJob(nil), e.jobs...)
}

type fakeBlueskyConnector struct {
	platform       string
	caps           social.Capabilities
	resolveFn      func(ctx context.Context, handle string) (string, string, string, error)
	createSessFn   func(ctx context.Context, pdsURL, identifier, appPassword string) (*social.BlueskyCredentials, error)
	syncFollowsFn  func(ctx context.Context, src social.SourceConfig) ([]social.NormalizedAccount, error)
	pollTimelineFn func(ctx context.Context, src social.SourceConfig, cursor string, since *time.Time) (social.TimelinePage, error)
	backlinksFn    func(ctx context.Context, src social.SourceConfig, canonicalURL string, limit int) (social.BacklinkResult, error)

	backlinkCalls int
}

func (f *fakeBlueskyConnector) Platform() string {
	if f.platform != "" {
		return f.platform
	}
	return "bluesky"
}
func (f *fakeBlueskyConnector) Capabilities() social.Capabilities { return f.caps }
func (f *fakeBlueskyConnector) ResolveIdentity(ctx context.Context, handle string) (string, string, string, error) {
	return f.resolveFn(ctx, handle)
}
func (f *fakeBlueskyConnector) CreateSession(ctx context.Context, pdsURL, identifier, appPassword string) (*social.BlueskyCredentials, error) {
	return f.createSessFn(ctx, pdsURL, identifier, appPassword)
}
func (f *fakeBlueskyConnector) SyncFollows(ctx context.Context, src social.SourceConfig) ([]social.NormalizedAccount, error) {
	return f.syncFollowsFn(ctx, src)
}
func (f *fakeBlueskyConnector) PollTimeline(ctx context.Context, src social.SourceConfig, cursor string, since *time.Time) (social.TimelinePage, error) {
	return f.pollTimelineFn(ctx, src, cursor, since)
}
func (f *fakeBlueskyConnector) SearchBacklinks(ctx context.Context, src social.SourceConfig, canonicalURL string, limit int) (social.BacklinkResult, error) {
	f.backlinkCalls++
	return f.backlinksFn(ctx, src, canonicalURL, limit)
}

func TestSavedSocialTargetPreferenceAndNonDestructiveDelete(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	svc := service.NewSavedService(d, http.DefaultClient, nil, service.NewStreamService(d), false)

	var socialFeedID int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'social'`).Scan(&socialFeedID); err != nil {
		t.Fatalf("load social feed: %v", err)
	}
	rssFeedID := seedFeed(t, d, "Tech RSS")

	sharedURL := "https://example.com/shared-story"
	socialID := insertID(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, extraction_status, published_at)
		VALUES (?, ?, ?, ?, 'Social Copy', 'ok', ?) RETURNING id`,
		socialFeedID, sharedURL, sharedURL, sharedURL, db.Now())
	rssID := insertID(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, extraction_status, published_at)
		VALUES (?, 'rss-g1', ?, ?, 'RSS Copy', 'ok', ?) RETURNING id`,
		rssFeedID, sharedURL, sharedURL, db.Now())

	// RSS must win over social even though socialID < rssID.
	res, err := svc.SaveURL(ctx, service.SaveURLInput{URL: sharedURL, Wait: boolPtr(false)})
	if err != nil {
		t.Fatalf("SaveURL shared: %v", err)
	}
	if res.Article.ID != rssID {
		t.Fatalf("SaveURL picked article %d (social=%d), want rss=%d", res.Article.ID, socialID, rssID)
	}

	// Saving a social-only article keeps it in edition://social-links and DeleteSaved preserves the row.
	socialOnlyURL := "https://example.com/social-only"
	socialOnlyID := insertID(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, extraction_status, published_at)
		VALUES (?, ?, ?, ?, 'Social Only', 'ok', ?) RETURNING id`,
		socialFeedID, socialOnlyURL, socialOnlyURL, socialOnlyURL, db.Now())

	savedSocial, err := svc.SaveURL(ctx, service.SaveURLInput{URL: socialOnlyURL, Note: "keep link", Wait: boolPtr(false)})
	if err != nil {
		t.Fatalf("SaveURL social-only: %v", err)
	}
	if savedSocial.Article.ID != socialOnlyID || savedSocial.Article.FeedKind != "social" {
		t.Fatalf("saved social article = %+v, want id=%d kind=social", savedSocial.Article, socialOnlyID)
	}
	if err := svc.DeleteSaved(ctx, socialOnlyID); err != nil {
		t.Fatalf("DeleteSaved social-only: %v", err)
	}
	var feedID int64
	var isSaved bool
	if err := d.QueryRow(ctx, `SELECT feed_id, is_saved FROM articles WHERE id = ?`, socialOnlyID).Scan(&feedID, &isSaved); err != nil {
		t.Fatalf("social article was deleted by DeleteSaved: %v", err)
	}
	if feedID != socialFeedID || isSaved {
		t.Errorf("after DeleteSaved: feedID=%d isSaved=%v, want %d false", feedID, isSaved, socialFeedID)
	}
}

func TestClassifyVoice(t *testing.T) {
	title := "New SQLite Release Improves Concurrent Writes"
	snippet := "The SQLite team published version 3.50 with faster WAL checkpoints and reduced lock contention."

	cases := []struct {
		name string
		text string
		want bool
	}{
		{"short bare link", "https://example.com/sqlite", false},
		{"short commentary under 24 runes", "Worth reading! https://example.com/sqlite", false},
		{"pure emoji over 24 runes", "🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥", false},
		{"trailing via and hashtag stripped", "Great read! https://example.com/x via @alice.bsky.social #sqlite #db", false},
		{"headline echo", "New SQLite Release Improves Concurrent Writes https://example.com/x #news", false},
		{"snippet echo", "Published version 3.50 with faster WAL checkpoints and reduced lock contention", false},
		{"substantive commentary", "We tested this WAL checkpoint fix in production and saw tail write latency drop by half.", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := service.ClassifyVoice(tc.text, title, snippet); got != tc.want {
				t.Errorf("ClassifyVoice(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestSocialConnectUpdateDisconnectMuteAndNoSecretLeak(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	queue := &socialEnqueuer{}
	const secretPass = "app-pw-never-leak-xyz"

	conn := &fakeBlueskyConnector{
		caps: social.Capabilities{HasTimeline: true, HasFollows: true, HasBacklinks: true},
		resolveFn: func(_ context.Context, handle string) (string, string, string, error) {
			if handle == "bad.handle" {
				return "", "", "", errors.New("not found")
			}
			return "did:plc:me1", "https://pds.example", "me.bsky.social", nil
		},
		createSessFn: func(_ context.Context, pdsURL, identifier, appPassword string) (*social.BlueskyCredentials, error) {
			if appPassword != secretPass {
				return nil, fmt.Errorf("atproto HTTP 401 (AuthenticationRequired): bad password %s", appPassword)
			}
			return &social.BlueskyCredentials{
				Handle:      "me.bsky.social",
				DID:         "did:plc:me1",
				PDSURL:      pdsURL,
				AppPassword: appPassword,
				AccessJWT:   "access-secret",
				RefreshJWT:  "refresh-secret",
			}, nil
		},
	}

	svc := service.NewSocialService(d, map[string]social.SocialConnector{"bluesky": conn}, queue, false)

	// Validation & error redaction.
	if _, err := svc.ConnectBluesky(ctx, service.ConnectBlueskyInput{Handle: "", AppPassword: secretPass}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("empty handle err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.ConnectBluesky(ctx, service.ConnectBlueskyInput{Handle: "me.bsky.social", AppPassword: secretPass, VoiceScope: "invalid"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("invalid voice_scope err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.ConnectBluesky(ctx, service.ConnectBlueskyInput{Handle: "bad.handle", AppPassword: secretPass}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("bad handle err = %v, want ErrInvalidInput", err)
	}
	_, badPwErr := svc.ConnectBluesky(ctx, service.ConnectBlueskyInput{Handle: "me.bsky.social", AppPassword: "wrong-secret-pw"})
	if !errors.Is(badPwErr, service.ErrInvalidInput) || strings.Contains(badPwErr.Error(), "wrong-secret-pw") {
		t.Fatalf("bad password err = %v, want ErrInvalidInput without leaking password", badPwErr)
	}

	// Successful connect with defaults.
	src, err := svc.ConnectBluesky(ctx, service.ConnectBlueskyInput{
		Handle:      "@Me.Bsky.Social",
		AppPassword: secretPass,
	})
	if err != nil {
		t.Fatalf("ConnectBluesky: %v", err)
	}
	if src.Platform != "bluesky" || src.AccountID != "did:plc:me1" || src.Handle != "me.bsky.social" ||
		src.Config.VoiceScope != "follows_and_network" || !src.Config.IncludeReposts || src.Config.IncludeReplies || !src.Config.ShowInlineDesktop {
		t.Fatalf("unexpected source: %+v", src)
	}
	jobsQueued := queue.snapshot()
	if len(jobsQueued) != 2 || jobsQueued[0].kind != service.JobKindSocialFollowsSync || jobsQueued[1].kind != service.JobKindSocialTimelinePoll || jobsQueued[0].dedupeKey != "" {
		t.Fatalf("unexpected enqueued jobs on connect: %+v", jobsQueued)
	}

	// Credentials must be encrypted at rest (secret string absent from raw BLOB).
	var enc []byte
	if err := d.QueryRow(ctx, `SELECT credentials_enc FROM social_sources WHERE id = ?`, src.ID).Scan(&enc); err != nil {
		t.Fatalf("read credentials_enc: %v", err)
	}
	if len(enc) == 0 || strings.Contains(string(enc), secretPass) || strings.Contains(string(enc), "refresh-secret") {
		t.Fatalf("credentials_enc not properly encrypted")
	}

	// ListSources returns sources and muted accounts without leaking credentials.
	sources, muted, err := svc.ListSources(ctx)
	if err != nil {
		t.Fatalf("ListSources: %v", err)
	}
	if len(sources) != 1 || len(muted) != 0 {
		t.Fatalf("ListSources = (%d sources, %d muted), want (1, 0)", len(sources), len(muted))
	}
	rawJSON, _ := json.Marshal(sources)
	if strings.Contains(string(rawJSON), secretPass) || strings.Contains(string(rawJSON), "refresh-secret") {
		t.Fatalf("ListSources JSON leaked credentials: %s", rawJSON)
	}

	// Seed a followed account + social article to test UpdateSource, SetAccountMuted, and DisconnectSource.
	acctID := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed) VALUES ('bluesky', 'did:plc:f1', 'f1.bsky.social', 1) RETURNING id`)
	execSeed(t, d, `INSERT INTO social_follows (source_id, account_id, synced_at) VALUES (?, ?, ?)`, src.ID, acctID, db.Now())
	var socialFeedID int64
	_ = d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'social'`).Scan(&socialFeedID)
	artID := insertID(t, d, `INSERT INTO articles (feed_id, guid, url, title, published_at) VALUES (?, 'g1', 'https://example.com/keep', 'Keep Me', ?) RETURNING id`, socialFeedID, db.Now())

	// Disable source -> clears is_followed.
	falseVal := false
	scopeOnly := "follows_only"
	updated, err := svc.UpdateSource(ctx, src.ID, service.SocialSourcePatch{Enabled: &falseVal, VoiceScope: &scopeOnly})
	if err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	if updated.Enabled || updated.Config.VoiceScope != "follows_only" {
		t.Fatalf("updated source = %+v", updated)
	}
	var isFollowed bool
	_ = d.QueryRow(ctx, `SELECT is_followed FROM social_accounts WHERE id = ?`, acctID).Scan(&isFollowed)
	if isFollowed {
		t.Error("is_followed remained true after disabling source")
	}

	// Re-enable source -> restores is_followed.
	trueVal := true
	if _, err := svc.UpdateSource(ctx, src.ID, service.SocialSourcePatch{Enabled: &trueVal}); err != nil {
		t.Fatalf("UpdateSource re-enable: %v", err)
	}
	_ = d.QueryRow(ctx, `SELECT is_followed FROM social_accounts WHERE id = ?`, acctID).Scan(&isFollowed)
	if !isFollowed {
		t.Error("is_followed remained false after re-enabling source")
	}

	// TriggerSync enqueues sync jobs.
	if err := svc.TriggerSync(ctx, src.ID); err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if len(queue.snapshot()) != 4 {
		t.Errorf("jobs after TriggerSync = %d, want 4", len(queue.snapshot()))
	}

	// Mute account.
	mutedAcct, err := svc.SetAccountMuted(ctx, acctID, true)
	if err != nil || !mutedAcct.Muted {
		t.Fatalf("SetAccountMuted = (%+v, %v), want muted=true", mutedAcct, err)
	}
	_, mutedList, err := svc.ListSources(ctx)
	if err != nil || len(mutedList) != 1 || mutedList[0].ID != acctID {
		t.Fatalf("mutedList = %+v, err=%v", mutedList, err)
	}

	// DisconnectSource clears follows, leaves articles intact.
	if err := svc.DisconnectSource(ctx, src.ID); err != nil {
		t.Fatalf("DisconnectSource: %v", err)
	}
	_ = d.QueryRow(ctx, `SELECT is_followed FROM social_accounts WHERE id = ?`, acctID).Scan(&isFollowed)
	if isFollowed {
		t.Error("is_followed remained true after DisconnectSource")
	}
	var artCount int
	_ = d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, artID).Scan(&artCount)
	if artCount != 1 {
		t.Error("DisconnectSource deleted social article, want preserved")
	}
}

func TestSocialIngestDeduplicationPromotionSSRFAndLinklessEmbed(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	queue := &socialEnqueuer{}
	svc := service.NewSocialService(d, nil, queue, true)

	// >100 external posts rejected.
	tooMany := make([]model.SocialIngestPost, 101)
	if _, err := svc.IngestExternalPosts(ctx, tooMany); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("101 posts err = %v, want ErrInvalidInput", err)
	}

	// Seed an existing RSS article & a muted author.
	rssFeedID := seedFeed(t, d, "Existing RSS")
	existingURL := "https://publisher.example/story?utm_source=bsky"
	canonicalExisting := "https://publisher.example/story"
	rssArticleID := insertID(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, content_text, published_at)
		VALUES (?, 'rss-story', ?, ?, 'Existing RSS Story', 'Full RSS report on databases.', ?) RETURNING id`,
		rssFeedID, canonicalExisting, canonicalExisting, db.Now())

	mutedAcctID := insertID(t, d, `
		INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted)
		VALUES ('bluesky', 'did:plc:muted', 'muted.example', 1, 1) RETURNING id`)
	_ = mutedAcctID

	now := time.Now().UTC()
	res, err := svc.IngestExternalPosts(ctx, []model.SocialIngestPost{
		{
			Platform: "bluesky",
			RemoteID: "at://did:plc:alice/app.bsky.feed.post/1",
			PostURL:  "https://bsky.app/profile/alice.example/post/1",
			Author: model.SocialIngestAuthor{
				RemoteID: "did:plc:alice", Handle: "@Alice.Example", DisplayName: "Alice", IsFollowed: true,
			},
			Text:       "Fascinating engineering breakdown in this existing RSS story and also a brand new link!",
			RepostedBy: []string{"Bob.Example", "bob.example"},
			OutboundURLs: []model.SocialIngestLink{
				{URL: existingURL},
				{URL: "https://newsite.example/article/?utm_medium=social", Title: "Card Title", Description: "Card Desc", ImageURL: "https://cdn.example/card.jpg"},
				{URL: "http://127.0.0.1:8080/internal"},
				{URL: "http://localhost/admin"},
				{URL: "https://10.0.0.5/secret"},
				{URL: "https://svc.internal/metrics"},
			},
			PostedAt: now.Add(-10 * time.Minute),
		},
		{
			Platform: "bluesky",
			RemoteID: "at://did:plc:muted/app.bsky.feed.post/2",
			PostURL:  "https://bsky.app/profile/muted.example/post/2",
			Author:   model.SocialIngestAuthor{RemoteID: "did:plc:muted", Handle: "muted.example"},
			Text:     "Muted author sharing a new link that must not promote.",
			OutboundURLs: []model.SocialIngestLink{
				{URL: "https://should-not-promote.example/post"},
			},
			PostedAt: now.Add(-9 * time.Minute),
		},
		{
			Platform: "bluesky",
			RemoteID: "at://did:plc:alice/app.bsky.feed.post/linkless-long",
			PostURL:  "https://bsky.app/profile/alice.example/post/linkless-long",
			Author:   model.SocialIngestAuthor{RemoteID: "did:plc:alice", Handle: "alice.example", IsFollowed: true},
			Text:     "This is a substantive linkless observation about database replication internals that exceeds fifty runes.",
			PostedAt: now.Add(-8 * time.Minute),
		},
		{
			Platform: "bluesky",
			RemoteID: "at://did:plc:alice/app.bsky.feed.post/linkless-short",
			PostURL:  "https://bsky.app/profile/alice.example/post/linkless-short",
			Author:   model.SocialIngestAuthor{RemoteID: "did:plc:alice", Handle: "alice.example", IsFollowed: true},
			Text:     "Too short https://ignored.example/x",
			PostedAt: now.Add(-7 * time.Minute),
		},
		{
			Platform:          "bluesky",
			RemoteID:          "at://did:plc:alice/app.bsky.feed.post/reply-unfollowed",
			PostURL:           "https://bsky.app/profile/alice.example/post/reply-unfollowed",
			Author:            model.SocialIngestAuthor{RemoteID: "did:plc:alice", Handle: "alice.example", IsFollowed: true},
			Text:              "This reply is over fifty runes long but replies to an unfollowed root post.",
			IsReply:           true,
			ReplyRootRemoteID: "at://did:plc:stranger/app.bsky.feed.post/root",
			PostedAt:          now.Add(-6 * time.Minute),
		},
		{
			Platform:          "bluesky",
			RemoteID:          "at://did:plc:alice/app.bsky.feed.post/reply-self",
			PostURL:           "https://bsky.app/profile/alice.example/post/reply-self",
			Author:            model.SocialIngestAuthor{RemoteID: "did:plc:alice", Handle: "alice.example", IsFollowed: true},
			Text:              "Self-thread continuation over fifty runes that must be embedded for Phase 2 matching.",
			IsReply:           true,
			ReplyRootRemoteID: "at://did:plc:alice/app.bsky.feed.post/linkless-long",
			PostedAt:          now.Add(-5 * time.Minute),
		},
	})
	if err != nil {
		t.Fatalf("IngestExternalPosts: %v", err)
	}
	if res.Ingested != 6 || res.ArticlesCreated != 1 || res.AttachmentsCreated != 2 {
		t.Fatalf("IngestResult = %+v, want {Ingested:6 ArticlesCreated:1 AttachmentsCreated:2}", res)
	}

	// Verify RSS article was attached without creating duplicate article, and private/muted URLs were not created.
	var totalArticles int
	_ = d.QueryRow(ctx, `SELECT count(*) FROM articles`).Scan(&totalArticles)
	if totalArticles != 2 {
		t.Errorf("total articles = %d, want 2 (1 RSS + 1 promoted social link)", totalArticles)
	}
	var attachCount int
	_ = d.QueryRow(ctx, `SELECT count(*) FROM social_post_attachments WHERE article_id = ?`, rssArticleID).Scan(&attachCount)
	if attachCount != 1 {
		t.Errorf("RSS article attachments = %d, want 1", attachCount)
	}

	// Verify promoted social article metadata.
	var promotedTitle, metaRaw, feedKind string
	if err := d.QueryRow(ctx, `
		SELECT a.title, a.source_meta, f.kind FROM articles a JOIN feeds f ON f.id = a.feed_id
		WHERE a.canonical_url = 'https://newsite.example/article'`).Scan(&promotedTitle, &metaRaw, &feedKind); err != nil {
		t.Fatalf("load promoted social article: %v", err)
	}
	if feedKind != "social" || promotedTitle != "Card Title" {
		t.Errorf("promoted feedKind/title = %q/%q, want social/Card Title", feedKind, promotedTitle)
	}
	var meta map[string]any
	_ = json.Unmarshal([]byte(metaRaw), &meta)
	if meta["domain"] != "newsite.example" || meta["title_source"] != "card" || meta["image_url"] != "https://cdn.example/card.jpg" {
		t.Errorf("promoted source_meta = %+v", meta)
	}

	// Verify jobs: 1 hydrate + 2 social_embed_post (linkless-long and reply-self).
	var hydrateJobs, embedPostJobs int
	for _, j := range queue.snapshot() {
		if j.kind == jobs.KindHydrate {
			hydrateJobs++
		}
		if j.kind == service.JobKindSocialEmbedPost {
			embedPostJobs++
		}
	}
	if hydrateJobs != 1 || embedPostJobs != 2 {
		t.Errorf("enqueued hydrate=%d embedPost=%d, want 1 and 2; jobs=%+v", hydrateJobs, embedPostJobs, queue.snapshot())
	}

	// Verify reposted_by_json deduplicated and lowercased, and merges on re-ingest.
	if _, err := svc.IngestExternalPosts(ctx, []model.SocialIngestPost{
		{
			Platform:   "bluesky",
			RemoteID:   "at://did:plc:alice/app.bsky.feed.post/1",
			PostURL:    "https://bsky.app/profile/alice.example/post/1",
			Author:     model.SocialIngestAuthor{RemoteID: "did:plc:alice", Handle: "alice.example"},
			Text:       "Fascinating engineering breakdown in this existing RSS story and also a brand new link!",
			RepostedBy: []string{"carol.example", "BOB.EXAMPLE"},
			PostedAt:   now.Add(-10 * time.Minute),
		},
	}); err != nil {
		t.Fatalf("re-ingest post: %v", err)
	}
	var repostedByRaw string
	_ = d.QueryRow(ctx, `SELECT reposted_by_json FROM social_posts WHERE remote_id = 'at://did:plc:alice/app.bsky.feed.post/1'`).Scan(&repostedByRaw)
	if repostedByRaw != `["bob.example","carol.example"]` {
		t.Errorf("reposted_by_json = %s, want [\"bob.example\",\"carol.example\"]", repostedByRaw)
	}
}

func TestSocialSyncPollAndBacklinkWithRealBlueskyConnector(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	queue := &socialEnqueuer{}
	now := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.identity.resolveHandle":
			_ = json.NewEncoder(w).Encode(map[string]string{"did": "did:plc:me"})
		case "/did:plc:me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          "did:plc:me",
				"alsoKnownAs": []string{"at://me.bsky.social"},
				"service": []map[string]any{{
					"id": "#atproto_pds", "type": "AtprotoPersonalDataServer", "serviceEndpoint": srvURL,
				}},
			})
		case "/xrpc/com.atproto.server.createSession":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"did": "did:plc:me", "handle": "me.bsky.social", "accessJwt": "tok-1", "refreshJwt": "ref-1",
			})
		case "/xrpc/app.bsky.graph.getFollows":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"follows": []map[string]any{
					{"did": "did:plc:f1", "handle": "f1.bsky.social", "displayName": "Follower One"},
				},
			})
		case "/xrpc/app.bsky.feed.getTimeline":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"feed": []map[string]any{
					{
						"post": map[string]any{
							"uri": "at://did:plc:f1/app.bsky.feed.post/p1", "indexedAt": "2026-12-07T01:50:00Z",
							"author": map[string]any{"did": "did:plc:f1", "handle": "f1.bsky.social"},
							"record": map[string]any{"text": "Interesting article worth discussing here.", "createdAt": "2026-12-07T01:50:00Z"},
							"embed": map[string]any{
								"$type":    "app.bsky.embed.external#view",
								"external": map[string]any{"uri": "https://news.example/piece", "title": "News Piece"},
							},
						},
					},
					{
						// Reply to unfollowed root -> filtered out when IncludeReplies=false
						"post": map[string]any{
							"uri": "at://did:plc:f1/app.bsky.feed.post/p2", "indexedAt": "2026-12-07T01:51:00Z",
							"author": map[string]any{"did": "did:plc:f1", "handle": "f1.bsky.social"},
							"record": map[string]any{
								"text": "Reply to stranger", "createdAt": "2026-12-07T01:51:00Z",
								"reply": map[string]any{"root": map[string]any{"uri": "at://did:plc:stranger/app.bsky.feed.post/r0"}},
							},
						},
					},
					{
						// Self-thread reply -> kept even when IncludeReplies=false
						"post": map[string]any{
							"uri": "at://did:plc:f1/app.bsky.feed.post/p3", "indexedAt": "2026-12-07T01:52:00Z",
							"author": map[string]any{"did": "did:plc:f1", "handle": "f1.bsky.social"},
							"record": map[string]any{
								"text": "Self thread note with enough detail to be substantive.", "createdAt": "2026-12-07T01:52:00Z",
								"reply": map[string]any{"root": map[string]any{"uri": "at://did:plc:f1/app.bsky.feed.post/p1"}},
							},
						},
					},
				},
			})
		case "/xrpc/app.bsky.feed.searchPosts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hitsTotal": 12,
				"posts": []map[string]any{{
					"uri": "at://did:plc:net1/app.bsky.feed.post/n1", "indexedAt": "2026-12-07T01:40:00Z",
					"likeCount": 10, "quoteCount": 2,
					"author": map[string]any{"did": "did:plc:net1", "handle": "net1.bsky.social", "displayName": "Net One"},
					"record": map[string]any{"text": "Backlink commentary that uses no outbound embed in search result.", "createdAt": "2026-12-07T01:40:00Z"},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	bsky := social.NewBlueskyConnector(social.BlueskyOptions{
		HTTPClient:      srv.Client(),
		IdentityURL:     srv.URL,
		PLCDirectoryURL: srv.URL,
		DefaultPDSURL:   srv.URL,
	})
	svc := service.NewSocialService(d, map[string]social.SocialConnector{"bluesky": bsky}, queue, false).
		WithClock(func() time.Time { return now })

	src, err := svc.ConnectBluesky(ctx, service.ConnectBlueskyInput{Handle: "me.bsky.social", AppPassword: "pw"})
	if err != nil {
		t.Fatalf("ConnectBluesky: %v", err)
	}
	if err := svc.RunSyncFollows(ctx, src.ID); err != nil {
		t.Fatalf("RunSyncFollows: %v", err)
	}
	if err := svc.RunPollTimeline(ctx, src.ID); err != nil {
		t.Fatalf("RunPollTimeline: %v", err)
	}
	// p1 and p3 kept; p2 (reply to stranger) filtered out.
	var postCount int
	_ = d.QueryRow(ctx, `SELECT count(*) FROM social_posts`).Scan(&postCount)
	if postCount != 2 {
		t.Errorf("social_posts count = %d, want 2 (self-thread kept, stranger reply skipped)", postCount)
	}

	// RunBacklinkFetch attaches variant/linkless backlink post to the article matching canonical URL.
	if err := svc.RunBacklinkFetch(ctx, "https://news.example/piece?utm_source=x"); err != nil {
		t.Fatalf("RunBacklinkFetch: %v", err)
	}
	var artID int64
	_ = d.QueryRow(ctx, `SELECT id FROM articles WHERE canonical_url = 'https://news.example/piece'`).Scan(&artID)
	voices, err := svc.GetVoices(ctx, "article", artID, false)
	if err != nil {
		t.Fatalf("GetVoices: %v", err)
	}
	if voices.TotalVoices != 12 || voices.FollowedCount != 1 || len(voices.InlineVoices) != 2 {
		t.Fatalf("voices = %+v, want TotalVoices=12 FollowedCount=1 InlineVoices=2", voices)
	}
	if !voices.InlineVoices[0].IsFollowed || voices.InlineVoices[1].IsFollowed {
		t.Errorf("voice ordering = %+v, want followed first then network", voices.InlineVoices)
	}
}

func TestSocialVoicesRankingFollowsOnlyAndBatchStreamLoading(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()

	var backlinkCalls int
	conn := &fakeBlueskyConnector{
		caps: social.Capabilities{HasTimeline: true, HasFollows: true, HasBacklinks: true},
		resolveFn: func(_ context.Context, handle string) (string, string, string, error) {
			return "did:plc:me", "https://pds.example", "me.bsky.social", nil
		},
		createSessFn: func(_ context.Context, pdsURL, id, pw string) (*social.BlueskyCredentials, error) {
			return &social.BlueskyCredentials{Handle: "me.bsky.social", DID: "did:plc:me", PDSURL: pdsURL}, nil
		},
		backlinksFn: func(_ context.Context, _ social.SourceConfig, _ string, _ int) (social.BacklinkResult, error) {
			backlinkCalls++
			return social.BacklinkResult{HitsTotal: 20}, nil
		},
	}
	svc := service.NewSocialService(d, map[string]social.SocialConnector{"bluesky": conn}, nil, false)
	src, err := svc.ConnectBluesky(ctx, service.ConnectBlueskyInput{Handle: "me.bsky.social", AppPassword: "pw"})
	if err != nil {
		t.Fatalf("ConnectBluesky: %v", err)
	}

	rssFeed := seedFeed(t, d, "News Feed")
	now := time.Now().UTC()
	artA := insertID(t, d, `INSERT INTO articles (feed_id, guid, url, canonical_url, title, published_at) VALUES (?, 'a1', 'https://ex.com/a1', 'https://ex.com/a1', 'Cluster Story A', ?) RETURNING id`, rssFeed, db.FormatTime(now))
	artStandalone := insertID(t, d, `INSERT INTO articles (feed_id, guid, url, canonical_url, title, published_at) VALUES (?, 'a2', 'https://ex.com/a2', 'https://ex.com/a2', 'Standalone Story', ?) RETURNING id`, rssFeed, db.FormatTime(now))
	clusterID := seedCluster(t, d, "Cluster Story", now, artA)

	// Seed 5 followed authors (4 substantive + 1 bare link drop) and 2 network authors (1 high engagement + 1 low engagement).
	for i := 1; i <= 5; i++ {
		aid := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed) VALUES ('bluesky', ?, ?, 1) RETURNING id`,
			fmt.Sprintf("did:f%d", i), fmt.Sprintf("f%d.example", i))
		text := fmt.Sprintf("Substantive commentary number %d with plenty of detail.", i)
		sub := 1
		if i == 5 {
			text = "https://ex.com/a1"
			sub = 0
		}
		pid := insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, like_count, posted_at) VALUES ('bluesky', ?, ?, ?, ?, ?, ?) RETURNING id`,
			fmt.Sprintf("pf%d", i), aid, fmt.Sprintf("https://bsky.app/profile/f%d.example/post/1", i), text, 10-i, db.FormatTime(now.Add(-time.Duration(i)*time.Minute)))
		execSeed(t, d, `INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind, is_substantive) VALUES (?, ?, 'https://ex.com/a1', 'link', ?)`, pid, artA, sub)
	}
	netHigh := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed) VALUES ('bluesky', 'did:nh', 'nethigh.example', 0) RETURNING id`)
	pnh := insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, like_count, posted_at) VALUES ('bluesky', 'pnh', ?, 'https://bsky.app/profile/nh/post/1', 'Viral network commentary with substantive insight on the story.', 50, ?) RETURNING id`, netHigh, db.FormatTime(now))
	execSeed(t, d, `INSERT INTO social_post_attachments (social_post_id, cluster_id, canonical_url, match_kind, is_substantive) VALUES (?, ?, 'https://ex.com/a1', 'link', 1)`, pnh, clusterID)

	netLow := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed) VALUES ('bluesky', 'did:nl', 'netlow.example', 0) RETURNING id`)
	pnl := insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, like_count, posted_at) VALUES ('bluesky', 'pnl', ?, 'https://bsky.app/profile/nl/post/1', 'Zero-signal network post with only one like and no quotes.', 1, ?) RETURNING id`, netLow, db.FormatTime(now))
	execSeed(t, d, `INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind, is_substantive) VALUES (?, ?, 'https://ex.com/a1', 'link', 1)`, pnl, artA)

	// GetVoices returns ALL ranked inline voices (uncapped: 4 followed + 1 high-engagement network = 5).
	fullVoices, err := svc.GetVoices(ctx, "cluster", clusterID, false)
	if err != nil {
		t.Fatalf("GetVoices cluster: %v", err)
	}
	if len(fullVoices.InlineVoices) != 5 {
		t.Errorf("GetVoices InlineVoices = %d, want 5 (uncapped)", len(fullVoices.InlineVoices))
	}
	if len(fullVoices.AlsoVoices) != 2 {
		t.Errorf("GetVoices AlsoVoices = %d, want 2 (bare link drop + low-signal network)", len(fullVoices.AlsoVoices))
	}

	// LoadVoicesForStreamItems caps InlineVoices at 3 and demotes remaining inline voices into AlsoVoices (cap 6).
	items := []model.StreamItem{
		{Kind: "cluster", ID: clusterID, Articles: []model.Article{{ID: artA}}},
		{Kind: "article", ID: artStandalone},
	}
	if err := svc.LoadVoicesForStreamItems(ctx, items); err != nil {
		t.Fatalf("LoadVoicesForStreamItems: %v", err)
	}
	if items[0].Voices == nil || len(items[0].Voices.InlineVoices) != 3 || len(items[0].Voices.AlsoVoices) != 4 {
		t.Fatalf("cluster card voices = %+v, want 3 inline and 4 also", items[0].Voices)
	}
	if items[1].Voices != nil {
		t.Errorf("standalone with 0 voices = %+v, want nil", items[1].Voices)
	}

	// Switching to follows_only skips SearchBacklinks and excludes Tier 2 network voices.
	scopeOnly := "follows_only"
	if _, err := svc.UpdateSource(ctx, src.ID, service.SocialSourcePatch{VoiceScope: &scopeOnly}); err != nil {
		t.Fatalf("UpdateSource follows_only: %v", err)
	}
	backlinkCalls = 0
	onlyVoices, err := svc.GetVoices(ctx, "cluster", clusterID, true)
	if err != nil {
		t.Fatalf("GetVoices follows_only: %v", err)
	}
	if backlinkCalls != 0 {
		t.Errorf("follows_only called SearchBacklinks %d times, want 0", backlinkCalls)
	}
	if len(onlyVoices.InlineVoices) != 4 || onlyVoices.TotalVoices != 5 {
		t.Errorf("follows_only voices = %d inline, %d total; want 4 inline, 5 total", len(onlyVoices.InlineVoices), onlyVoices.TotalVoices)
	}
}
