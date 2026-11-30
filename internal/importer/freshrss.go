// Package importer migrates snapshots from external feed readers into Edition.
package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"net/url"
	"time"

	_ "modernc.org/sqlite"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
)

// defaultFreshRSSBatchSize is the number of articles inserted per batch.
const defaultFreshRSSBatchSize = 2000

// FreshRSSOptions configures a FreshRSS snapshot import. Zero or negative
// BatchSize uses defaultFreshRSSBatchSize; zero or negative ClusterDays
// enqueues no jobs.
type FreshRSSOptions struct {
	// DBPath is the path of FreshRSS's SQLite database.
	DBPath      string
	ClusterDays int
	BatchSize   int
}

// FreshRSSStats counts what an import processed.
type FreshRSSStats struct {
	Categories      int
	Feeds           int
	EntriesRead     int
	EntriesInserted int
	JobsEnqueued    int
}

// ImportFreshRSS copies categories, feeds, entries, and their read and saved
// state from a FreshRSS SQLite snapshot into Edition. Importing the same
// snapshot twice is idempotent: categories and feeds are reused, and an article
// whose (feed, guid) already exists keeps its stored state.
func ImportFreshRSS(ctx context.Context, d *db.DB, enqueuer model.JobEnqueuer, opts FreshRSSOptions) (FreshRSSStats, error) {
	var stats FreshRSSStats

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = defaultFreshRSSBatchSize
	}

	sqliteDB, err := sql.Open("sqlite", "file:"+(&url.URL{Path: opts.DBPath}).EscapedPath()+"?mode=ro")
	if err != nil {
		return stats, fmt.Errorf("open freshrss database %s: %w", opts.DBPath, err)
	}
	defer sqliteDB.Close()
	sqliteDB.SetMaxOpenConns(1)
	if err := sqliteDB.PingContext(ctx); err != nil {
		return stats, fmt.Errorf("open freshrss database %s: %w", opts.DBPath, err)
	}

	importer := &freshRSSImporter{
		db:          d,
		enqueuer:    enqueuer,
		clusterDays: opts.ClusterDays,
		feedURLs:    make(map[int64]string),
	}

	categoryIDs, err := importer.importCategories(ctx, sqliteDB)
	if err != nil {
		return stats, err
	}
	stats.Categories = len(categoryIDs)

	feedIDs, err := importer.importFeeds(ctx, sqliteDB, categoryIDs)
	if err != nil {
		return stats, err
	}
	stats.Feeds = len(feedIDs)

	if err := importer.importEntries(ctx, sqliteDB, feedIDs, batchSize, &stats); err != nil {
		return stats, err
	}
	return stats, nil
}

// freshRSSImporter holds the state shared by the import phases. feedURLs maps
// FreshRSS feed ids to their feed URL for entries with no link of their own.
type freshRSSImporter struct {
	db          *db.DB
	enqueuer    model.JobEnqueuer
	clusterDays int
	feedURLs    map[int64]string
}

// importCategories upserts every FreshRSS category and returns a map from
// FreshRSS category id to Edition category id.
func (im *freshRSSImporter) importCategories(ctx context.Context, sqliteDB *sql.DB) (map[int64]int64, error) {
	rows, err := sqliteDB.QueryContext(ctx, `SELECT id, name FROM category`)
	if err != nil {
		return nil, fmt.Errorf("query freshrss categories: %w", err)
	}
	defer rows.Close()
	tx, err := im.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin category transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ids := make(map[int64]int64)
	for rows.Next() {
		var freshrssID int64
		var name string
		if err := rows.Scan(&freshrssID, &name); err != nil {
			return nil, fmt.Errorf("scan freshrss category: %w", err)
		}
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO categories (name)
			VALUES (?)
			ON CONFLICT (name) DO NOTHING
			RETURNING id`, name,
		).Scan(&id)
		if errors.Is(err, db.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM categories WHERE name = ?`, name).Scan(&id)
		}
		if err != nil {
			return nil, fmt.Errorf("upsert category %q: %w", name, err)
		}
		ids[freshrssID] = id
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read freshrss categories: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit categories: %w", err)
	}
	return ids, nil
}

