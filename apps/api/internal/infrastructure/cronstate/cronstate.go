// Package cronstate keeps where each background feed has read up to.
package cronstate

import (
	"context"
	"errors"
	"fmt"

	"kun-galgame-patch-api/internal/infrastructure/cronstate/sqlcgen"
	"kun-galgame-patch-api/internal/infrastructure/database"

	"github.com/jackc/pgx/v5"
)

// Cursor is one feed's opaque cursor, a row of cron_state.
type Cursor struct {
	q    *sqlcgen.Queries
	name string
}

func NewCursor(db database.Conn, name string) Cursor {
	return Cursor{q: sqlcgen.New(db), name: name}
}

// Load answers "" for a feed that has never saved one.
func (c Cursor) Load(ctx context.Context) (string, error) {
	cursor, err := c.q.GetCursor(ctx, c.name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the %s cursor: %w", c.name, err)
	}
	return cursor, nil
}

func (c Cursor) Save(ctx context.Context, cursor string) error {
	if err := c.q.SetCursor(ctx, sqlcgen.SetCursorParams{Name: c.name, Cursor: cursor}); err != nil {
		return fmt.Errorf("save the %s cursor: %w", c.name, err)
	}
	return nil
}

// Watermark is the place of a feed that pages by an ascending id.
type Watermark struct {
	q    *sqlcgen.Queries
	name string
}

func NewWatermark(db database.Conn, name string) Watermark {
	return Watermark{q: sqlcgen.New(db), name: name}
}

// Load reports false for a feed that has never saved one.
func (w Watermark) Load(ctx context.Context) (id int64, seeded bool, err error) {
	id, err = w.q.GetWatermark(ctx, w.name)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("read the %s watermark: %w", w.name, err)
	}
	return id, true, nil
}

func (w Watermark) Save(ctx context.Context, id int64) error {
	if err := w.q.SetWatermark(ctx, sqlcgen.SetWatermarkParams{Name: w.name, LastID: id}); err != nil {
		return fmt.Errorf("save the %s watermark: %w", w.name, err)
	}
	return nil
}

// Advance is Save that never moves back.
func (w Watermark) Advance(ctx context.Context, id int64) error {
	if err := w.q.AdvanceWatermark(ctx, sqlcgen.AdvanceWatermarkParams{Name: w.name, LastID: id}); err != nil {
		return fmt.Errorf("advance the %s watermark: %w", w.name, err)
	}
	return nil
}
