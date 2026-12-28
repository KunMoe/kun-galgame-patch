package history

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"kun-galgame-patch-api/pkg/catalogv2"

	"gorm.io/gorm"
)

const (
	retention  = 90 * 24 * time.Hour
	perUserMax = 500
	revisitGap = time.Minute

	changesCronName = "browsing_history_changes"
)

type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) RecordResource(ctx context.Context, userID, resourceID int, now time.Time) error {
	db := s.db.WithContext(ctx)
	var rows []struct{ Inserted bool }
	if err := db.Raw(`
		INSERT INTO resource_view_history AS v (user_id, resource_id, first_viewed_at, last_viewed_at, view_count)
		SELECT ?, r.id, ?, ?, 1 FROM patch_resource r
		WHERE r.id = ? AND r.status <> 2
		  AND NOT EXISTS (SELECT 1 FROM browsing_history_control c WHERE c.user_id = ? AND c.off)
		ON CONFLICT (user_id, resource_id) DO UPDATE
		SET last_viewed_at = excluded.last_viewed_at, view_count = v.view_count + 1
		WHERE v.last_viewed_at < ?
		RETURNING (xmax = 0) AS inserted`,
		userID, now, now, resourceID, userID, now.Add(-revisitGap),
	).Scan(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 || !rows[0].Inserted {
		return nil
	}
	return db.Exec(`
		DELETE FROM resource_view_history WHERE user_id = ? AND resource_id IN (
			SELECT resource_id FROM resource_view_history WHERE user_id = ?
			ORDER BY last_viewed_at DESC, resource_id DESC OFFSET ?)`,
		userID, userID, perUserMax,
	).Error
}

type ResourceView struct {
	ResourceID   int
	LastViewedAt time.Time
}

func (s *Store) ResourceViews(ctx context.Context, userID int, since time.Time, cursor string, limit int) ([]ResourceView, string, error) {
	q := s.db.WithContext(ctx).Table("resource_view_history").
		Select("resource_id, last_viewed_at").
		Where("user_id = ? AND last_viewed_at > ?", userID, since)
	if cursor != "" {
		at, id, ok := parseCursor(cursor)
		if !ok {
			return nil, "", errBadCursor
		}
		q = q.Where("(last_viewed_at, resource_id) < (?, ?)", at, id)
	}
	var rows []ResourceView
	if err := q.Order("last_viewed_at DESC, resource_id DESC").Limit(limit).Scan(&rows).Error; err != nil {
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
	return s.db.WithContext(ctx).Exec(`DELETE FROM resource_view_history WHERE user_id = ?`, userID).Error
}

// ApplyChanges writes each account's current switch and erases what it no
// longer allows: everything when off, and either way every entry viewed at or
// before cleared_at. Each change is the account's whole state, so applying one
// twice changes nothing.
func (s *Store) ApplyChanges(ctx context.Context, changes []catalogv2.BrowsingHistoryChange) error {
	if len(changes) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, ch := range changes {
			cleared := ch.ClearedAt
			if err := applySwitch(tx, ch.UserID, ch.Off, &cleared, ch.ChangedAt); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetSwitch records a switch made on this site, ahead of the feed delivering
// the same change.
func (s *Store) SetSwitch(ctx context.Context, userID int, p catalogv2.BrowsingHistoryPrivacy, now time.Time) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return applySwitch(tx, userID, p.Off(), p.ClearedAt, now)
	})
}

func applySwitch(tx *gorm.DB, userID int, off bool, clearedAt *time.Time, changedAt time.Time) error {
	if err := tx.Exec(`
		INSERT INTO browsing_history_control (user_id, off, cleared_at, changed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE
		SET off = EXCLUDED.off, cleared_at = EXCLUDED.cleared_at, changed_at = EXCLUDED.changed_at`,
		userID, off, clearedAt, changedAt,
	).Error; err != nil {
		return fmt.Errorf("write browsing history switch for %d: %w", userID, err)
	}
	var err error
	switch {
	case off:
		err = tx.Exec(`DELETE FROM resource_view_history WHERE user_id = ?`, userID).Error
	case clearedAt != nil:
		err = tx.Exec(`DELETE FROM resource_view_history WHERE user_id = ? AND last_viewed_at <= ?`, userID, *clearedAt).Error
	}
	if err != nil {
		return fmt.Errorf("erase browsing history for %d: %w", userID, err)
	}
	return nil
}

func (s *Store) PruneExpired(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Exec(
		`DELETE FROM resource_view_history WHERE last_viewed_at <= ?`, now.Add(-retention))
	return res.RowsAffected, res.Error
}

func (s *Store) ChangesCursor(ctx context.Context) (string, error) {
	var rows []string
	if err := s.db.WithContext(ctx).Raw(
		`SELECT COALESCE(last_cursor, '') FROM cron_state WHERE name = ?`, changesCronName,
	).Scan(&rows).Error; err != nil {
		return "", fmt.Errorf("read browsing history cursor: %w", err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	return rows[0], nil
}

func (s *Store) SaveChangesCursor(ctx context.Context, cursor string) error {
	return s.db.WithContext(ctx).Exec(`
		INSERT INTO cron_state(name, last_id, last_cursor, updated_at)
		VALUES (?, 0, ?, NOW())
		ON CONFLICT(name) DO UPDATE
		SET last_cursor = EXCLUDED.last_cursor, updated_at = EXCLUDED.updated_at
	`, changesCronName, cursor).Error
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
