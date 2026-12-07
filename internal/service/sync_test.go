package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestStreamServiceGetSyncFullAndIncrementalDelta(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	d := db.NewTestDB(t)
	streamSvc := service.NewStreamService(d).
		WithEditions(service.NewEditionService(d, nil, false))

	feedID := queryID(t, ctx, d,
		`INSERT INTO feeds (url, title) VALUES ('https://sync.example/rss', 'Sync Feed') RETURNING id`)
	topicID := queryID(t, ctx, d,
		`INSERT INTO topics (slug, name, description, status) VALUES ('tech', 'Tech', 'Tech news', 'active') RETURNING id`)

	now := time.Now().UTC()
	// 1. Recent cluster with 2 member articles.
	clusterID := queryID(t, ctx, d, `
		INSERT INTO story_clusters (headline, overview_html, first_published_at, last_published_at, article_count, distinct_feed_count, created_at, updated_at)
		VALUES ('Cluster Story', '<p>Neutral overview.</p>', ?, ?, 2, 1, ?, ?) RETURNING id`,
		db.FormatTime(now.Add(-2*time.Hour)), db.FormatTime(now.Add(-2*time.Hour)),
		db.FormatTime(now.Add(-2*time.Hour)), db.FormatTime(now.Add(-2*time.Hour)))
	a1 := queryID(t, ctx, d, `
		INSERT INTO articles (feed_id, guid, url, title, content_html, content_text, extracted_html, extracted_text, extraction_status, published_at, fetched_at, state_updated_at)
		VALUES (?, 'g1', 'https://sync.example/1', 'Member One', '<p><img src="https://sync.example/hero.jpg"/>Short</p>', 'Short', '<p>Full extracted one</p>', 'Full extracted one', 'ok', ?, ?, ?)
		RETURNING id`, feedID, db.FormatTime(now.Add(-2*time.Hour)), db.FormatTime(now.Add(-2*time.Hour)), db.FormatTime(now.Add(-2*time.Hour)))
	a2 := queryID(t, ctx, d, `
		INSERT INTO articles (feed_id, guid, url, title, content_html, content_text, published_at, fetched_at, state_updated_at)
		VALUES (?, 'g2', 'https://sync.example/2', 'Member Two', '<p>Member two body</p>', 'Member two body', ?, ?, ?)
		RETURNING id`, feedID, db.FormatTime(now.Add(-90*time.Minute)), db.FormatTime(now.Add(-90*time.Minute)), db.FormatTime(now.Add(-90*time.Minute)))
	if _, err := d.Exec(ctx,
		`INSERT INTO story_cluster_articles (cluster_id, article_id, added_at) VALUES (?, ?, ?), (?, ?, ?)`,
		clusterID, a1, db.FormatTime(now.Add(-2*time.Hour)),
		clusterID, a2, db.FormatTime(now.Add(-2*time.Hour))); err != nil {
		t.Fatalf("attach cluster members: %v", err)
	}
	if _, err := d.Exec(ctx,
		`INSERT INTO article_topics (article_id, topic_id, confidence, assigned_at) VALUES (?, ?, 0.9, ?)`,
		a1, topicID, db.FormatTime(now.Add(-2*time.Hour))); err != nil {
		t.Fatalf("tag article: %v", err)
	}

	// 2. Old saved article (> 30 days old) MUST still be included in full sync!
	oldSaved := queryID(t, ctx, d, `
		INSERT INTO articles (feed_id, guid, url, title, content_html, content_text, is_read, is_saved, saved_at, published_at, fetched_at, state_updated_at)
		VALUES (?, 'g-saved', 'https://sync.example/saved', 'Timeless Saved Post', '<p>Saved body</p>', 'Saved body', true, true, ?, ?, ?, ?)
		RETURNING id`, feedID, db.FormatTime(now.Add(-60*24*time.Hour)),
		db.FormatTime(now.Add(-60*24*time.Hour)), db.FormatTime(now.Add(-60*24*time.Hour)), db.FormatTime(now.Add(-60*24*time.Hour)))

	// 3. Recent standalone unread article.
	standalone := queryID(t, ctx, d, `
		INSERT INTO articles (feed_id, guid, url, title, content_html, content_text, published_at, fetched_at, state_updated_at)
		VALUES (?, 'g3', 'https://sync.example/3', 'Standalone Post', '<p>Standalone short</p>', 'Standalone short', ?, ?, ?)
		RETURNING id`, feedID, db.FormatTime(now.Add(-30*time.Minute)), db.FormatTime(now.Add(-30*time.Minute)), db.FormatTime(now.Add(-30*time.Minute)))

	// A dated edition exists before the full sync, so the full snapshot must
	// carry it.
	fullEdition := queryID(t, ctx, d, `
		INSERT INTO editions (
			cadence, title, period_start, period_end,
			summary_md, summary_html, source_article_count, created_at
		) VALUES ('edition', 'Full Sync Edition', ?, ?,
			'Full sync summary.', '<p>Full sync summary.</p>', 1, ?)
		RETURNING id`, db.FormatTime(now.Add(-26*time.Hour)), db.FormatTime(now.Add(-20*time.Hour)), db.FormatTime(now.Add(-time.Minute)))

	// Initial full sync.
	full, err := streamSvc.GetSync(ctx, nil, 100)
	if err != nil {
		t.Fatalf("GetSync full: %v", err)
	}
	if !full.Full {
		t.Fatal("initial sync Full = false, want true")
	}
	if full.ServerTime.IsZero() {
		t.Fatal("initial sync ServerTime is zero")
	}
	if full.Sidebar == nil || len(full.Sidebar.Feeds) != 1 {
		t.Fatalf("initial sync sidebar = %+v", full.Sidebar)
	}
	if len(full.Clusters) != 1 || full.Clusters[0].ID != clusterID {
		t.Fatalf("initial sync clusters = %+v, want cluster %d", full.Clusters, clusterID)
	}
	if len(full.Clusters[0].ArticleIDs) != 2 {
		t.Fatalf("cluster ArticleIDs = %v, want 2 members", full.Clusters[0].ArticleIDs)
	}
	if full.Clusters[0].ImageURL != "https://sync.example/hero.jpg" {
		t.Fatalf("cluster ImageURL = %q, want hero.jpg", full.Clusters[0].ImageURL)
	}
	if full.LatestEdition == nil || full.LatestEdition.ID != fullEdition {
		t.Fatalf("full sync LatestEdition = %+v, want edition %d", full.LatestEdition, fullEdition)
	}

	gotIDs := make(map[int64]bool, len(full.Articles))
	for _, a := range full.Articles {
		gotIDs[a.ID] = true
		if a.ID == a1 {
			if a.ExtractedHTML != "<p>Full extracted one</p>" {
				t.Errorf("a1 ExtractedHTML = %q", a.ExtractedHTML)
			}
			if len(a.Topics) != 1 || a.Topics[0].Slug != "tech" {
				t.Errorf("a1 Topics = %+v, want tech", a.Topics)
			}
		}
		if a.ID == standalone && a.PreviewHTML == "" {
			t.Errorf("standalone PreviewHTML is empty for short post")
		}
	}
	for _, wantID := range []int64{a1, a2, oldSaved, standalone} {
		if !gotIDs[wantID] {
			t.Errorf("full sync missing expected article %d (got %v)", wantID, gotIDs)
		}
	}

	// Delta sync immediately after -> nothing changed.
	deltaEmpty, err := streamSvc.GetSync(ctx, &full.ServerTime, 100)
	if err != nil {
		t.Fatalf("GetSync empty delta: %v", err)
	}
	if deltaEmpty.Full {
		t.Fatal("delta sync Full = true, want false")
	}
	if len(deltaEmpty.Articles) != 0 || len(deltaEmpty.Clusters) != 0 {
		t.Fatalf("empty delta returned articles=%d clusters=%d, want 0 and 0", len(deltaEmpty.Articles), len(deltaEmpty.Clusters))
	}
	if len(deltaEmpty.ActiveClusterIDs) != 1 || deltaEmpty.ActiveClusterIDs[0] != clusterID {
		t.Fatalf("ActiveClusterIDs = %v, want [%d]", deltaEmpty.ActiveClusterIDs, clusterID)
	}
	if deltaEmpty.LatestEdition != nil {
		t.Fatalf("unchanged delta LatestEdition = %+v, want nil", deltaEmpty.LatestEdition)
	}

	// A new edition created after the delta cursor must ride the next delta.
	deltaEdition := queryID(t, ctx, d, `
		INSERT INTO editions (
			cadence, title, period_start, period_end,
			summary_md, summary_html, source_article_count
		) VALUES ('edition', 'Delta Edition', ?, ?,
			'Delta summary.', '<p>Delta summary.</p>', 1)
		RETURNING id`, db.FormatTime(now.Add(-12*time.Hour)), db.FormatTime(now.Add(-6*time.Hour)))
	deltaWithEdition, err := streamSvc.GetSync(ctx, &deltaEmpty.ServerTime, 100)
	if err != nil {
		t.Fatalf("GetSync delta with new edition: %v", err)
	}
	if deltaWithEdition.LatestEdition == nil || deltaWithEdition.LatestEdition.ID != deltaEdition {
		t.Fatalf("delta LatestEdition = %+v, want edition %d", deltaWithEdition.LatestEdition, deltaEdition)
	}

	// Mutate one article (mark standalone read) and verify delta returns ONLY that article.
	if _, err := d.Exec(ctx,
		`UPDATE articles SET is_read = true, read_at = ?, state_updated_at = ? WHERE id = ?`,
		db.Now(), db.Now(), standalone); err != nil {
		t.Fatalf("mark standalone read: %v", err)
	}
	deltaChanged, err := streamSvc.GetSync(ctx, &deltaEmpty.ServerTime, 100)
	if err != nil {
		t.Fatalf("GetSync changed delta: %v", err)
	}
	if len(deltaChanged.Articles) != 1 || deltaChanged.Articles[0].ID != standalone || !deltaChanged.Articles[0].IsRead {
		t.Fatalf("changed delta articles = %+v, want only standalone (%d) marked read", deltaChanged.Articles, standalone)
	}

	// Clearing feedback (value=0) on an already-read article and on a cluster
	// must be picked up by incremental delta sync.
	mutSvc := service.NewMutationService(d, nil)
	if _, err := mutSvc.SetFeedback(ctx, "article", standalone, -1); err != nil {
		t.Fatalf("set standalone feedback -1: %v", err)
	}
	if _, err := mutSvc.SetFeedback(ctx, "cluster", clusterID, -1); err != nil {
		t.Fatalf("set cluster feedback -1: %v", err)
	}
	// Advance past the 5s overlap window by shifting the cursor forward for the test.
	afterFeedback := time.Now().UTC().Add(10 * time.Second)
	if _, err := mutSvc.SetFeedback(ctx, "article", standalone, 0); err != nil {
		t.Fatalf("clear standalone feedback: %v", err)
	}
	if _, err := mutSvc.SetFeedback(ctx, "cluster", clusterID, 0); err != nil {
		t.Fatalf("clear cluster feedback: %v", err)
	}
	// Use a cursor just before the clear (simulating steady-state sync).
	beforeClear := time.Now().UTC().Add(-1 * time.Second)
	deltaCleared, err := streamSvc.GetSync(ctx, &beforeClear, 100)
	if err != nil {
		t.Fatalf("GetSync cleared feedback delta: %v", err)
	}
	foundStandalone := false
	for _, a := range deltaCleared.Articles {
		if a.ID == standalone && a.FeedbackValue == 0 {
			foundStandalone = true
		}
	}
	if !foundStandalone {
		t.Fatalf("cleared feedback delta missing standalone %d with feedback 0: %+v", standalone, deltaCleared.Articles)
	}
	foundCluster := false
	for _, c := range deltaCleared.Clusters {
		if c.ID == clusterID && c.FeedbackValue == 0 {
			foundCluster = true
		}
	}
	if !foundCluster {
		t.Fatalf("cleared feedback delta missing cluster %d with feedback 0: %+v", clusterID, deltaCleared.Clusters)
	}

	// Verify the 5s overlap lookback picks up a write whose timestamp is 2s before cursor.
	lookbackCursor := afterFeedback
	if _, err := d.Exec(ctx,
		`UPDATE articles SET state_updated_at = ? WHERE id = ?`,
		db.FormatTime(lookbackCursor.Add(-2*time.Second)), a2); err != nil {
		t.Fatalf("set lookback timestamp: %v", err)
	}
	deltaLookback, err := streamSvc.GetSync(ctx, &lookbackCursor, 100)
	if err != nil {
		t.Fatalf("GetSync lookback delta: %v", err)
	}
	foundA2 := false
	for _, a := range deltaLookback.Articles {
		if a.ID == a2 {
			foundA2 = true
		}
	}
	if !foundA2 {
		t.Fatalf("5s lookback delta missed article %d written 2s before cursor", a2)
	}
}

