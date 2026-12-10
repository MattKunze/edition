package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func testContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), 2*time.Minute)
}

func insertFeed(t *testing.T, ctx context.Context, d *db.DB, url string) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx,
		`INSERT INTO feeds (kind, url, title) VALUES ('rss', ?, ?) RETURNING id`,
		url, "Feed "+url).Scan(&id); err != nil {
		t.Fatalf("insert feed %q: %v", url, err)
	}
	return id
}

type articleSeed struct {
	guid        string
	publishedAt time.Time
	isRead      bool
}

func insertArticle(t *testing.T, ctx context.Context, d *db.DB, feedID int64, seed articleSeed) int64 {
	t.Helper()
	var id int64
	err := d.WriteQueryRow(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, published_at, is_read, read_at)
		VALUES (?, ?, ?, ?, ?, ?, CASE WHEN ? THEN ? ELSE NULL END)
		RETURNING id`,
		feedID, seed.guid, "https://example.com/"+seed.guid, "Article "+seed.guid,
		db.FormatTime(seed.publishedAt), seed.isRead, seed.isRead, db.Now()).Scan(&id)
	if err != nil {
		t.Fatalf("insert article %q: %v", seed.guid, err)
	}
	return id
}

type articleState struct {
	isRead         bool
	readAt         *time.Time
	isSaved        bool
	savedAt        *time.Time
	stateUpdatedAt time.Time
}

func loadArticleState(t *testing.T, ctx context.Context, d *db.DB, articleID int64) articleState {
	t.Helper()
	var state articleState
	if err := d.QueryRow(ctx, `
		SELECT is_read, read_at, is_saved, saved_at, state_updated_at
		FROM articles WHERE id = ?`, articleID).
		Scan(&state.isRead, db.ScanNullTime(&state.readAt), &state.isSaved,
			db.ScanNullTime(&state.savedAt), db.ScanTime(&state.stateUpdatedAt)); err != nil {
		t.Fatalf("load article %d state: %v", articleID, err)
	}
	return state
}

func insertCluster(t *testing.T, ctx context.Context, d *db.DB, memberIDs []int64) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO story_clusters (headline, first_published_at, last_published_at, article_count)
		VALUES ('Test cluster', ?, ?, ?)
		RETURNING id`, db.Now(), db.Now(), len(memberIDs)).Scan(&id); err != nil {
		t.Fatalf("insert cluster: %v", err)
	}
	for _, articleID := range memberIDs {
		if _, err := d.Exec(ctx, `
			INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?)`,
			id, articleID); err != nil {
			t.Fatalf("add article %d to cluster %d: %v", articleID, id, err)
		}
	}
	return id
}

func insertTopic(t *testing.T, ctx context.Context, d *db.DB, slug string) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(ctx, `
		INSERT INTO topics (slug, name, description) VALUES (?, ?, 'Test topic') RETURNING id`,
		slug, "Topic "+slug).Scan(&id); err != nil {
		t.Fatalf("insert topic %q: %v", slug, err)
	}
	return id
}

func assignTopic(t *testing.T, ctx context.Context, d *db.DB, articleID, topicID int64) {
	t.Helper()
	if _, err := d.Exec(ctx, `
		INSERT INTO article_topics (article_id, topic_id, confidence) VALUES (?, ?, 0.9)`,
		articleID, topicID); err != nil {
		t.Fatalf("assign article %d to topic %d: %v", articleID, topicID, err)
	}
}

func feedbackValue(t *testing.T, ctx context.Context, d *db.DB, targetType string, targetID int64) (int16, bool) {
	t.Helper()
	var value int16
	err := d.QueryRow(ctx,
		`SELECT value FROM feedback WHERE target_type = ? AND target_id = ?`,
		targetType, targetID).Scan(&value)
	if errors.Is(err, db.ErrNoRows) {
		return 0, false
	}
	if err != nil {
		t.Fatalf("load %s %d feedback: %v", targetType, targetID, err)
	}
	return value, true
}

