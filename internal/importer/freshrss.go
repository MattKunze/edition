// Package importer migrates snapshots from external feed readers into Edition.
package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "modernc.org/sqlite"

	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
)

// defaultFreshRSSBatchSize is the number of staged articles copied per batch.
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
func ImportFreshRSS(ctx context.Context, pool *pgxpool.Pool, enqueuer model.JobEnqueuer, opts FreshRSSOptions) (FreshRSSStats, error) {
	var stats FreshRSSStats

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = defaultFreshRSSBatchSize
	}

	sqliteDB, err := sql.Open("sqlite", "file:"+opts.DBPath+"?mode=ro")
	if err != nil {
		return stats, fmt.Errorf("open freshrss database %s: %w", opts.DBPath, err)
	}
	defer sqliteDB.Close()
	sqliteDB.SetMaxOpenConns(1)
	if err := sqliteDB.PingContext(ctx); err != nil {
		return stats, fmt.Errorf("open freshrss database %s: %w", opts.DBPath, err)
	}

	// One Postgres connection carries the whole import because the staging
	// table is session-scoped.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return stats, fmt.Errorf("acquire postgres connection: %w", err)
	}
	defer conn.Release()

	importer := &freshRSSImporter{
		conn:        conn,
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
	conn        *pgxpool.Conn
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
	tx, err := im.conn.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin category transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	ids := make(map[int64]int64)
	for rows.Next() {
		var freshrssID int64
		var name string
		if err := rows.Scan(&freshrssID, &name); err != nil {
			return nil, fmt.Errorf("scan freshrss category: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO categories (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, name,
		); err != nil {
			return nil, fmt.Errorf("upsert category %q: %w", name, err)
		}
		var id int64
		if err := tx.QueryRow(ctx,
			`SELECT id FROM categories WHERE name = $1`, name,
		).Scan(&id); err != nil {
			return nil, fmt.Errorf("look up category %q: %w", name, err)
		}
		ids[freshrssID] = id
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read freshrss categories: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit categories: %w", err)
	}
	return ids, nil
}

// importFeeds upserts every FreshRSS feed into Edition and returns a map from
// FreshRSS feed id to Edition feed id. Feeds that already exist under the same
// URL are reused as they are.
func (im *freshRSSImporter) importFeeds(ctx context.Context, sqliteDB *sql.DB, categoryIDs map[int64]int64) (map[int64]int64, error) {
	rows, err := sqliteDB.QueryContext(ctx,
		`SELECT id, url, category, name, website, description FROM feed`)
	if err != nil {
		return nil, fmt.Errorf("query freshrss feeds: %w", err)
	}
	defer rows.Close()
	tx, err := im.conn.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin feed transaction: %w", err)
	}
	defer tx.Rollback(ctx)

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
			VALUES ('rss', $1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, $6)
			ON CONFLICT (url) DO NOTHING
			RETURNING id`,
			feedURL, name, website.String, description.String, categoryID, freshrssID,
		).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM feeds WHERE url = $1`, feedURL).Scan(&id)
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
	if err := tx.Commit(ctx); err != nil {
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
// through the session's staging table.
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

	if _, err := im.conn.Exec(ctx, createStageTableSQL); err != nil {
		return fmt.Errorf("create freshrss staging table: %w", err)
	}

	batch := make([][]any, 0, batchSize)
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

// stageRow converts one FreshRSS entry into the staging table's column order.
// feedURL is used when the entry carries no link of its own.
func stageRow(entry freshRSSEntry, feedID int64, feedURL string) []any {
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

	return []any{
		feedID, guid, entryURL, feeds.CanonicalizeURL(entryURL),
		feeds.ExtractLinkedURLs(entryURL, contentHTML), title, author, contentHTML,
		contentText, publishedAt, isRead, readAt, isSaved, savedAt, entry.id,
	}
}

const createStageTableSQL = `
CREATE TEMP TABLE IF NOT EXISTS freshrss_import_stage (
	feed_id BIGINT,
	guid TEXT,
	url TEXT,
	canonical_url TEXT,
	linked_urls TEXT[],
	title TEXT,
	author TEXT,
	content_html TEXT,
	content_text TEXT,
	published_at TIMESTAMPTZ,
	is_read BOOLEAN,
	read_at TIMESTAMPTZ,
	is_saved BOOLEAN,
	saved_at TIMESTAMPTZ,
	freshrss_id BIGINT
)`

const insertStagedArticlesSQL = `
INSERT INTO articles (feed_id, guid, url, canonical_url, linked_urls, title, author,
                      content_html, content_text, published_at, is_read, read_at,
                      is_saved, saved_at, freshrss_id, extraction_status)
SELECT feed_id, guid, url, canonical_url, linked_urls, title, author,
       content_html, content_text, published_at, is_read, read_at,
       is_saved, saved_at, freshrss_id, 'none'
FROM freshrss_import_stage
ON CONFLICT (feed_id, guid) DO NOTHING
RETURNING id, content_text, published_at`

// flushBatch copies one batch into the staging table, inserts the new articles,
// and enqueues jobs for those still inside the clustering window.
func (im *freshRSSImporter) flushBatch(ctx context.Context, batch [][]any, stats *FreshRSSStats) error {
	if _, err := im.conn.Exec(ctx, `TRUNCATE freshrss_import_stage`); err != nil {
		return fmt.Errorf("truncate freshrss staging table: %w", err)
	}
	if _, err := im.conn.Conn().CopyFrom(ctx,
		pgx.Identifier{"freshrss_import_stage"},
		[]string{"feed_id", "guid", "url", "canonical_url", "linked_urls", "title", "author",
			"content_html", "content_text", "published_at", "is_read", "read_at",
			"is_saved", "saved_at", "freshrss_id"},
		pgx.CopyFromRows(batch),
	); err != nil {
		return fmt.Errorf("copy freshrss entries into staging: %w", err)
	}

	rows, err := im.conn.Query(ctx, insertStagedArticlesSQL)
	if err != nil {
		return fmt.Errorf("insert staged freshrss articles: %w", err)
	}
	defer rows.Close()

	var inserted []insertedArticle
	for rows.Next() {
		var article insertedArticle
		var contentText *string
		if err := rows.Scan(&article.id, &contentText, &article.publishedAt); err != nil {
			return fmt.Errorf("scan inserted freshrss article: %w", err)
		}
		if contentText != nil {
			article.contentText = *contentText
		}
		inserted = append(inserted, article)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read inserted freshrss articles: %w", err)
	}
	rows.Close()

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
