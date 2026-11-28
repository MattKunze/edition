package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultTestDatabaseURL = "postgres://edition:edition@127.0.0.1:55433/edition_test?sslmode=disable"

// NewTestPool creates a uniquely named Postgres schema for one test, migrates
// it, and returns a pool whose connections search that schema before public.
// The schema and pool are removed when the test finishes, so parallel test
// runs against the same database never collide.
func NewTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("EDITION_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = defaultTestDatabaseURL
	}
	schema := "test_" + randomHex(t, 8)
	quoted := pgx.Identifier{schema}.Sanitize()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}

	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		_ = admin.Close(context.Background())
		t.Fatalf("create test schema %s: %v", schema, err)
	}

	// fail cleans up the half-created schema before stopping the test.
	fail := func(format string, args ...any) {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_, _ = admin.Exec(cleanupCtx, "DROP SCHEMA IF EXISTS "+quoted+" CASCADE")
		_ = admin.Close(cleanupCtx)
		t.Fatalf(format, args...)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		fail("parse test database URL: %v", err)
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET search_path TO "+quoted+", public")
		return err
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		fail("create test pool: %v", err)
	}

	if err := Migrate(ctx, pool); err != nil {
		pool.Close()
		fail("migrate test schema %s: %v", schema, err)
	}

	t.Cleanup(func() {
		pool.Close()

		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA IF EXISTS "+quoted+" CASCADE"); err != nil {
			t.Logf("drop test schema %s: %v", schema, err)
		}
		_ = admin.Close(cleanupCtx)
	})

	return pool
}

func randomHex(t *testing.T, size int) string {
	t.Helper()
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("generate random test schema name: %v", err)
	}
	return hex.EncodeToString(buf)
}