func TestClusterReadUpdatesAllMembersAndStateUpdatedAt(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d := db.NewTestDB(t)
	svc := service.NewMutationService(d, nil)

	feedID := insertFeed(t, ctx, d, "https://cluster.example/feed")
	base := time.Now().UTC().Add(-2 * time.Hour)
	articleIDs := []int64{
		insertArticle(t, ctx, d, feedID, articleSeed{guid: "cluster-a", publishedAt: base, isRead: false}),
		insertArticle(t, ctx, d, feedID, articleSeed{guid: "cluster-b", publishedAt: base.Add(time.Minute), isRead: false}),
		insertArticle(t, ctx, d, feedID, articleSeed{guid: "cluster-c", publishedAt: base.Add(2 * time.Minute), isRead: false}),
	}
	clusterID := insertCluster(t, ctx, d, articleIDs)

	if _, err := d.Exec(ctx,
		`UPDATE articles SET state_updated_at = ? WHERE id IN (SELECT value FROM json_each(?))`,
		db.FormatTime(time.Now().UTC().Add(-time.Hour)), db.JSONInt64s(articleIDs)); err != nil {
		t.Fatalf("age state_updated_at: %v", err)
	}
	before := make(map[int64]time.Time, len(articleIDs))
	for _, id := range articleIDs {
		before[id] = loadArticleState(t, ctx, d, id).stateUpdatedAt
	}

	want := slices.Clone(articleIDs)
	slices.Sort(want)

	got, err := svc.SetClusterRead(ctx, clusterID, true)
	if err != nil {
		t.Fatalf("SetClusterRead(true): %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("SetClusterRead(true) ids = %v, want %v", got, want)
	}
	for _, id := range want {
		state := loadArticleState(t, ctx, d, id)
		if !state.isRead {
			t.Errorf("article %d is_read = false after SetClusterRead(true), want true", id)
		}
		if state.readAt == nil {
			t.Errorf("article %d read_at = NULL after SetClusterRead(true), want a timestamp", id)
		}
		if !state.stateUpdatedAt.After(before[id]) {
			t.Errorf("article %d state_updated_at = %v, want after %v", id, state.stateUpdatedAt, before[id])
		}
	}

	got, err = svc.SetClusterRead(ctx, clusterID, false)
	if err != nil {
		t.Fatalf("SetClusterRead(false): %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("SetClusterRead(false) ids = %v, want %v", got, want)
	}
	for _, id := range want {
		state := loadArticleState(t, ctx, d, id)
		if state.isRead {
			t.Errorf("article %d is_read = true after SetClusterRead(false), want false", id)
		}
		if state.readAt != nil {
			t.Errorf("article %d read_at = %v after SetClusterRead(false), want NULL", id, state.readAt)
		}
	}

	if _, err := svc.SetClusterRead(ctx, int64(1)<<62, true); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("SetClusterRead(unknown cluster) error = %v, want ErrNotFound", err)
	}

	emptyClusterID := insertCluster(t, ctx, d, nil)
	emptyIDs, err := svc.SetClusterRead(ctx, emptyClusterID, true)
	if err != nil {
		t.Fatalf("SetClusterRead(empty cluster): %v", err)
	}
	if emptyIDs == nil {
		t.Error("SetClusterRead(empty cluster) ids = nil, want an empty slice")
	}
	if len(emptyIDs) != 0 {
		t.Errorf("SetClusterRead(empty cluster) ids = %v, want none", emptyIDs)
	}
}

func TestMarkStreamReadReturnsOnlyNewlyReadIDsForUndo(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d := db.NewTestDB(t)
	svc := service.NewMutationService(d, nil)

	feedID := insertFeed(t, ctx, d, "https://topic.example/feed")
	before := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	old := before.Add(-time.Hour)
	after := before.Add(time.Hour)

	readIDs := []int64{
		insertArticle(t, ctx, d, feedID, articleSeed{guid: "read-1", publishedAt: old, isRead: true}),
		insertArticle(t, ctx, d, feedID, articleSeed{guid: "read-2", publishedAt: old, isRead: true}),
	}
	directUnreadID := insertArticle(t, ctx, d, feedID, articleSeed{guid: "unread-direct", publishedAt: old, isRead: false})
	taggedClusterMemberID := insertArticle(t, ctx, d, feedID, articleSeed{guid: "cluster-tagged", publishedAt: old, isRead: false})
	untaggedClusterMemberID := insertArticle(t, ctx, d, feedID, articleSeed{guid: "cluster-untagged", publishedAt: old, isRead: false})
	untaggedOtherClusterID := insertArticle(t, ctx, d, feedID, articleSeed{guid: "other-cluster", publishedAt: old, isRead: false})
	afterID := insertArticle(t, ctx, d, feedID, articleSeed{guid: "after-before", publishedAt: after, isRead: false})

	topicID := insertTopic(t, ctx, d, "mark-stream-topic")
	for _, id := range []int64{readIDs[0], readIDs[1], directUnreadID, taggedClusterMemberID, afterID} {
		assignTopic(t, ctx, d, id, topicID)
	}
	insertCluster(t, ctx, d, []int64{taggedClusterMemberID, untaggedClusterMemberID})
	insertCluster(t, ctx, d, []int64{untaggedOtherClusterID})

	want := []int64{directUnreadID, taggedClusterMemberID, untaggedClusterMemberID}
	slices.Sort(want)

	got, err := svc.MarkStreamRead(ctx, "topic", topicID, before)
	if err != nil {
		t.Fatalf("MarkStreamRead(topic): %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("MarkStreamRead(topic) ids = %v, want %v", got, want)
	}
	for _, id := range want {
		state := loadArticleState(t, ctx, d, id)
		if !state.isRead {
			t.Errorf("article %d is_read = false after MarkStreamRead, want true", id)
		}
		if state.readAt == nil {
			t.Errorf("article %d read_at = NULL after MarkStreamRead, want a timestamp", id)
		}
	}
	for _, id := range readIDs {
		state := loadArticleState(t, ctx, d, id)
		if !state.isRead {
			t.Errorf("already-read article %d became unread after MarkStreamRead", id)
		}
	}
	for _, id := range []int64{afterID, untaggedOtherClusterID} {
		state := loadArticleState(t, ctx, d, id)
		if state.isRead {
			t.Errorf("article %d is_read = true after MarkStreamRead, want false", id)
		}
		if state.readAt != nil {
			t.Errorf("article %d read_at = %v after MarkStreamRead, want NULL", id, state.readAt)
		}
	}

	restored, err := svc.SetArticlesReadBulk(ctx, got, false)
	if err != nil {
		t.Fatalf("SetArticlesReadBulk(undo): %v", err)
	}
	if restored != len(want) {
		t.Fatalf("SetArticlesReadBulk(undo) restored %d articles, want %d", restored, len(want))
	}
	for _, id := range want {
		state := loadArticleState(t, ctx, d, id)
		if state.isRead {
			t.Errorf("article %d is_read = true after undo, want false", id)
		}
		if state.readAt != nil {
			t.Errorf("article %d read_at = %v after undo, want NULL", id, state.readAt)
		}
	}
	for _, id := range readIDs {
		if state := loadArticleState(t, ctx, d, id); !state.isRead {
			t.Errorf("originally read article %d is_read = false after undo, want true", id)
		}
	}
	for _, id := range []int64{afterID, untaggedOtherClusterID} {
		if state := loadArticleState(t, ctx, d, id); state.isRead {
			t.Errorf("article %d is_read = true after undo, want false", id)
		}
	}

	invalidScopes := []struct {
		name    string
		scope   string
		scopeID int64
	}{
		{name: "saved is not markable", scope: "saved", scopeID: 1},
		{name: "unknown scope", scope: "bogus", scopeID: 1},
		{name: "topic without a scope id", scope: "topic", scopeID: 0},
		{name: "feed without a scope id", scope: "feed", scopeID: 0},
	}
	for _, tc := range invalidScopes {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.MarkStreamRead(ctx, tc.scope, tc.scopeID, before); !errors.Is(err, service.ErrInvalidInput) {
				t.Fatalf("MarkStreamRead(%q, %d) error = %v, want ErrInvalidInput", tc.scope, tc.scopeID, err)
			}
		})
	}
}

func TestMarkStreamReadAllAndFeedScopes(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d := db.NewTestDB(t)
	svc := service.NewMutationService(d, nil)

	feedA := insertFeed(t, ctx, d, "https://all-feed-a.example/feed")
	feedB := insertFeed(t, ctx, d, "https://all-feed-b.example/feed")
	before := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	old := before.Add(-time.Hour)
	future := time.Now().UTC().Add(time.Hour)

	feedAUnread := insertArticle(t, ctx, d, feedA, articleSeed{guid: "feed-a-unread", publishedAt: old, isRead: false})
	feedARead := insertArticle(t, ctx, d, feedA, articleSeed{guid: "feed-a-read", publishedAt: old, isRead: true})
	feedBUnread := insertArticle(t, ctx, d, feedB, articleSeed{guid: "feed-b-unread", publishedAt: old, isRead: false})
	feedBFuture := insertArticle(t, ctx, d, feedB, articleSeed{guid: "feed-b-future", publishedAt: future, isRead: false})

	got, err := svc.MarkStreamRead(ctx, "feed", feedB, before)
	if err != nil {
		t.Fatalf("MarkStreamRead(feed): %v", err)
	}
	if want := []int64{feedBUnread}; !slices.Equal(got, want) {
		t.Fatalf("MarkStreamRead(feed) ids = %v, want %v", got, want)
	}
	if state := loadArticleState(t, ctx, d, feedAUnread); state.isRead {
		t.Error("MarkStreamRead(feed) marked an article in another feed")
	}
	if state := loadArticleState(t, ctx, d, feedBFuture); state.isRead {
		t.Error("MarkStreamRead(feed) marked an article published after before")
	}
	if state := loadArticleState(t, ctx, d, feedARead); !state.isRead {
		t.Error("MarkStreamRead(feed) changed an already-read article")
	}

	got, err = svc.MarkStreamRead(ctx, "all", 0, before)
	if err != nil {
		t.Fatalf("MarkStreamRead(all): %v", err)
	}
	if want := []int64{feedAUnread}; !slices.Equal(got, want) {
		t.Fatalf("MarkStreamRead(all) ids = %v, want %v", got, want)
	}
	if state := loadArticleState(t, ctx, d, feedBFuture); state.isRead {
		t.Error("MarkStreamRead(all) marked an article published after before")
	}

	nowOld := insertArticle(t, ctx, d, feedA, articleSeed{
		guid: "now-old", publishedAt: time.Now().UTC().Add(-time.Minute), isRead: false})
	nowFuture := insertArticle(t, ctx, d, feedB, articleSeed{
		guid: "now-future", publishedAt: time.Now().UTC().Add(time.Hour), isRead: false})

	got, err = svc.MarkStreamRead(ctx, "all", 0, time.Time{})
	if err != nil {
		t.Fatalf("MarkStreamRead(all, zero before): %v", err)
	}
	if want := []int64{nowOld}; !slices.Equal(got, want) {
		t.Fatalf("MarkStreamRead(all, zero before) ids = %v, want %v", got, want)
	}
	if state := loadArticleState(t, ctx, d, nowFuture); state.isRead {
		t.Error("MarkStreamRead(all, zero before) marked an article published in the future")
	}
}

