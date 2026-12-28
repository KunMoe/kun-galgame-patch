package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	goosedb "github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

// Migrator applies the goose migrations of one filesystem to one database.
type Migrator struct {
	db       *sql.DB
	provider *goose.Provider
}

func NewMigrator(pool *pgxpool.Pool, fsys fs.FS) (*Migrator, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	db := stdlib.OpenDBFromPool(pool)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Migrator{db: db, provider: provider}, nil
}

func (m *Migrator) Close() error { return m.db.Close() }

func (m *Migrator) Up(ctx context.Context) ([]*goose.MigrationResult, error) {
	if err := m.adoptLedger(ctx); err != nil {
		return nil, err
	}
	return m.provider.Up(ctx)
}

func (m *Migrator) Down(ctx context.Context) (*goose.MigrationResult, error) {
	if err := m.adoptLedger(ctx); err != nil {
		return nil, err
	}
	return m.provider.Down(ctx)
}

func (m *Migrator) Status(ctx context.Context) ([]*goose.MigrationStatus, error) {
	if err := m.adoptLedger(ctx); err != nil {
		return nil, err
	}
	return m.provider.Status(ctx)
}

// adoptLedger copies _migrations, the ledger of the runner goose replaced, into
// goose's own the first time goose meets a database that runner built. The old
// table stays: an image rolled back to before goose still reads it.
func (m *Migrator) adoptLedger(ctx context.Context) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("adopt ledger: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('moyu.adopt_ledger'))`); err != nil {
		return fmt.Errorf("adopt ledger: %w", err)
	}
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('_migrations') IS NOT NULL AND to_regclass($1) IS NULL`,
		goose.DefaultTablename).Scan(&pending); err != nil {
		return fmt.Errorf("adopt ledger: %w", err)
	}
	if !pending {
		return nil
	}
	versions, err := ledgerVersions(ctx, tx)
	if err != nil {
		return fmt.Errorf("adopt ledger: %w", err)
	}
	store, err := goosedb.NewStore(goosedb.DialectPostgres, goose.DefaultTablename)
	if err != nil {
		return fmt.Errorf("adopt ledger: %w", err)
	}
	if err := store.CreateVersionTable(ctx, tx); err != nil {
		return fmt.Errorf("adopt ledger: %w", err)
	}
	for _, v := range versions {
		if err := store.Insert(ctx, tx, goosedb.InsertRequest{Version: v}); err != nil {
			return fmt.Errorf("adopt ledger: version %d: %w", v, err)
		}
	}
	return tx.Commit()
}

// ledgerVersions leads with goose's own version 0 row, and reads 000_baseline
// and 001 as the one version they became.
func ledgerVersions(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM _migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := []int64{0}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		prefix, _, _ := strings.Cut(name, "_")
		v, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			// migrate-oauth-prep left a marker of its own here; it is no migration.
			continue
		}
		versions = append(versions, max(v, 1))
	}
	slices.Sort(versions)
	return slices.Compact(versions), rows.Err()
}
