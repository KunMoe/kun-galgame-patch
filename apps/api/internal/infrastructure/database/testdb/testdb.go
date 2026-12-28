// Package testdb gives a test the migrated PostgreSQL database that
// TEST_DATABASE_DSN names.
package testdb

import (
	"context"
	"os"
	"sync"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/migrations"
	"kun-galgame-patch-api/pkg/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var migrated sync.Once

// Open skips the test when TEST_DATABASE_DSN is unset, except where
// REQUIRE_TEST_DATABASE is: a CI job that skipped would be a green one that
// tested nothing, which is what every database test did here until 2026-12.
//
// The database is shared and held by one test at a time, across packages, so a
// test only has to clean up the rows it wrote.
func Open(t testing.TB) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		if os.Getenv("REQUIRE_TEST_DATABASE") != "" {
			t.Fatal("REQUIRE_TEST_DATABASE is set but TEST_DATABASE_DSN is not")
		}
		t.Skip("TEST_DATABASE_DSN is not set")
	}
	ctx := context.Background()
	holder, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to the test database: %v", err)
	}
	t.Cleanup(func() { _ = holder.Close(context.Background()) })
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtext('moyu.testdb'))`); err != nil {
		t.Fatal(err)
	}
	pool, err := database.Open(ctx, config.DatabaseConfig{URL: dsn, MaxOpenConns: 16, ConnMaxLifetime: 60})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migrated.Do(func() {
		m, err := database.NewMigrator(pool, migrations.FS)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		if _, err := m.Up(ctx); err != nil {
			t.Fatalf("migrate the test database: %v", err)
		}
	})
	return pool
}

// Exec runs one statement and fails the test on an error.
func Exec(t testing.TB, db database.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Get reads one value.
func Get[T any](t testing.TB, db database.Conn, sql string, args ...any) T {
	t.Helper()
	var out T
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}