func TestMarkStreamReadAllMarksFutureDatedUnreadArticles(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()

	t.Run("feed", func(t *testing.T) {
		d := db.NewTestDB(t)
		svc := service.NewMutationService(d, nil)

		feedID := insertFeed(t, ctx, d, "https://mark-all-feed.example/feed")
		otherFeedID := insertFeed(t, ctx, d, "https://mark-all-feed-other.example/feed")
		now := time.Now().UTC()
		pastID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-feed-past", publishedAt: now.Add(-time.Hour), isRead: false})
		futureID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-feed-future", publishedAt: now.Add(time.Hour), isRead: false})
		readID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-feed-read", publishedAt: now.Add(-time.Hour), isRead: true})
		otherFutureID := insertArticle(t, ctx, d, otherFeedID,
			articleSeed{guid: "mark-all-other-future", publishedAt: now.Add(time.Hour), isRead: false})

		got, err := svc.MarkStreamReadAll(ctx, "feed", feedID)
		if err != nil {
			t.Fatalf("MarkStreamReadAll(feed): %v", err)
		}
		want := []int64{pastID, futureID}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("MarkStreamReadAll(feed) ids = %v, want %v", got, want)
		}
		if slices.Contains(got, readID) {
			t.Errorf("MarkStreamReadAll(feed) ids include already-read article %d", readID)
		}
		for _, id := range want {
			state := loadArticleState(t, ctx, d, id)
			if !state.isRead {
				t.Errorf("article %d is_read = false after MarkStreamReadAll(feed), want true", id)
			}
			if state.readAt == nil {
				t.Errorf("article %d read_at = NULL after MarkStreamReadAll(feed), want a timestamp", id)
			}
		}
		if state := loadArticleState(t, ctx, d, readID); !state.isRead {
			t.Error("MarkStreamReadAll(feed) changed an already-read article")
		}
		if state := loadArticleState(t, ctx, d, otherFutureID); state.isRead {
			t.Error("MarkStreamReadAll(feed) marked an article in another feed")
		}
	})

	t.Run("topic", func(t *testing.T) {
		d := db.NewTestDB(t)
		svc := service.NewMutationService(d, nil)

		feedID := insertFeed(t, ctx, d, "https://mark-all-topic.example/feed")
		topicID := insertTopic(t, ctx, d, "mark-all-topic")
		now := time.Now().UTC()
		directID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-topic-direct", publishedAt: now.Add(-time.Hour), isRead: false})
		taggedFutureID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-topic-tagged-future", publishedAt: now.Add(time.Hour), isRead: false})
		untaggedFutureID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-topic-untagged-future", publishedAt: now.Add(2 * time.Hour), isRead: false})
		unrelatedFutureID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-topic-unrelated-future", publishedAt: now.Add(time.Hour), isRead: false})
		readID := insertArticle(t, ctx, d, feedID,
			articleSeed{guid: "mark-all-topic-read", publishedAt: now.Add(-time.Hour), isRead: true})
		for _, id := range []int64{directID, taggedFutureID, readID} {
			assignTopic(t, ctx, d, id, topicID)
		}
		insertCluster(t, ctx, d, []int64{taggedFutureID, untaggedFutureID})
		insertCluster(t, ctx, d, []int64{unrelatedFutureID})

		got, err := svc.MarkStreamReadAll(ctx, "topic", topicID)
		if err != nil {
			t.Fatalf("MarkStreamReadAll(topic): %v", err)
		}
		want := []int64{directID, taggedFutureID, untaggedFutureID}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("MarkStreamReadAll(topic) ids = %v, want %v", got, want)
		}
		if slices.Contains(got, readID) {
			t.Errorf("MarkStreamReadAll(topic) ids include already-read article %d", readID)
		}
		for _, id := range want {
			if state := loadArticleState(t, ctx, d, id); !state.isRead {
				t.Errorf("article %d is_read = false after MarkStreamReadAll(topic), want true", id)
			}
		}
		if state := loadArticleState(t, ctx, d, readID); !state.isRead {
			t.Error("MarkStreamReadAll(topic) changed an already-read article")
		}
		if state := loadArticleState(t, ctx, d, unrelatedFutureID); state.isRead {
			t.Error("MarkStreamReadAll(topic) marked an article outside the topic")
		}
	})

	t.Run("all", func(t *testing.T) {
		d := db.NewTestDB(t)
		svc := service.NewMutationService(d, nil)

		feedA := insertFeed(t, ctx, d, "https://mark-all-scope-a.example/feed")
		feedB := insertFeed(t, ctx, d, "https://mark-all-scope-b.example/feed")
		now := time.Now().UTC()
		aPastID := insertArticle(t, ctx, d, feedA,
			articleSeed{guid: "mark-all-scope-a-past", publishedAt: now.Add(-time.Hour), isRead: false})
		aFutureID := insertArticle(t, ctx, d, feedA,
			articleSeed{guid: "mark-all-scope-a-future", publishedAt: now.Add(time.Hour), isRead: false})
		bPastID := insertArticle(t, ctx, d, feedB,
			articleSeed{guid: "mark-all-scope-b-past", publishedAt: now.Add(-2 * time.Hour), isRead: false})
		bFutureID := insertArticle(t, ctx, d, feedB,
			articleSeed{guid: "mark-all-scope-b-future", publishedAt: now.Add(2 * time.Hour), isRead: false})
		readID := insertArticle(t, ctx, d, feedA,
			articleSeed{guid: "mark-all-scope-read", publishedAt: now.Add(-time.Hour), isRead: true})

		got, err := svc.MarkStreamReadAll(ctx, "all", 0)
		if err != nil {
			t.Fatalf("MarkStreamReadAll(all): %v", err)
		}
		want := []int64{aPastID, aFutureID, bPastID, bFutureID}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("MarkStreamReadAll(all) ids = %v, want %v", got, want)
		}
		if slices.Contains(got, readID) {
			t.Errorf("MarkStreamReadAll(all) ids include already-read article %d", readID)
		}
		for _, id := range want {
			if state := loadArticleState(t, ctx, d, id); !state.isRead {
				t.Errorf("article %d is_read = false after MarkStreamReadAll(all), want true", id)
			}
		}
		if state := loadArticleState(t, ctx, d, readID); !state.isRead {
			t.Error("MarkStreamReadAll(all) changed an already-read article")
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		d := db.NewTestDB(t)
		svc := service.NewMutationService(d, nil)

		invalidScopes := []struct {
			name    string
			scope   string
			scopeID int64
		}{
			{name: "saved is not markable", scope: "saved", scopeID: 1},
			{name: "unknown scope", scope: "bogus", scopeID: 1},
			{name: "topic without a scope id", scope: "topic", scopeID: 0},
			{name: "feed without a scope id", scope: "feed", scopeID: 0},
			{name: "feed with a negative scope id", scope: "feed", scopeID: -3},
		}
		for _, tc := range invalidScopes {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := svc.MarkStreamReadAll(ctx, tc.scope, tc.scopeID); !errors.Is(err, service.ErrInvalidInput) {
					t.Fatalf("MarkStreamReadAll(%q, %d) error = %v, want ErrInvalidInput", tc.scope, tc.scopeID, err)
				}
			})
		}
	})
}

