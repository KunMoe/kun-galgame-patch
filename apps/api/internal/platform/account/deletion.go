package account

import (
	"context"
	"fmt"

	"kun-galgame-patch-api/pkg/userclient"

	"gorm.io/gorm"
)

const (
	deletionCronName = "oauth_deleted_users"
	deletionPage     = 100
	deletionMaxPages = 20
)

type DeletedFeed interface {
	DeletedUsers(ctx context.Context, cursor string, limit int) (userclient.DeletedPage, error)
}

type Purger interface {
	PurgeDeletedAccount(ctx context.Context, userID int) error
}

type CursorStore interface {
	Load(ctx context.Context) (string, error)
	Save(ctx context.Context, cursor string) error
}

type DeletionSync struct {
	feed    DeletedFeed
	purger  Purger
	cursors CursorStore
}

func NewDeletionSync(db *gorm.DB, feed DeletedFeed, purger Purger) *DeletionSync {
	return &DeletionSync{feed: feed, purger: purger, cursors: cronCursor{db: db}}
}

// Sync stops at the first account it fails to purge and keeps that page's
// cursor unsaved, so the next run starts over from it instead of skipping it.
func (s *DeletionSync) Sync(ctx context.Context) (int, error) {
	cursor, err := s.cursors.Load(ctx)
	if err != nil {
		return 0, err
	}
	purged := 0
	for range deletionMaxPages {
		page, err := s.feed.DeletedUsers(ctx, cursor, deletionPage)
		if err != nil {
			return purged, err
		}
		for _, u := range page.Users {
			if u.ID <= 0 {
				continue
			}
			if err := s.purger.PurgeDeletedAccount(ctx, u.ID); err != nil {
				return purged, fmt.Errorf("purge deleted account %d: %w", u.ID, err)
			}
			purged++
		}
		if len(page.Users) == 0 || page.NextCursor == "" || page.NextCursor == cursor {
			return purged, nil
		}
		cursor = page.NextCursor
		if err := s.cursors.Save(ctx, cursor); err != nil {
			return purged, err
		}
		if len(page.Users) < deletionPage {
			return purged, nil
		}
	}
	return purged, nil
}

type cronCursor struct{ db *gorm.DB }

func (c cronCursor) Load(ctx context.Context) (string, error) {
	var rows []string
	if err := c.db.WithContext(ctx).Raw(
		`SELECT COALESCE(last_cursor, '') FROM cron_state WHERE name = ?`, deletionCronName,
	).Scan(&rows).Error; err != nil {
		return "", fmt.Errorf("read deleted-account cursor: %w", err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	return rows[0], nil
}

func (c cronCursor) Save(ctx context.Context, cursor string) error {
	return c.db.WithContext(ctx).Exec(`
		INSERT INTO cron_state(name, last_id, last_cursor, updated_at)
		VALUES (?, 0, ?, NOW())
		ON CONFLICT(name) DO UPDATE
		SET last_cursor = EXCLUDED.last_cursor, updated_at = EXCLUDED.updated_at
	`, deletionCronName, cursor).Error
}