// importFeeds upserts every FreshRSS feed into Edition and returns a map from
// FreshRSS feed id to Edition feed id. An existing feed under the same URL is
// reused, reactivating the row when it was unsubscribed.
func (im *freshRSSImporter) importFeeds(ctx context.Context, sqliteDB *sql.DB, categoryIDs map[int64]int64) (map[int64]int64, error) {
	rows, err := sqliteDB.QueryContext(ctx,
		`SELECT id, url, category, name, website, description FROM feed`)
	if err != nil {
		return nil, fmt.Errorf("query freshrss feeds: %w", err)
	}
	defer rows.Close()
	tx, err := im.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin feed transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ids := make(map[int64]int64)
	for rows.Next() {
		var freshrssID int64
		var feedURL, name string
		var category sql.NullInt64
		var website, description sql.NullString
		if err := rows.Scan(&freshrssID, &feedURL, &category, &name, &website, &description); err != nil {
			return nil, fmt.Errorf("scan freshrss feed: %w", err)
		}

		var categoryID any
		if category.Valid {
			if id, ok := categoryIDs[category.Int64]; ok {
				categoryID = id
			}
		}

		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO feeds (kind, url, title, site_url, description, category_id, freshrss_id)
			VALUES ('rss', ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?)
			ON CONFLICT (url) DO NOTHING
			RETURNING id`,
			feedURL, name, website.String, description.String, categoryID, freshrssID,
		).Scan(&id)
		if errors.Is(err, db.ErrNoRows) {
			if err = tx.QueryRow(ctx, `SELECT id FROM feeds WHERE url = ?`, feedURL).Scan(&id); err == nil {
				_, err = tx.Exec(ctx, `
					UPDATE feeds
					SET unsubscribed_at = NULL, paused = 0, error_count = 0,
					    last_error = NULL, next_poll_at = NULL,
					    etag = NULL, last_modified = NULL
					WHERE id = ? AND unsubscribed_at IS NOT NULL`, id)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("upsert feed %q: %w", feedURL, err)
		}
		ids[freshrssID] = id
		im.feedURLs[freshrssID] = feedURL
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read freshrss feeds: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit feeds: %w", err)
	}
	return ids, nil
}

// freshRSSEntry is one entry row as stored in FreshRSS's SQLite database.
type freshRSSEntry struct {
	id         int64
	guid       sql.NullString
	title      sql.NullString
	author     sql.NullString
	content    sql.NullString
	link       sql.NullString
	date       sql.NullInt64
	lastSeen   sql.NullInt64
	isRead     sql.NullInt64
	isFavorite sql.NullInt64
	feedID     sql.NullInt64
}

type insertedArticle struct {
	id          int64
	contentText string
	publishedAt time.Time
}

// importEntries streams entries from SQLite and inserts them in batches
// through one write transaction per batch.
func (im *freshRSSImporter) importEntries(ctx context.Context, sqliteDB *sql.DB, feedIDs map[int64]int64, batchSize int, stats *FreshRSSStats) error {
	rows, err := sqliteDB.QueryContext(ctx, `
		SELECT id, guid, title, author, content, link, date, lastSeen,
			is_read, is_favorite, id_feed
		FROM entry
		ORDER BY id`)
	if err != nil {
		return fmt.Errorf("query freshrss entries: %w", err)
	}
	defer rows.Close()

	batch := make([]stagedArticle, 0, batchSize)
	for rows.Next() {
		stats.EntriesRead++
		var entry freshRSSEntry
		if err := rows.Scan(&entry.id, &entry.guid, &entry.title, &entry.author,
			&entry.content, &entry.link, &entry.date, &entry.lastSeen,
			&entry.isRead, &entry.isFavorite, &entry.feedID); err != nil {
			return fmt.Errorf("scan freshrss entry: %w", err)
		}
		feedID, ok := feedIDs[entry.feedID.Int64]
		if !entry.feedID.Valid || !ok {
			// The entry's feed is not part of this snapshot, so the article has
			// no Edition feed to attach to.
			continue
		}
		batch = append(batch, stageRow(entry, feedID, im.feedURLs[entry.feedID.Int64]))
		if len(batch) == batchSize {
			if err := im.flushBatch(ctx, batch, stats); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read freshrss entries: %w", err)
	}
	if len(batch) > 0 {
		if err := im.flushBatch(ctx, batch, stats); err != nil {
			return err
		}
	}
	return nil
}

// stagedArticle holds one FreshRSS entry's article insert arguments plus the
// fields needed to enqueue follow-up jobs after the insert commits.
type stagedArticle struct {
	args        []any
	contentText string
	publishedAt time.Time
}

// stageRow converts one FreshRSS entry into the articles insert's column order.
// feedURL is used when the entry carries no link of its own.
func stageRow(entry freshRSSEntry, feedID int64, feedURL string) stagedArticle {
	title := html.UnescapeString(entry.title.String)
	if title == "" {
		title = "(untitled)"
	}
	contentHTML, contentText := feeds.SanitizeHTML(entry.content.String)
	entryURL := feeds.SafeHTTPURL(entry.link.String)
	if entryURL == "" {
		entryURL = feeds.SafeHTTPURL(feedURL)
	}

	guid := entry.guid.String
	if guid == "" {
		guid = entryURL
	}
	if guid == "" {
		guid = fmt.Sprintf("freshrss:%d", entry.id)
	}

	var publishedAt time.Time
	switch {
	case entry.date.Valid && entry.date.Int64 > 0:
		publishedAt = time.Unix(entry.date.Int64, 0).UTC()
	case entry.lastSeen.Valid && entry.lastSeen.Int64 > 0:
		publishedAt = time.Unix(entry.lastSeen.Int64, 0).UTC()
	default:
		publishedAt = time.Now().UTC()
	}

	isRead := entry.isRead.Valid && entry.isRead.Int64 != 0
	var readAt *time.Time
	if isRead {
		readAt = &publishedAt
	}

	isSaved := entry.isFavorite.Valid && entry.isFavorite.Int64 != 0
	var savedAt *time.Time
	if isSaved {
		savedAt = &publishedAt
	}

	var author *string
	if entry.author.Valid && entry.author.String != "" {
		author = &entry.author.String
	}

	now := db.Now()
	return stagedArticle{
		args: []any{
			feedID, guid, entryURL, feeds.CanonicalizeURL(entryURL),
			db.JSONStrings(feeds.ExtractLinkedURLs(entryURL, contentHTML)),
			title, author, contentHTML, contentText,
			db.FormatTime(publishedAt), now, isRead, db.FormatNullTime(readAt),
			isSaved, db.FormatNullTime(savedAt), now, entry.id,
		},
		contentText: contentText,
		publishedAt: publishedAt,
	}
}

const insertArticleSQL = `
INSERT INTO articles (
    feed_id, guid, url, canonical_url, linked_urls, title, author,
    content_html, content_text, published_at, fetched_at,
    is_read, read_at, is_saved, saved_at, state_updated_at, freshrss_id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (feed_id, guid) DO NOTHING
RETURNING id`

// flushBatch inserts one batch of articles in a single write transaction and
// then enqueues jobs for those still inside the clustering window. Jobs are
// enqueued only after the transaction commits.
func (im *freshRSSImporter) flushBatch(ctx context.Context, batch []stagedArticle, stats *FreshRSSStats) error {
	tx, err := im.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin freshrss article transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(ctx, insertArticleSQL)
	if err != nil {
		return fmt.Errorf("prepare freshrss article insert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	inserted := make([]insertedArticle, 0, len(batch))
	for _, article := range batch {
		var id int64
		err := stmt.QueryRowContext(ctx, article.args...).Scan(&id)
		if errors.Is(err, db.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("insert freshrss article: %w", err)
		}
		inserted = append(inserted, insertedArticle{
			id:          id,
			contentText: article.contentText,
			publishedAt: article.publishedAt,
		})
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit freshrss articles: %w", err)
	}

	stats.EntriesInserted += len(inserted)
	if im.enqueuer == nil || im.clusterDays <= 0 || len(inserted) == 0 {
		return nil
	}

	cutoff := time.Now().Add(-time.Duration(im.clusterDays) * 24 * time.Hour)
	for _, article := range inserted {
		if article.publishedAt.Before(cutoff) {
			continue
		}
		kind := "embed"
		if feeds.ShouldHydrateText(article.contentText) {
			kind = "hydrate"
		}
		payload := map[string]int64{"article_id": article.id}
		if err := im.enqueuer.Enqueue(ctx, kind, fmt.Sprintf("%s:%d", kind, article.id), payload); err != nil {
			return fmt.Errorf("enqueue %s job for article %d: %w", kind, article.id, err)
		}
		stats.JobsEnqueued++
	}
	return nil
}
