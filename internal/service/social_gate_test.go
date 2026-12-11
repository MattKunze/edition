package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

type gateStubDecider struct {
	scoreFor func(state string) float64
	err      error
	calls    []string
}

func (d *gateStubDecider) Decide(_ context.Context, _ string, state string, prompts map[string]string) (map[string]float64, error) {
	d.calls = append(d.calls, state)
	if d.err != nil {
		return nil, d.err
	}
	if len(prompts) != 1 {
		return nil, fmt.Errorf("gate stub expects exactly one prompt, got %d", len(prompts))
	}
	return map[string]float64{"readable": d.scoreFor(state)}, nil
}

func seedSocialLinkFeed(t *testing.T, d *db.DB) int64 {
	t.Helper()
	return insertID(t, d,
		`INSERT INTO feeds (url, title, kind) VALUES ('edition://social-links/test', 'Test Links', 'social') RETURNING id`)
}

func seedSocialArticle(t *testing.T, d *db.DB, feedID int64, url, title, meta, extracted string) int64 {
	t.Helper()
	return insertID(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, content_text, extracted_text, source_meta, extraction_status, published_at)
		VALUES (?, ?, ?, ?, ?, '', ?, ?, 'ok', ?) RETURNING id`,
		feedID, url, url, url, title, extracted, meta, db.Now())
}

func TestLinkReadabilityGateAssessArticle(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	rssFeedID := seedFeed(t, d, "RSS")
	socialFeedID := seedSocialLinkFeed(t, d)

	rssArticleID := insertID(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, published_at)
		VALUES (?, 'rss', 'https://rss.example/story', 'https://rss.example/story', 'RSS Story', ?) RETURNING id`,
		rssFeedID, db.Now())

	keptID := seedSocialArticle(t, d, socialFeedID, "https://news.example/in-depth", "In Depth Report", `{"description":"Longform reporting"}`, "Sixteen hundred words of solid reportage.")
	removedID := seedSocialArticle(t, d, socialFeedID, "https://dame.is/creating/ratioed/47", "dame.is/creating/ratioed/47", ``, "The game piece has now concluded.")
	savedID := seedSocialArticle(t, d, socialFeedID, "https://ko-fi.com/example", "ko-fi.com/example", ``, "Support my work.")
	execSeed(t, d, `UPDATE articles SET is_saved = 1 WHERE id = ?`, savedID)

	// Attachment and topic rows prove cascade cleanup on removal.
	accountID := insertID(t, d, `
		INSERT INTO social_accounts (platform, remote_id, handle) VALUES ('bluesky', 'did:plc:gate', 'gate.example') RETURNING id`)
	postID := insertID(t, d, `
		INSERT INTO social_posts (platform, remote_id, author_id, post_url, posted_at)
		VALUES ('bluesky', 'at://did:plc:gate/app.bsky.feed.post/gate1', ?, 'https://bsky.app/profile/gate.example/post/gate1', ?) RETURNING id`,
		accountID, db.Now())
	execSeed(t, d, `
		INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind, confidence, is_substantive, created_at)
		VALUES (?, ?, 'https://dame.is/creating/ratioed/47', 'link', 1, 1, ?)`, postID, removedID, db.Now())
	topicID := seedTopic(t, d, "gate-test", "Gate Test")
	execSeed(t, d, `INSERT INTO article_topics (article_id, topic_id, confidence, assigned_at) VALUES (?, ?, 1.0, ?)`, removedID, topicID, db.Now())

	decider := &gateStubDecider{scoreFor: func(state string) float64 {
		if strings.Contains(state, "dame.is") {
			return 0.2
		}
		return 0.9
	}}
	gate := service.NewLinkReadabilityGate(d, decider, nil, "test-decider", 0.65)

	// Missing article: no-op keep.
	keep, err := gate.AssessArticle(ctx, 999999)
	if err != nil || !keep {
		t.Fatalf("missing article = (%v, %v), want (true, nil)", keep, err)
	}
	// RSS article: never assessed.
	keep, err = gate.AssessArticle(ctx, rssArticleID)
	if err != nil || !keep {
		t.Fatalf("rss article = (%v, %v), want (true, nil)", keep, err)
	}
	// Saved social article: never assessed.
	keep, err = gate.AssessArticle(ctx, savedID)
	if err != nil || !keep {
		t.Fatalf("saved article = (%v, %v), want (true, nil)", keep, err)
	}
	if len(decider.calls) != 0 {
		t.Fatalf("decider calls = %d, want 0 (rss/saved/missing are never assessed)", len(decider.calls))
	}

	// Below threshold: deleted, and cascade removes attachments and topics.
	keep, err = gate.AssessArticle(ctx, removedID)
	if err != nil || keep {
		t.Fatalf("non-readable article = (%v, %v), want (false, nil)", keep, err)
	}
	for _, probe := range []struct {
		name string
		sql  string
		args []any
	}{
		{"article row", `SELECT count(*) FROM articles WHERE id = ?`, []any{removedID}},
		{"attachment rows", `SELECT count(*) FROM social_post_attachments WHERE article_id = ?`, []any{removedID}},
		{"topic rows", `SELECT count(*) FROM article_topics WHERE article_id = ?`, []any{removedID}},
	} {
		var exists int
		_ = d.QueryRow(ctx, probe.sql, probe.args...).Scan(&exists)
		if exists != 0 {
			t.Errorf("after removal, %s still has %d rows, want 0 (cascade)", probe.name, exists)
		}
	}

	// Above threshold: kept.
	keep, err = gate.AssessArticle(ctx, keptID)
	if err != nil || !keep {
		t.Fatalf("readable article = (%v, %v), want (true, nil)", keep, err)
	}

	// Decider infrastructure error: fail open.
	decider.err = errors.New("systemone down")
	keep, err = gate.AssessArticle(ctx, keptID)
	if err == nil || !keep {
		t.Fatalf("decider error = (%v, %v), want (true, error) fail-open", keep, err)
	}
	decider.err = nil

	// State includes URL, domain, title, description, status, and text.
	last := decider.calls[len(decider.calls)-1]
	for _, want := range []string{
		"URL: https://news.example/in-depth",
		"Domain: news.example",
		"Title: In Depth Report",
		"Description: Longform reporting",
		"Extraction: ok",
		"Sixteen hundred words of solid reportage.",
	} {
		if !strings.Contains(last, want) {
			t.Errorf("decider state missing %q:\n%s", want, last)
		}
	}

	// Extracted text is trimmed to the state bound.
	longID := seedSocialArticle(t, d, socialFeedID, "https://news.example/essay", "Long Essay", "", strings.Repeat("x", 5000))
	if _, err := gate.AssessArticle(ctx, longID); err != nil {
		t.Fatalf("assess long article: %v", err)
	}
	last = decider.calls[len(decider.calls)-1]
	if !strings.Contains(last, strings.Repeat("x", 1200)) || strings.Contains(last, strings.Repeat("x", 1201)) {
		t.Errorf("extracted text not trimmed to 1200 chars (state len %d)", len(last))
	}
}

