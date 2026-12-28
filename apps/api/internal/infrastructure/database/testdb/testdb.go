// Package testdb gives a test the migrated PostgreSQL database that
// TEST_DATABASE_DSN names.
package testdb

import (
	"context"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/migrations"
	"kun-galgame-patch-api/pkg/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	claimed  sync.Once
	claimErr error
	// holder keeps the lock's connection reachable. As a local variable it was
	// garbage collected, which closed it and let two packages in at once.
	holder *pgx.Conn
)

// Open skips the test when TEST_DATABASE_DSN is unset, except where
// REQUIRE_TEST_DATABASE is: a CI job that skipped would be a green one that
// tested nothing, which is what every database test did here until 2026-12.
//
// Packages share the database, so the first Open of a test binary claims it
// until that binary exits. A test only has to clean up the rows it wrote.
func Open(t testing.TB) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		if os.Getenv("REQUIRE_TEST_DATABASE") != "" {
			t.Fatal("REQUIRE_TEST_DATABASE is set but TEST_DATABASE_DSN is not")
		}
		t.Skip("TEST_DATABASE_DSN is not set")
	}
	pool, err := database.Open(context.Background(), config.DatabaseConfig{URL: dsn, MaxOpenConns: 16, ConnMaxLifetime: 60})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	claimed.Do(func() { claimErr = claim(dsn, pool) })
	if claimErr != nil {
		t.Fatalf("claim the test database: %v", claimErr)
	}
	return pool
}

// claim takes the lock on a connection nobody closes: the server releases it
// when the test binary exits.
func claim(dsn string, pool *pgxpool.Pool) error {
	ctx := context.Background()
	var err error
	if holder, err = pgx.Connect(ctx, dsn); err != nil {
		return err
	}
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtext('moyu.testdb'))`); err != nil {
		return err
	}
	m, err := database.NewMigrator(pool, migrations.FS)
	if err != nil {
		return err
	}
	defer m.Close()
	_, err = m.Up(ctx)
	return err
}

// Exec runs one statement and fails the test on an error.
func Exec(t testing.TB, db database.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Get reads one value, and fails the test without a row.
func Get[T any](t testing.TB, db database.Conn, sql string, args ...any) T {
	t.Helper()
	var out T
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

// Read fills dst, a pointer to a value, to a struct whose fields are named after
// the columns, or to a slice of either. Without a row dst stays as it was.
func Read(t testing.TB, db database.Conn, dst any, sql string, args ...any) {
	t.Helper()
	rows, err := db.Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	defer rows.Close()
	out := reflect.ValueOf(dst).Elem()
	many := out.Kind() == reflect.Slice && out.Type().Elem().Kind() != reflect.Uint8
	for rows.Next() {
		row := out
		if many {
			row = reflect.New(out.Type().Elem()).Elem()
		}
		if err := rows.Scan(targets(t, rows, row)...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		if !many {
			break
		}
		out.Set(reflect.Append(out, row))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func targets(t testing.TB, rows pgx.Rows, row reflect.Value) []any {
	t.Helper()
	if row.Kind() != reflect.Struct || row.Type() == reflect.TypeFor[time.Time]() {
		return []any{row.Addr().Interface()}
	}
	out := make([]any, 0, row.NumField())
	for _, column := range rows.FieldDescriptions() {
		name := strings.ReplaceAll(column.Name, "_", "")
		field := row.FieldByNameFunc(func(f string) bool { return strings.EqualFold(f, name) })
		if !field.IsValid() {
			t.Fatalf("%s has no field for column %s", row.Type(), column.Name)
		}
		out = append(out, field.Addr().Interface())
	}
	return out
}