// TestStreamServiceSyncManualSavedAndHydrationDelta proves full sync carries
// manually saved articles with their extracted body while excluding unsaved
// manual rows from the recent window, and that a post-hydration
// state_updated_at bump rides the next delta.
func TestStreamServiceSyncManualSavedAndHydrationDelta(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	d := db.NewTestDB(t)
	streamSvc := service.NewStreamService(d)

	var manualFeed int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&manualFeed); err != nil {
		t.Fatalf("load manual feed: %v", err)
	}
	now := time.Now().UTC()
	manualSaved := queryID(t, ctx, d, `
		INSERT INTO articles (
			feed_id, guid, url, title, extracted_html, extracted_text, extraction_status,
			source_meta, published_at, is_read, is_saved, saved_at, state_updated_at
		) VALUES (?, 'manual-guid', 'https://manual.example/saved', 'Manual Saved',
			'<p>First saved body</p>', 'First saved body', 'ok',
			'{"image_url":"https://manual.example/cover.jpg"}', ?, false, true, ?, ?)
		RETURNING id`,
		manualFeed, db.FormatTime(now.Add(-48*time.Hour)), db.FormatTime(now.Add(-time.Hour)),
		db.FormatTime(now.Add(-time.Hour)))
	manualRecentUnsaved := queryID(t, ctx, d, `
		INSERT INTO articles (
			feed_id, guid, url, title, extracted_text, extraction_status,
			published_at, is_read, is_saved, state_updated_at
		) VALUES (?, 'manual-recent', 'https://manual.example/recent', 'Manual Recent',
			'Recent unsaved body', 'ok', ?, false, false, ?)
		RETURNING id`,
		manualFeed, db.FormatTime(now.Add(-time.Minute)), db.FormatTime(now.Add(-time.Minute)))

	full, err := streamSvc.GetSync(ctx, nil, 100)
	if err != nil {
		t.Fatalf("GetSync full: %v", err)
	}
	var savedFound bool
	for _, article := range full.Articles {
		if article.ID == manualRecentUnsaved {
			t.Errorf("full sync recent_ids included unsaved manual article %d", manualRecentUnsaved)
		}
		if article.ID != manualSaved {
			continue
		}
		savedFound = true
		if article.FeedKind != "manual" {
			t.Errorf("manual saved FeedKind = %q, want manual", article.FeedKind)
		}
		if article.ExtractedHTML != "<p>First saved body</p>" {
			t.Errorf("manual saved ExtractedHTML = %q", article.ExtractedHTML)
		}
		if article.ImageURL != "https://manual.example/cover.jpg" {
			t.Errorf("manual saved ImageURL = %q, want source_meta.image_url", article.ImageURL)
		}
	}
	if !savedFound {
		t.Fatalf("full sync missing manual saved article %d", manualSaved)
	}

	if _, err := d.Exec(ctx, `
		UPDATE articles SET extracted_html = '<p>Hydrated body</p>',
			extracted_text = 'Hydrated body', state_updated_at = ?
		WHERE id = ?`, db.Now(), manualSaved); err != nil {
		t.Fatalf("bump hydration state: %v", err)
	}
	delta, err := streamSvc.GetSync(ctx, &full.ServerTime, 100)
	if err != nil {
		t.Fatalf("GetSync delta: %v", err)
	}
	var deltaFound bool
	for _, article := range delta.Articles {
		if article.ID == manualSaved {
			deltaFound = true
			if article.ExtractedHTML != "<p>Hydrated body</p>" {
				t.Errorf("delta ExtractedHTML = %q, want hydrated body", article.ExtractedHTML)
			}
		}
	}
	if !deltaFound {
		t.Fatalf("delta sync missed post-hydration update for article %d", manualSaved)
	}
}