func TestLinkReadabilityGateRemoveNonContentSocialArticles(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	rssFeedID := seedFeed(t, d, "RSS")
	socialFeedID := seedSocialLinkFeed(t, d)

	noiseID := seedSocialArticle(t, d, socialFeedID, "https://static.klipy.com/ii/x/y.gif?hh=254", "GIF Card", "", "")
	realID := seedSocialArticle(t, d, socialFeedID, "https://news.example/story", "Real Story", "", "Real report.")
	savedNoiseID := seedSocialArticle(t, d, socialFeedID, "https://www.youtube.com/watch?v=x", "Saved Video", "", "")
	execSeed(t, d, `UPDATE articles SET is_saved = 1 WHERE id = ?`, savedNoiseID)
	rssNoiseID := insertID(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, published_at)
		VALUES (?, 'rss-video', 'https://youtu.be/abc', 'https://youtu.be/abc', 'RSS Video', ?) RETURNING id`,
		rssFeedID, db.Now())

	gate := service.NewLinkReadabilityGate(d, &gateStubDecider{scoreFor: func(string) float64 { return 1 }}, nil, "test-decider", 0.65)
	removed, err := gate.RemoveNonContentSocialArticles(ctx)
	if err != nil {
		t.Fatalf("RemoveNonContentSocialArticles: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1 (unsaved social noise only)", removed)
	}
	for _, tc := range []struct {
		name string
		id   int64
		want int
	}{
		{"social noise deleted", noiseID, 0},
		{"real social kept", realID, 1},
		{"saved social noise kept", savedNoiseID, 1},
		{"rss article kept", rssNoiseID, 1},
	} {
		var exists int
		_ = d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, tc.id).Scan(&exists)
		if exists != tc.want {
			t.Errorf("%s: exists = %d, want %d", tc.name, exists, tc.want)
		}
	}
}

func TestLinkReadabilityGateReassessUnreadBatch(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	socialFeedID := seedSocialLinkFeed(t, d)

	// Three unread game pages the decider rejects, one unread real report it
	// keeps, plus read and saved game pages that must never be assessed.
	var prev int64
	noiseIDs := make([]int64, 0, 3)
	for i := 0; i < 3; i++ {
		id := seedSocialArticle(t, d, socialFeedID,
			fmt.Sprintf("https://dame.is/creating/ratioed/%d", i), "Game Page", "", "Game text.")
		if id <= prev {
			t.Fatalf("expected ascending article ids, got %d after %d", id, prev)
		}
		prev = id
		noiseIDs = append(noiseIDs, id)
	}
	realID := seedSocialArticle(t, d, socialFeedID, "https://news.example/report", "Real Report", "", "Real report.")
	readNoiseID := seedSocialArticle(t, d, socialFeedID, "https://dame.is/creating/ratioed/99", "Read Game Page", "", "Old game text.")
	execSeed(t, d, `UPDATE articles SET is_read = 1 WHERE id = ?`, readNoiseID)
	savedNoiseID := seedSocialArticle(t, d, socialFeedID, "https://dame.is/creating/ratioed/98", "Saved Game Page", "", "Saved game text.")
	execSeed(t, d, `UPDATE articles SET is_saved = 1 WHERE id = ?`, savedNoiseID)

	decider := &gateStubDecider{scoreFor: func(state string) float64 {
		if strings.Contains(state, "dame.is") {
			return 0.1
		}
		return 0.95
	}}
	gate := service.NewLinkReadabilityGate(d, decider, nil, "test-decider", 0.65)

	// First batch of 2 removes two unread noise rows and advances the cursor.
	next, assessed, removed, err := gate.ReassessUnreadBatch(ctx, 0, 2)
	if err != nil {
		t.Fatalf("ReassessUnreadBatch: %v", err)
	}
	if assessed != 2 || removed != 2 {
		t.Fatalf("batch 1 = assessed %d removed %d, want 2 and 2", assessed, removed)
	}
	if next != noiseIDs[1] {
		t.Fatalf("next cursor = %d, want %d", next, noiseIDs[1])
	}

	// Drain the rest: the third noise row goes, the real report stays, and
	// read/saved rows are never assessed.
	next, assessed, removed, err = gate.ReassessUnreadBatch(ctx, next, 10)
	if err != nil {
		t.Fatalf("ReassessUnreadBatch drain: %v", err)
	}
	if assessed != 2 || removed != 1 {
		t.Fatalf("batch 2 = assessed %d removed %d, want 2 and 1 (third noise + kept report)", assessed, removed)
	}
	if next != realID {
		t.Fatalf("final cursor = %d, want %d (the last assessed id)", next, realID)
	}
	if _, assessed, _, err = gate.ReassessUnreadBatch(ctx, next, 10); err != nil || assessed != 0 {
		t.Fatalf("empty batch = (%d, %v), want assessed 0", assessed, err)
	}
	for _, tc := range []struct {
		name string
		id   int64
		want int
	}{
		{"unread noise gone", noiseIDs[2], 0},
		{"real report kept", realID, 1},
		{"read noise untouched", readNoiseID, 1},
		{"saved noise untouched", savedNoiseID, 1},
	} {
		var exists int
		_ = d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, tc.id).Scan(&exists)
		if exists != tc.want {
			t.Errorf("%s: exists = %d, want %d", tc.name, exists, tc.want)
		}
	}
}
