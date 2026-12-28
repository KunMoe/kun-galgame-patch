package account

import (
	"context"
	"fmt"

	"kun-galgame-patch-api/internal/infrastructure/cronstate"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/pkg/userclient"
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

func NewDeletionSync(db database.Conn, feed DeletedFeed, purger Purger) *DeletionSync {
	return &DeletionSync{feed: feed, purger: purger, cursors: cronstate.NewCursor(db, deletionCronName)}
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