type recordingRanker struct {
	store        *db.DB
	dimArticleID int64
	calls        int
	failWith     error
}

var _ model.ScoreRecomputer = (*recordingRanker)(nil)

func (r *recordingRanker) RecomputeRecent(ctx context.Context) error {
	r.calls++
	if r.failWith != nil {
		return r.failWith
	}
	if r.dimArticleID == 0 {
		return nil
	}
	if _, err := r.store.Exec(ctx, `
		INSERT INTO article_scores (article_id, is_dimmed)
		VALUES (?, EXISTS (
			SELECT 1 FROM feedback
			WHERE target_type = 'article' AND target_id = ? AND value = -1
		))
		ON CONFLICT (article_id) DO UPDATE
		SET is_dimmed = EXCLUDED.is_dimmed, updated_at = ?`,
		r.dimArticleID, r.dimArticleID, db.Now()); err != nil {
		return fmt.Errorf("recompute article score: %w", err)
	}
	return nil
}

func TestSetFeedbackUpsertClearAndSoftDim(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d := db.NewTestDB(t)

	feedID := insertFeed(t, ctx, d, "https://feedback.example/feed")
	articleID := insertArticle(t, ctx, d, feedID,
		articleSeed{guid: "feedback-article", publishedAt: time.Now().UTC().Add(-time.Hour), isRead: false})
	memberID := insertArticle(t, ctx, d, feedID,
		articleSeed{guid: "feedback-cluster-member", publishedAt: time.Now().UTC().Add(-time.Hour), isRead: false})
	clusterID := insertCluster(t, ctx, d, []int64{memberID})
	topicID := insertTopic(t, ctx, d, "feedback-topic")

	errRankerDown := errors.New("ranker down")
	ranker := &recordingRanker{store: d, dimArticleID: articleID}
	svc := service.NewMutationService(d, ranker)

	assertCalls := func(want int) {
		t.Helper()
		if ranker.calls != want {
			t.Fatalf("ranker calls = %d, want %d", ranker.calls, want)
		}
	}

	isDimmed, err := svc.SetFeedback(ctx, "article", articleID, -1)
	if err != nil {
		t.Fatalf("SetFeedback(article, -1): %v", err)
	}
	if !isDimmed {
		t.Error("SetFeedback(article, -1) isDimmed = false, want true")
	}
	assertCalls(1)
	if value, ok := feedbackValue(t, ctx, d, "article", articleID); !ok || value != -1 {
		t.Errorf("article feedback = (%d, %t), want (-1, true)", value, ok)
	}
	if state := loadArticleState(t, ctx, d, articleID); state.isRead {
		t.Error("SetFeedback(article, -1) set articles.is_read = true, want it untouched")
	}

	isDimmed, err = svc.SetFeedback(ctx, "article", articleID, 0)
	if err != nil {
		t.Fatalf("SetFeedback(article, 0): %v", err)
	}
	if isDimmed {
		t.Error("SetFeedback(article, 0) isDimmed = true, want false after score dimming clears")
	}
	assertCalls(2)
	if _, ok := feedbackValue(t, ctx, d, "article", articleID); ok {
		t.Error("SetFeedback(article, 0) left the feedback row in place, want it deleted")
	}
	if state := loadArticleState(t, ctx, d, articleID); state.isRead {
		t.Error("SetFeedback(article, 0) set articles.is_read = true, want it untouched")
	}

	isDimmed, err = svc.SetFeedback(ctx, "cluster", clusterID, -1)
	if err != nil {
		t.Fatalf("SetFeedback(cluster, -1): %v", err)
	}
	if !isDimmed {
		t.Error("SetFeedback(cluster, -1) isDimmed = false, want true from explicit cluster feedback")
	}
	assertCalls(3)
	if value, ok := feedbackValue(t, ctx, d, "cluster", clusterID); !ok || value != -1 {
		t.Errorf("cluster feedback = (%d, %t), want (-1, true)", value, ok)
	}
	if state := loadArticleState(t, ctx, d, memberID); state.isRead {
		t.Error("SetFeedback(cluster, -1) set a member articles.is_read = true, want it untouched")
	}

	isDimmed, err = svc.SetFeedback(ctx, "cluster", clusterID, 0)
	if err != nil {
		t.Fatalf("SetFeedback(cluster, 0): %v", err)
	}
	if isDimmed {
		t.Error("SetFeedback(cluster, 0) isDimmed = true, want false with no remaining dimming")
	}
	assertCalls(4)
	if _, ok := feedbackValue(t, ctx, d, "cluster", clusterID); ok {
		t.Error("SetFeedback(cluster, 0) left the feedback row in place, want it deleted")
	}

	isDimmed, err = svc.SetFeedback(ctx, "article", memberID, -1)
	if err != nil {
		t.Fatalf("SetFeedback(member article, -1): %v", err)
	}
	if !isDimmed {
		t.Error("SetFeedback(member article, -1) isDimmed = false, want true")
	}
	assertCalls(5)

	// A cluster with an article whose explicit feedback is -1 must stay dimmed
	// even when the cluster itself has no feedback row.
	isDimmed, err = svc.SetFeedback(ctx, "cluster", clusterID, 0)
	if err != nil {
		t.Fatalf("SetFeedback(cluster, 0) with dimmed member: %v", err)
	}
	if !isDimmed {
		t.Error("cluster isDimmed = false with a member article feedback of -1, want true")
	}
	assertCalls(6)

	// Topic dimming works without a ranker, and value 0 clears it.
	plain := service.NewMutationService(d, nil)
	isDimmed, err = plain.SetFeedback(ctx, "topic", topicID, -1)
	if err != nil {
		t.Fatalf("SetFeedback(topic, -1) without ranker: %v", err)
	}
	if !isDimmed {
		t.Error("SetFeedback(topic, -1) isDimmed = false, want true")
	}
	isDimmed, err = plain.SetFeedback(ctx, "topic", topicID, 0)
	if err != nil {
		t.Fatalf("SetFeedback(topic, 0) without ranker: %v", err)
	}
	if isDimmed {
		t.Error("SetFeedback(topic, 0) isDimmed = true, want false")
	}

	invalidInputs := []struct {
		name       string
		targetType string
		targetID   int64
		value      int
	}{
		{name: "value above range", targetType: "article", targetID: articleID, value: 2},
		{name: "value below range", targetType: "article", targetID: articleID, value: -2},
		{name: "unsupported target type", targetType: "feed", targetID: articleID, value: 1},
		{name: "empty target type", targetType: "", targetID: articleID, value: 1},
	}
	for _, tc := range invalidInputs {
		t.Run(tc.name, func(t *testing.T) {
			isDimmed, err := svc.SetFeedback(ctx, tc.targetType, tc.targetID, tc.value)
			if !errors.Is(err, service.ErrInvalidInput) {
				t.Fatalf("SetFeedback(%q, %d, %d) error = %v, want ErrInvalidInput", tc.targetType, tc.targetID, tc.value, err)
			}
			if isDimmed {
				t.Error("invalid SetFeedback returned isDimmed = true, want false")
			}
		})
	}
	assertCalls(6)

	missingTargets := []struct {
		name       string
		targetType string
	}{
		{name: "article", targetType: "article"},
		{name: "cluster", targetType: "cluster"},
		{name: "topic", targetType: "topic"},
	}
	for _, tc := range missingTargets {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.SetFeedback(ctx, tc.targetType, int64(1)<<62, -1); !errors.Is(err, service.ErrNotFound) {
				t.Fatalf("SetFeedback(missing %s) error = %v, want ErrNotFound", tc.targetType, err)
			}
		})
	}
	assertCalls(6)

	ranker.failWith = errRankerDown
	isDimmed, err = svc.SetFeedback(ctx, "article", articleID, 1)
	if err == nil {
		t.Fatal("SetFeedback with failing ranker returned nil error")
	}
	if !errors.Is(err, errRankerDown) {
		t.Errorf("SetFeedback with failing ranker error = %v, want it to wrap %v", err, errRankerDown)
	}
	if isDimmed {
		t.Error("SetFeedback with failing ranker isDimmed = true, want false")
	}

	// An article with neither a score row nor feedback is not dimmed.
	freshID := insertArticle(t, ctx, d, feedID,
		articleSeed{guid: "feedback-fresh", publishedAt: time.Now().UTC().Add(-time.Hour), isRead: false})
	isDimmed, err = plain.SetFeedback(ctx, "article", freshID, 0)
	if err != nil {
		t.Fatalf("SetFeedback(fresh article, 0): %v", err)
	}
	if isDimmed {
		t.Error("SetFeedback(fresh article, 0) isDimmed = true, want false with no score or feedback rows")
	}

	// A dimmed member article_scores row dims its cluster.
	if _, err := plain.SetFeedback(ctx, "article", memberID, 0); err != nil {
		t.Fatalf("SetFeedback(member article, 0): %v", err)
	}
	if _, err := d.Exec(ctx, `
		INSERT INTO article_scores (article_id, is_dimmed) VALUES (?, true)
		ON CONFLICT (article_id) DO UPDATE SET is_dimmed = true, updated_at = ?`,
		memberID, db.Now()); err != nil {
		t.Fatalf("dim member article score: %v", err)
	}
	isDimmed, err = plain.SetFeedback(ctx, "cluster", clusterID, 0)
	if err != nil {
		t.Fatalf("SetFeedback(cluster, 0) with dimmed member score: %v", err)
	}
	if !isDimmed {
		t.Error("cluster isDimmed = false with a dimmed member article score, want true")
	}
}

