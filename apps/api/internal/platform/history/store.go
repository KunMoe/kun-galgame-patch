package history

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/cronstate"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/history/sqlcgen"
	"kun-galgame-patch-api/pkg/catalogv2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	retention  = 90 * 24 * time.Hour
	perUserMax = 500
	revisitGap = time.Minute

	changesCronName = "browsing_history_changes"
)

type Store struct {
	pool   *pgxpool.Pool
	q      *sqlcgen.Queries
	cursor cronstate.Cursor
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: sqlcgen.New(pool), cursor: cronstate.NewCursor(pool, changesCronName)}
}

// RecordResource notes a visit. A revisit within revisitGap counts once, and an
// account that switched history off or a hidden resource records nothing.
func (s *Store) RecordResource(ctx context.Context, userID, resourceID int, now time.Time) error {
	inserted, err := s.q.RecordView(ctx, sqlcgen.RecordViewParams{
		UserID: userID, ResourceID: resourceID, ViewedAt: now, RevisitBefore: now.Add(-revisitGap),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || !inserted {
		return err
	}
	return s.q.TrimViews(ctx, sqlcgen.TrimViewsParams{UserID: userID, Keep: perUserMax})
}

type ResourceView = sqlcgen.ListViewsRow

func (s *Store) ResourceViews(ctx context.Context, userID int, since time.Time, cursor string, limit int) ([]ResourceView, string, error) {
	page := sqlcgen.ListViewsParams{UserID: userID, Since: since, PageLimit: limit}
	if cursor != "" {
		at, id, ok := parseCursor(cursor)
		if !ok {
			return nil, "", errBadCursor
		}
		page.BeforeAt, page.BeforeID = &at, id
	}
	rows, err := s.q.ListViews(ctx, page)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) == limit {
		last := rows[len(rows)-1]
		next = formatCursor(last.LastViewedAt, last.ResourceID)
	}
	return rows, next, nil
}

func (s *Store) ClearUser(ctx context.Context, userID int) error {
	return s.q.ClearViews(ctx, userID)
}

// ApplyChanges writes each account's current switch and erases what it no
// longer allows: everything when off, and either way every entry viewed at or
// before cleared_at. Each change is the account's whole state, so applying one
// twice changes nothing.
func (s *Store) ApplyChanges(ctx context.Context, changes []catalogv2.BrowsingHistoryChange) error {
	if len(changes) == 0 {
		return nil
	}
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, ch := range changes {
			cleared := ch.ClearedAt
			if err := applySwitch(ctx, s.q.WithTx(tx), ch.UserID, ch.Off, &cleared, ch.ChangedAt); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetSwitch records a switch made on this site, ahead of the feed delivering
// the same change.
func (s *Store) SetSwitch(ctx context.Context, userID int, p catalogv2.BrowsingHistoryPrivacy, now time.Time) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		return applySwitch(ctx, s.q.WithTx(tx), userID, p.Off(), p.ClearedAt, now)
	})
}

func applySwitch(ctx context.Context, q *sqlcgen.Queries, userID int, off bool, clearedAt *time.Time, changedAt time.Time) error {
	if err := q.SetSwitch(ctx, sqlcgen.SetSwitchParams{
		UserID: userID, Off: off, ClearedAt: clearedAt, ChangedAt: changedAt,
	}); err != nil {
		return fmt.Errorf("write browsing history switch for %d: %w", userID, err)
	}
	var err error
	switch {
	case off:
		err = q.ClearViews(ctx, userID)
	case clearedAt != nil:
		err = q.ClearViewsUntil(ctx, sqlcgen.ClearViewsUntilParams{UserID: userID, ClearedAt: *clearedAt})
	}
	if err != nil {
		return fmt.Errorf("erase browsing history for %d: %w", userID, err)
	}
	return nil
}

func (s *Store) PruneExpired(ctx context.Context, now time.Time) (int64, error) {
	return s.q.PruneViews(ctx, now.Add(-retention))
}

func (s *Store) ChangesCursor(ctx context.Context) (string, error) { return s.cursor.Load(ctx) }

func (s *Store) SaveChangesCursor(ctx context.Context, cursor string) error {
	return s.cursor.Save(ctx, cursor)
}

func formatCursor(at time.Time, id int) string {
	return strconv.FormatInt(at.UnixMicro(), 10) + "_" + strconv.Itoa(id)
}

func parseCursor(s string) (time.Time, int, bool) {
	us, idPart, ok := strings.Cut(s, "_")
	if !ok {
		return time.Time{}, 0, false
	}
	micro, err1 := strconv.ParseInt(us, 10, 64)
	id, err2 := strconv.Atoi(idPart)
	if err1 != nil || err2 != nil || id <= 0 {
		return time.Time{}, 0, false
	}
	return time.UnixMicro(micro), id, true
}