func TestStreamServiceSyncSocialFeedAndSidebarCounts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	d := db.NewTestDB(t)
	streamSvc := service.NewStreamService(d).WithSocial(service.NewSocialService(d, nil, nil, false))

	var socialFeed int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'social'`).Scan(&socialFeed); err != nil {
		t.Fatalf("load social feed: %v", err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO social_sources (platform, account_id, handle, enabled) VALUES ('bluesky', 'did:me', 'me.bsky.social', 1)`); err != nil {
		t.Fatalf("seed social source: %v", err)
	}
	now := time.Now().UTC()
	socialArt := queryID(t, ctx, d, `
		INSERT INTO articles (
			feed_id, guid, url, canonical_url, title, content_text, extraction_status,
			source_meta, published_at, fetched_at, state_updated_at
		) VALUES (?, 'https://social.example/post', 'https://social.example/post', 'https://social.example/post',
			'Social Sync Story', 'Short social link.', 'ok', '{"site_name":"Social Site"}', ?, ?, ?)
		RETURNING id`,
		socialFeed, db.FormatTime(now.Add(-time.Hour)), db.FormatTime(now.Add(-time.Hour)), db.FormatTime(now.Add(-time.Hour)))

	full, err := streamSvc.GetSync(ctx, nil, 100)
	if err != nil {
		t.Fatalf("GetSync full: %v", err)
	}
	for _, f := range full.Sidebar.Feeds {
		if f.Kind == "social" || f.URL == "edition://social-links" {
			t.Errorf("Sync Sidebar.Feeds leaked social feed: %+v", f)
		}
	}
	if !full.Sidebar.SocialConnected || full.Sidebar.SocialUnread != 1 {
		t.Errorf("Sync Sidebar social = (%v, %d), want (true, 1)", full.Sidebar.SocialConnected, full.Sidebar.SocialUnread)
	}
	var found bool
	for _, a := range full.Articles {
		if a.ID == socialArt {
			found = true
			if a.FeedKind != "social" || a.FeedTitle != "Social Site" {
				t.Errorf("synced social article FeedKind/FeedTitle = %q/%q, want social/Social Site", a.FeedKind, a.FeedTitle)
			}
		}
	}
	if !found {
		t.Fatalf("full sync missing edition://social-links article %d", socialArt)
	}
}
