// Package db provides Edition's SQLite connection pools, embedded schema
// migrations, an in-process vector index, and per-test database harnesses.
//
// Writes go through a single-connection pool opened with BEGIN IMMEDIATE, so
// SQLite's one-writer rule is enforced in-process. Reads go through a
// separate query-only pool backed by WAL, letting many readers run while a
// write transaction is open.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrNoRows is returned by QueryRow.Scan when no row matched. It aliases
// sql.ErrNoRows so callers can use either name.
var ErrNoRows = sql.ErrNoRows

// Querier is the read surface shared by *DB and *Tx.
type Querier interface {
	Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, query string, args ...any) *sql.Row
}

// Execer is the write surface shared by *DB and *Tx.
type Execer interface {
	Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// DBTX is implemented by both *DB and *Tx. WriteQuery and WriteQueryRow exist
// for INSERT/UPDATE/DELETE ... RETURNING statements, which must run on the
// write pool (the read pool is opened with query_only).
type DBTX interface {
	Querier
	Execer
	WriteQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	WriteQueryRow(ctx context.Context, query string, args ...any) *sql.Row
}

var (
	_ DBTX = (*DB)(nil)
	_ DBTX = (*Tx)(nil)
)

// DB owns the write pool, the read pool, and the process-local vector index.
type DB struct {
	writeDB *sql.DB
	readDB  *sql.DB
	vectors *VectorIndex
	path    string
}

// Open opens path as a SQLite database. The parent directory is created if
// needed. A write pool with one connection and a query-only read pool are
// opened separately so WAL readers never contend with the single writer.
//
// For ":memory:" the read pool shares the write pool: two independent
// in-memory databases would not see each other's tables. Tests use NewTestDB,
// which exercises the real dual-pool WAL setup on a file.
func Open(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("db: empty database path")
	}

	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory %s: %w", dir, err)
			}
		}
	}

	writeDSN := sqliteDSN(path, []string{
		"journal_mode(WAL)",
		"synchronous(NORMAL)",
		"foreign_keys(ON)",
		"busy_timeout(10000)",
		"cache_size(-65536)",
		"temp_store(MEMORY)",
	}, "immediate")

	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open write database: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	writeDB.SetConnMaxLifetime(0)

	if err := writeDB.PingContext(ctx); err != nil {
		writeDB.Close()
		return nil, fmt.Errorf("ping write database: %w", err)
	}

	d := &DB{writeDB: writeDB, path: path}

	if path == ":memory:" {
		d.readDB = writeDB
	} else {
		maxReaders := runtime.NumCPU()
		if maxReaders < 4 {
			maxReaders = 4
		}
		if maxReaders > 8 {
			maxReaders = 8
		}

		readDSN := sqliteDSN(path, []string{
			"journal_mode(WAL)",
			"foreign_keys(ON)",
			"busy_timeout(10000)",
			"query_only(ON)",
			"cache_size(-65536)",
			"temp_store(MEMORY)",
		}, "")

		readDB, err := sql.Open("sqlite", readDSN)
		if err != nil {
			writeDB.Close()
			return nil, fmt.Errorf("open read database: %w", err)
		}
		readDB.SetMaxOpenConns(maxReaders)
		readDB.SetMaxIdleConns(4)
		readDB.SetConnMaxLifetime(0)

		if err := readDB.PingContext(ctx); err != nil {
			readDB.Close()
			writeDB.Close()
			return nil, fmt.Errorf("ping read database: %w", err)
		}
		d.readDB = readDB
	}

	d.vectors = newVectorIndex(d)
	return d, nil
}

// sqliteDSN builds a file: URI with driver pragmas. Paths that already start
// with "file:" are treated as caller-supplied URIs. Percent-escaping keeps
// spaces and other URI delimiters in filesystem paths intact.
func sqliteDSN(path string, pragmas []string, txlock string) string {
	var base string
	switch {
	case path == ":memory:":
		base = "file::memory:"
	case strings.HasPrefix(path, "file:"):
		base = path
	default:
		base = "file:" + (&url.URL{Path: path}).EscapedPath()
	}

	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}

	var b strings.Builder
	b.WriteString(base)
	b.WriteString(sep)
	for i, pragma := range pragmas {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString("_pragma=")
		b.WriteString(pragma)
	}
	if txlock != "" {
		b.WriteString("&_txlock=")
		b.WriteString(txlock)
	}
	return b.String()
}