func TestSetArticleReadAndSaved(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d := db.NewTestDB(t)
	svc := service.NewMutationService(d, nil)

	feedID := insertFeed(t, ctx, d, "https://article-state.example/feed")
	firstID := insertArticle(t, ctx, d, feedID,
		articleSeed{guid: "state-a", publishedAt: time.Now().UTC().Add(-time.Hour), isRead: false})
	secondID := insertArticle(t, ctx, d, feedID,
		articleSeed{guid: "state-b", publishedAt: time.Now().UTC().Add(-time.Hour), isRead: false})
	untouchedID := insertArticle(t, ctx, d, feedID,
		articleSeed{guid: "state-c", publishedAt: time.Now().UTC().Add(-time.Hour), isRead: false})

	if _, err := d.Exec(ctx,
		`UPDATE articles SET state_updated_at = ? WHERE id = ?`,
		db.FormatTime(time.Now().UTC().Add(-time.Hour)), firstID); err != nil {
		t.Fatalf("age state_updated_at: %v", err)
	}
	before := loadArticleState(t, ctx, d, firstID).stateUpdatedAt

	if err := svc.SetArticleRead(ctx, firstID, true); err != nil {
		t.Fatalf("SetArticleRead(true): %v", err)
	}
	state := loadArticleState(t, ctx, d, firstID)
	if !state.isRead {
		t.Error("SetArticleRead(true) left is_read = false")
	}
	if state.readAt == nil {
		t.Error("SetArticleRead(true) left read_at = NULL")
	}
	if !state.stateUpdatedAt.After(before) {
		t.Errorf("SetArticleRead(true) state_updated_at = %v, want after %v", state.stateUpdatedAt, before)
	}

	if err := svc.SetArticleSaved(ctx, firstID, true); err != nil {
		t.Fatalf("SetArticleSaved(true): %v", err)
	}
	state = loadArticleState(t, ctx, d, firstID)
	if !state.isSaved {
		t.Error("SetArticleSaved(true) left is_saved = false")
	}
	if state.savedAt == nil {
		t.Error("SetArticleSaved(true) left saved_at = NULL")
	}
	if !state.isRead {
		t.Error("SetArticleSaved(true) cleared is_read, want it untouched")
	}

	if err := svc.SetArticleSaved(ctx, firstID, false); err != nil {
		t.Fatalf("SetArticleSaved(false): %v", err)
	}
	state = loadArticleState(t, ctx, d, firstID)
	if state.isSaved {
		t.Error("SetArticleSaved(false) left is_saved = true")
	}
	if state.savedAt != nil {
		t.Error("SetArticleSaved(false) left saved_at set")
	}
	if !state.isRead {
		t.Error("SetArticleSaved(false) cleared is_read, want it untouched")
	}

	if err := svc.SetArticleSaved(ctx, secondID, true); err != nil {
		t.Fatalf("SetArticleSaved(second, true): %v", err)
	}
	if err := svc.SetArticleRead(ctx, secondID, true); err != nil {
		t.Fatalf("SetArticleRead(second, true): %v", err)
	}
	if err := svc.SetArticleRead(ctx, secondID, false); err != nil {
		t.Fatalf("SetArticleRead(second, false): %v", err)
	}
	state = loadArticleState(t, ctx, d, secondID)
	if state.isRead {
		t.Error("SetArticleRead(false) left is_read = true")
	}
	if state.readAt != nil {
		t.Error("SetArticleRead(false) left read_at set")
	}
	if !state.isSaved {
		t.Error("SetArticleRead(false) cleared is_saved, want it untouched")
	}

	missingID := int64(1) << 62
	if err := svc.SetArticleRead(ctx, missingID, true); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("SetArticleRead(missing) error = %v, want ErrNotFound", err)
	}
	if err := svc.SetArticleSaved(ctx, missingID, true); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("SetArticleSaved(missing) error = %v, want ErrNotFound", err)
	}

	if count, err := svc.SetArticlesReadBulk(ctx, nil, true); err != nil || count != 0 {
		t.Errorf("SetArticlesReadBulk(nil) = (%d, %v), want (0, nil)", count, err)
	}
	if count, err := svc.SetArticlesReadBulk(ctx, []int64{}, true); err != nil || count != 0 {
		t.Errorf("SetArticlesReadBulk(empty) = (%d, %v), want (0, nil)", count, err)
	}

	count, err := svc.SetArticlesReadBulk(ctx, []int64{firstID, secondID}, true)
	if err != nil {
		t.Fatalf("SetArticlesReadBulk(both, true): %v", err)
	}
	if count != 2 {
		t.Fatalf("SetArticlesReadBulk(both, true) affected %d articles, want 2", count)
	}
	if state := loadArticleState(t, ctx, d, firstID); !state.isRead {
		t.Error("SetArticlesReadBulk(both, true) left the first article unread")
	}
	if state := loadArticleState(t, ctx, d, secondID); !state.isRead {
		t.Error("SetArticlesReadBulk(both, true) left the second article unread")
	}
	if state := loadArticleState(t, ctx, d, untouchedID); state.isRead {
		t.Error("SetArticlesReadBulk(both, true) marked an article outside the id list")
	}

	count, err = svc.SetArticlesReadBulk(ctx, []int64{firstID}, false)
	if err != nil {
		t.Fatalf("SetArticlesReadBulk(one, false): %v", err)
	}
	if count != 1 {
		t.Fatalf("SetArticlesReadBulk(one, false) affected %d articles, want 1", count)
	}
	state = loadArticleState(t, ctx, d, firstID)
	if state.isRead {
		t.Error("SetArticlesReadBulk(one, false) left the article read")
	}
	if state.readAt != nil {
		t.Error("SetArticlesReadBulk(one, false) left read_at set")
	}
	if state := loadArticleState(t, ctx, d, secondID); !state.isRead {
		t.Error("SetArticlesReadBulk(one, false) changed an article outside the id list")
	}
}

