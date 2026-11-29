package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// NewTestDB opens a migrated, per-test SQLite database in t.TempDir(). It
// exercises the real dual-pool WAL setup on a file and needs no external
// database server.
func NewTestDB(t *testing.T) *DB {
	t.Helper()

	path := filepath.Join(t.TempDir(), "test.db")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	d, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := Migrate(ctx, d); err != nil {
		_ = d.Close()
		t.Fatalf("migrate test database: %v", err)
	}

	t.Cleanup(func() {
		_ = d.Close()
	})
	return d
}
