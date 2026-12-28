package database_test

import (
	"context"
	"slices"
	"testing"
	"testing/fstest"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/database/testdb"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A database built by the runner goose replaced must keep its history: run
// again, the baseline and 001 would drop and recreate tables that hold data.
func TestMigratorAdoptsTheOldLedger(t *testing.T) {
	base := testdb.Open(t)
	ctx := context.Background()
	testdb.Exec(t, base, `DROP SCHEMA IF EXISTS adopt_ledger CASCADE`)
	testdb.Exec(t, base, `CREATE SCHEMA adopt_ledger`)
	t.Cleanup(func() { testdb.Exec(t, base, `DROP SCHEMA adopt_ledger CASCADE`) })

	cfg := base.Config().Copy()
	cfg.ConnConfig.RuntimeParams["search_path"] = "adopt_ledger"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	testdb.Exec(t, pool, `CREATE TABLE _migrations (id serial PRIMARY KEY, name varchar(255) NOT NULL UNIQUE,
		applied_at timestamp NOT NULL DEFAULT now())`)
	testdb.Exec(t, pool, `INSERT INTO _migrations (name) VALUES ('oauth_prep_20260409'), ('000_baseline'), ('001_first'), ('002_second')`)

	refuse := "-- +goose Up\nSELECT 1/0;\n"
	m, err := database.NewMigrator(pool, fstest.MapFS{
		"001_baseline.sql": {Data: []byte(refuse)},
		"002_second.sql":   {Data: []byte(refuse)},
		"003_third.sql":    {Data: []byte("-- +goose Up\nCREATE TABLE third (id int);\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	for range 2 {
		if _, err := m.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := pool.Query(ctx, `SELECT version_id FROM goose_db_version ORDER BY version_id`)
	if err != nil {
		t.Fatal(err)
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || !slices.Equal(versions, []int64{0, 1, 2, 3}) {
		t.Fatalf("versions = %v, %v", versions, err)
	}
	if !testdb.Get[bool](t, pool, `SELECT to_regclass('third') IS NOT NULL`) {
		t.Fatal("the pending migration did not run")
	}
}