// TestMarkStreamReadNeverMarksManualFeed proves mark-all-as-read skips
// read-it-later bookmarks in the all, topic, and feed scopes.
func TestMarkStreamReadNeverMarksManualFeed(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()

	d := db.NewTestDB(t)
	svc := service.NewMutationService(d, nil)
	rssFeed := insertFeed(t, ctx, d, "https://mark.example/rss")
	var manualFeed int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&manualFeed); err != nil {
		t.Fatalf("load manual feed: %v", err)
	}
	topicID := insertTopic(t, ctx, d, "manual-skip")
	now := time.Now().UTC()

	rssTopic := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-topic", publishedAt: now.Add(-time.Hour)})
	rssAll := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-all", publishedAt: now.Add(-2 * time.Hour)})
	assignTopic(t, ctx, d, rssTopic, topicID)
	manualAt := now.Add(-30 * time.Minute)
	manual := seedSavedArticle(t, d, manualFeed, "Manual bookmark", now.Add(-3*time.Hour),
		false, true, &manualAt, `null`, "ok", "<p>bookmark</p>")
	assignTopic(t, ctx, d, manual, topicID)

	ids, err := svc.MarkStreamReadAll(ctx, "topic", topicID)
	if err != nil {
		t.Fatalf("MarkStreamReadAll(topic): %v", err)
	}
	if !slices.Equal(ids, []int64{rssTopic}) {
		t.Errorf("topic marked ids = %v, want [%d]", ids, rssTopic)
	}
	if loadArticleState(t, ctx, d, manual).isRead {
		t.Error("topic mark-all marked the manual bookmark read")
	}

	ids, err = svc.MarkStreamReadAll(ctx, "feed", manualFeed)
	if err != nil {
		t.Fatalf("MarkStreamReadAll(manual feed): %v", err)
	}
	if len(ids) != 0 {
		t.Errorf("manual feed marked ids = %v, want none", ids)
	}

	ids, err = svc.MarkStreamReadAll(ctx, "all", 0)
	if err != nil {
		t.Fatalf("MarkStreamReadAll(all): %v", err)
	}
	if !slices.Equal(ids, []int64{rssAll}) {
		t.Errorf("all marked ids = %v, want [%d]", ids, rssAll)
	}
	if loadArticleState(t, ctx, d, manual).isRead {
		t.Error("all mark-all marked the manual bookmark read")
	}

	ids, err = svc.MarkStreamRead(ctx, "all", 0, time.Time{})
	if err != nil {
		t.Fatalf("MarkStreamRead(all): %v", err)
	}
	if len(ids) != 0 {
		t.Errorf("second all mark marked ids = %v, want none", ids)
	}

	before := now.Add(time.Hour)
	for _, scope := range []struct {
		name  string
		scope string
		id    int64
	}{
		{"topic", "topic", topicID},
		{"feed", "feed", manualFeed},
		{"all", "all", 0},
	} {
		t.Run("MarkStreamRead "+scope.name, func(t *testing.T) {
			ids, err := svc.MarkStreamRead(ctx, scope.scope, scope.id, before)
			if err != nil {
				t.Fatalf("MarkStreamRead(%s): %v", scope.scope, err)
			}
			if len(ids) != 0 {
				t.Errorf("MarkStreamRead(%s) marked ids = %v, want none", scope.scope, ids)
			}
			if loadArticleState(t, ctx, d, manual).isRead {
				t.Errorf("MarkStreamRead(%s) marked the manual bookmark read", scope.scope)
			}
		})
	}
}