// Query runs a read-only query on the read pool.
func (d *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.readDB.QueryContext(ctx, query, args...)
}

// QueryRow runs a read-only query on the read pool.
func (d *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return d.readDB.QueryRowContext(ctx, query, args...)
}

// Exec runs a statement on the write pool.
func (d *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.writeDB.ExecContext(ctx, query, args...)
}

// WriteQuery runs a statement that returns rows on the write pool, for use
// with INSERT/UPDATE/DELETE ... RETURNING.
func (d *DB) WriteQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.writeDB.QueryContext(ctx, query, args...)
}

// WriteQueryRow runs a statement that returns one row on the write pool, for
// use with INSERT/UPDATE/DELETE ... RETURNING.
func (d *DB) WriteQueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return d.writeDB.QueryRowContext(ctx, query, args...)
}

// Begin starts a write transaction. The write pool's _txlock=immediate DSN
// option makes SQLite take the write lock at BEGIN, so lock contention is
// reported at Begin rather than at the first write.
func (d *DB) Begin(ctx context.Context) (*Tx, error) {
	tx, err := d.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx}, nil
}

// Ping verifies both pools are reachable.
func (d *DB) Ping(ctx context.Context) error {
	if d.readDB == d.writeDB {
		return d.writeDB.PingContext(ctx)
	}
	return errors.Join(d.readDB.PingContext(ctx), d.writeDB.PingContext(ctx))
}

// Close closes both pools. Closing the shared :memory: pool twice is safe.
func (d *DB) Close() error {
	if d.readDB == d.writeDB {
		return d.writeDB.Close()
	}
	return errors.Join(d.readDB.Close(), d.writeDB.Close())
}

// Path returns the path passed to Open.
func (d *DB) Path() string { return d.path }

// Vectors returns the process-local vector index bound to this database.
func (d *DB) Vectors() *VectorIndex { return d.vectors }

// Tx is a write transaction. It implements DBTX so service code can accept
// either *DB or *Tx.
type Tx struct {
	tx *sql.Tx
}

// Query runs a read-only query inside the transaction.
func (t *Tx) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, query, args...)
}

// QueryRow runs a read-only query inside the transaction.
func (t *Tx) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, args...)
}

// Exec runs a statement inside the transaction.
func (t *Tx) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, query, args...)
}

// WriteQuery runs a row-returning statement inside the transaction.
func (t *Tx) WriteQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, query, args...)
}

// WriteQueryRow runs a single-row statement inside the transaction.
func (t *Tx) WriteQueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, args...)
}

// Prepare prepares a statement on the transaction.
func (t *Tx) Prepare(ctx context.Context, query string) (*sql.Stmt, error) {
	return t.tx.PrepareContext(ctx, query)
}

// Commit commits the transaction.
func (t *Tx) Commit() error { return t.tx.Commit() }

// Rollback rolls the transaction back. It returns nil when the transaction is
// already done, so defer rollback after commit is safe.
func (t *Tx) Rollback() error {
	err := t.tx.Rollback()
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

// sqliteErrorCode extracts SQLite's extended result code from err.
func sqliteErrorCode(err error) int {
	var se *sqlite.Error
	if errors.As(err, &se) {
		return se.Code()
	}
	return 0
}

// IsUniqueViolation reports whether err is a UNIQUE or PRIMARY KEY constraint
// violation.
func IsUniqueViolation(err error) bool {
	code := sqliteErrorCode(err)
	return code == sqlite3.SQLITE_CONSTRAINT_UNIQUE ||
		code == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
}

// IsForeignKeyViolation reports whether err is a FOREIGN KEY constraint
// violation.
func IsForeignKeyViolation(err error) bool {
	return sqliteErrorCode(err) == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
}

// IsCheckViolation reports whether err is a CHECK constraint violation.
func IsCheckViolation(err error) bool {
	return sqliteErrorCode(err) == sqlite3.SQLITE_CONSTRAINT_CHECK
}