// TestSetArticleSavedDeletesManualRows proves unsaving a manual bookmark
// removes it, while unsaving a subscribed-feed article only clears state.
func TestSetArticleSavedDeletesManualRows(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()

	d := db.NewTestDB(t)
	svc := service.NewMutationService(d, nil)
	rssFeed := insertFeed(t, ctx, d, "https://unsave.example/rss")
	var manualFeed int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&manualFeed); err != nil {
		t.Fatalf("load manual feed: %v", err)
	}
	now := time.Now().UTC()

	manual := seedSavedArticle(t, d, manualFeed, "Manual unsave", now.Add(-time.Hour),
		false, true, &now, `{"note":"keep"}`, "ok", "<p>manual</p>")
	if err := svc.SetArticleSaved(ctx, manual, false); err != nil {
		t.Fatalf("SetArticleSaved(manual, false): %v", err)
	}
	var count int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, manual).Scan(&count); err != nil {
		t.Fatalf("count manual row: %v", err)
	}
	if count != 0 {
		t.Errorf("manual article row count = %d, want 0 after unsave", count)
	}

	rss := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-saved", publishedAt: now.Add(-time.Hour)})
	if err := svc.SetArticleSaved(ctx, rss, true); err != nil {
		t.Fatalf("SetArticleSaved(rss, true): %v", err)
	}
	if err := svc.SetArticleSaved(ctx, rss, false); err != nil {
		t.Fatalf("SetArticleSaved(rss, false): %v", err)
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM articles WHERE id = ?`, rss).Scan(&count); err != nil {
		t.Fatalf("count rss row: %v", err)
	}
	if count != 1 {
		t.Fatalf("rss article row count = %d, want 1", count)
	}
	state := loadArticleState(t, ctx, d, rss)
	if state.isSaved || state.savedAt != nil {
		t.Errorf("rss unsave left saved=%v savedAt=%v, want false/nil", state.isSaved, state.savedAt)
	}

	if err := svc.SetArticleSaved(ctx, 99999999, false); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("SetArticleSaved(missing) error = %v, want ErrNotFound", err)
	}
}

func TestMarkStreamReadPerPlatformSocialLinkFeed(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d := db.NewTestDB(t)
	socialSvc := service.NewSocialService(d, nil, nil, false)
	mutSvc := service.NewMutationService(d, nil)

	var xFeedID, manualFeedID int64
	tx, err := d.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if xFeedID, err = socialSvc.EnsurePlatformLinkFeedTx(ctx, tx, "x"); err != nil {
		t.Fatalf("ensure x feed: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit tx: %v", err)
	}
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&manualFeedID); err != nil {
		t.Fatalf("load manual feed: %v", err)
	}
	rssFeed := insertFeed(t, ctx, d, "https://techmeme.example/rss")

	before := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	past := before.Add(-time.Hour)
	future := before.Add(time.Hour)

	xPromoted := insertArticle(t, ctx, d, xFeedID, articleSeed{guid: "x-promoted", publishedAt: past, isRead: false})
	xPromotedFuture := insertArticle(t, ctx, d, xFeedID, articleSeed{guid: "x-future", publishedAt: future, isRead: false})
	xPromotedRead := insertArticle(t, ctx, d, xFeedID, articleSeed{guid: "x-read", publishedAt: past, isRead: true})
	rssXLinked := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-x-linked", publishedAt: past, isRead: false})
	rssXQuoteLinked := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-x-quote", publishedAt: past, isRead: false})
	rssXMuted := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-x-muted", publishedAt: past, isRead: false})
	rssXBacklink := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-x-backlink", publishedAt: past, isRead: false})
	rssXSemantic := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-x-semantic", publishedAt: past, isRead: false})
	rssPlain := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "rss-plain", publishedAt: past, isRead: false})
	manualXLinked := insertArticle(t, ctx, d, manualFeedID, articleSeed{guid: "manual-x-linked", publishedAt: past, isRead: false})

	var acctActive, acctMuted int64
	_ = d.WriteQueryRow(ctx, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted) VALUES ('x', 'x1', 'alice', 0, 0) RETURNING id`).Scan(&acctActive)
	_ = d.WriteQueryRow(ctx, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted) VALUES ('x', 'xm', 'mutedx', 1, 1) RETURNING id`).Scan(&acctMuted)

	var pActive, pMuted, pBacklink int64
	_ = d.WriteQueryRow(ctx, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at) VALUES ('x', 'p1', ?, 'https://x.com/alice/status/1', 'Check this out', 'timeline', ?) RETURNING id`, acctActive, db.FormatTime(past)).Scan(&pActive)
	_ = d.WriteQueryRow(ctx, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at) VALUES ('x', 'pm', ?, 'https://x.com/mutedx/status/2', 'Muted share', 'timeline', ?) RETURNING id`, acctMuted, db.FormatTime(past)).Scan(&pMuted)
	_ = d.WriteQueryRow(ctx, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at) VALUES ('x', 'pb', ?, 'https://x.com/alice/status/3', 'Backlink share', 'backlink', ?) RETURNING id`, acctActive, db.FormatTime(past)).Scan(&pBacklink)

	if _, err := d.Exec(ctx, `INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind) VALUES
		(?, ?, 'https://example.com/rss-x-linked', 'link'),
		(?, ?, 'https://example.com/rss-x-quote', 'quote_link'),
		(?, ?, 'https://example.com/manual-x-linked', 'link'),
		(?, ?, 'https://example.com/rss-x-muted', 'link'),
		(?, ?, 'https://example.com/rss-x-backlink', 'link'),
		(?, ?, 'https://example.com/rss-x-semantic', 'semantic')`,
		pActive, rssXLinked, pActive, rssXQuoteLinked, pActive, manualXLinked, pMuted, rssXMuted, pBacklink, rssXBacklink, pActive, rssXSemantic); err != nil {
		t.Fatalf("seed social attachments: %v", err)
	}

	got, err := mutSvc.MarkStreamRead(ctx, "feed", xFeedID, before)
	if err != nil {
		t.Fatalf("MarkStreamRead(xFeedID): %v", err)
	}
	want := []int64{xPromoted, rssXLinked, rssXQuoteLinked}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("MarkStreamRead(xFeedID) ids = %v, want %v", got, want)
	}
	for _, id := range want {
		if st := loadArticleState(t, ctx, d, id); !st.isRead || st.readAt == nil {
			t.Errorf("article %d state = (is_read=%v, read_at=%v), want read globally", id, st.isRead, st.readAt)
		}
	}
	for _, id := range []int64{xPromotedFuture, rssXMuted, rssXBacklink, rssXSemantic, rssPlain, manualXLinked} {
		if st := loadArticleState(t, ctx, d, id); st.isRead {
			t.Errorf("article %d was unexpectedly marked read", id)
		}
	}
	if st := loadArticleState(t, ctx, d, xPromotedRead); !st.isRead {
		t.Error("already-read promoted article became unread")
	}

	allGot, err := mutSvc.MarkStreamReadAll(ctx, "feed", xFeedID)
	if err != nil {
		t.Fatalf("MarkStreamReadAll(xFeedID): %v", err)
	}
	if !slices.Equal(allGot, []int64{xPromotedFuture}) {
		t.Fatalf("MarkStreamReadAll(xFeedID) ids = %v, want [%d]", allGot, xPromotedFuture)
	}
	if st := loadArticleState(t, ctx, d, xPromotedFuture); !st.isRead {
		t.Error("future promoted article still unread after MarkStreamReadAll")
	}
}

// TestMarkStreamReadSocialScope proves the social stream scope marks social
// feed articles, socially attached articles, and every member of a social
// story cluster, while skipping muted, backlink-only, unrelated, manual, and
// future-dated articles.
func TestMarkStreamReadSocialScope(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d := db.NewTestDB(t)
	svc := service.NewMutationService(d, nil)
	streamSvc := service.NewStreamService(d)

	now := time.Now().UTC()
	before := now.Add(-time.Minute)
	past := before.Add(-time.Hour)
	future := now.Add(time.Hour)

	rssFeed := insertFeed(t, ctx, d, "https://social-scope.example/feed")
	xFeed := insertID(t, d, `INSERT INTO feeds (kind, url, title, paused) VALUES ('social', 'edition://social-links/x', 'X Links', 1) RETURNING id`)
	var legacyFeed, manualFeed int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE url = 'edition://social-links'`).Scan(&legacyFeed); err != nil {
		t.Fatalf("load legacy social feed: %v", err)
	}
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&manualFeed); err != nil {
		t.Fatalf("load manual feed: %v", err)
	}

	xArticle := insertArticle(t, ctx, d, xFeed, articleSeed{guid: "social-x", publishedAt: past})
	legacyArticle := insertArticle(t, ctx, d, legacyFeed, articleSeed{guid: "social-legacy", publishedAt: past})
	followedArticle := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "social-followed", publishedAt: past})
	unfollowedLinkArticle := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "social-unfollowed-link", publishedAt: past})
	clusterAttachedArticle := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "social-cluster-attached", publishedAt: past})
	clusterSiblingArticle := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "social-cluster-sibling", publishedAt: past})
	futureArticle := insertArticle(t, ctx, d, xFeed, articleSeed{guid: "social-future", publishedAt: future})
	backlinkArticle := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "social-backlink", publishedAt: past})
	mutedArticle := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "social-muted", publishedAt: past})
	unrelatedArticle := insertArticle(t, ctx, d, rssFeed, articleSeed{guid: "social-unrelated", publishedAt: past})
	manualArticle := seedSavedArticle(t, d, manualFeed, "Social Scope Manual", past, false, true, &now, `null`, "ok", "<p>manual</p>")
	insertCluster(t, ctx, d, []int64{clusterAttachedArticle, clusterSiblingArticle})

	followedAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted) VALUES ('bluesky', 'did:followed', 'followed.example', 1, 0) RETURNING id`)
	unfollowedAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted) VALUES ('bluesky', 'did:unfollowed', 'unfollowed.example', 0, 0) RETURNING id`)
	mutedAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted) VALUES ('bluesky', 'did:muted', 'muted.example', 1, 1) RETURNING id`)
	backlinkAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed, muted) VALUES ('bluesky', 'did:backlink', 'backlink.example', 0, 0) RETURNING id`)

	followedPost := insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at) VALUES ('bluesky', 'post:followed', ?, 'https://bsky.app/profile/followed.example/post/1', 'Followed share', 'timeline', ?) RETURNING id`, followedAccount, db.FormatTime(past))
	unfollowedPost := insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at) VALUES ('bluesky', 'post:unfollowed', ?, 'https://bsky.app/profile/unfollowed.example/post/1', 'Feedback bookmark', 'timeline', ?) RETURNING id`, unfollowedAccount, db.FormatTime(past))
	mutedPost := insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at) VALUES ('bluesky', 'post:muted', ?, 'https://bsky.app/profile/muted.example/post/1', 'Muted share', 'timeline', ?) RETURNING id`, mutedAccount, db.FormatTime(past))
	backlinkPost := insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, ingest_origin, posted_at) VALUES ('bluesky', 'post:backlink', ?, 'https://bsky.app/profile/backlink.example/post/1', 'Backlink share', 'backlink', ?) RETURNING id`, backlinkAccount, db.FormatTime(past))

	if _, err := d.Exec(ctx, `INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind) VALUES
		(?, ?, 'https://social-scope.example/followed', 'link'),
		(?, ?, 'https://social-scope.example/cluster-attached', 'link'),
		(?, ?, 'https://social-scope.example/unfollowed-link', 'link'),
		(?, ?, 'https://social-scope.example/muted', 'link'),
		(?, ?, 'https://social-scope.example/backlink', 'link')`,
		followedPost, followedArticle,
		followedPost, clusterAttachedArticle,
		unfollowedPost, unfollowedLinkArticle,
		mutedPost, mutedArticle,
		backlinkPost, backlinkArticle); err != nil {
		t.Fatalf("seed social attachments: %v", err)
	}

	sidebarBefore, err := streamSvc.GetSidebar(ctx)
	if err != nil {
		t.Fatalf("GetSidebar before: %v", err)
	}
	if sidebarBefore.SocialUnread != 6 {
		t.Fatalf("SocialUnread before = %d, want 6", sidebarBefore.SocialUnread)
	}

	want := []int64{xArticle, legacyArticle, followedArticle, unfollowedLinkArticle, clusterAttachedArticle, clusterSiblingArticle}
	slices.Sort(want)
	got, err := svc.MarkStreamRead(ctx, "social", 0, before)
	if err != nil {
		t.Fatalf("MarkStreamRead(social): %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("MarkStreamRead(social) ids = %v, want %v", got, want)
	}
	for _, id := range want {
		state := loadArticleState(t, ctx, d, id)
		if !state.isRead || state.readAt == nil {
			t.Errorf("article %d state = (is_read=%v, read_at=%v), want read with a timestamp", id, state.isRead, state.readAt)
		}
	}
	for _, id := range []int64{backlinkArticle, mutedArticle, unrelatedArticle, manualArticle, futureArticle} {
		state := loadArticleState(t, ctx, d, id)
		if state.isRead {
			t.Errorf("article %d is_read = true after MarkStreamRead(social), want false", id)
		}
		if state.readAt != nil {
			t.Errorf("article %d read_at = %v after MarkStreamRead(social), want NULL", id, state.readAt)
		}
	}
	sidebarAfter, err := streamSvc.GetSidebar(ctx)
	if err != nil {
		t.Fatalf("GetSidebar after: %v", err)
	}
	if sidebarAfter.SocialUnread != 1 {
		t.Errorf("SocialUnread after = %d, want 1 (the future social article)", sidebarAfter.SocialUnread)
	}

	restored, err := svc.SetArticlesReadBulk(ctx, got, false)
	if err != nil {
		t.Fatalf("SetArticlesReadBulk(undo social): %v", err)
	}
	if restored != len(want) {
		t.Fatalf("SetArticlesReadBulk(undo social) restored %d articles, want %d", restored, len(want))
	}
	for _, id := range want {
		state := loadArticleState(t, ctx, d, id)
		if state.isRead || state.readAt != nil {
			t.Errorf("article %d state = (is_read=%v, read_at=%v) after undo, want unread with no timestamp", id, state.isRead, state.readAt)
		}
	}

	allWant := append(slices.Clone(want), futureArticle)
	slices.Sort(allWant)
	allGot, err := svc.MarkStreamReadAll(ctx, "social", 0)
	if err != nil {
		t.Fatalf("MarkStreamReadAll(social): %v", err)
	}
	if !slices.Equal(allGot, allWant) {
		t.Fatalf("MarkStreamReadAll(social) ids = %v, want %v", allGot, allWant)
	}
	for _, id := range allWant {
		if state := loadArticleState(t, ctx, d, id); !state.isRead {
			t.Errorf("article %d is_read = false after MarkStreamReadAll(social), want true", id)
		}
	}
	for _, id := range []int64{backlinkArticle, mutedArticle, unrelatedArticle, manualArticle} {
		if state := loadArticleState(t, ctx, d, id); state.isRead {
			t.Errorf("article %d is_read = true after MarkStreamReadAll(social), want false", id)
		}
	}
	sidebarFinal, err := streamSvc.GetSidebar(ctx)
	if err != nil {
		t.Fatalf("GetSidebar final: %v", err)
	}
	if sidebarFinal.SocialUnread != 0 {
		t.Errorf("SocialUnread after MarkStreamReadAll(social) = %d, want 0", sidebarFinal.SocialUnread)
	}
}
