package history

import (
	"context"
	"fmt"
	"time"

	"kun-galgame-patch-api/pkg/catalogv2"
)

// The first drain from an empty cursor lists every account that ever switched
// off or cleared; a tick is bounded so that backlog spreads over a few ticks.
const syncMaxPages = 50

type ChangesFeed interface {
	Configured() bool
	HistoryChanges(ctx context.Context, cursor string, limit int) (catalogv2.BrowsingHistoryChangePage, error)
}

type Sync struct {
	store *Store
	feed  ChangesFeed
	now   func() time.Time
}

func NewSync(store *Store, feed ChangesFeed) *Sync {
	return &Sync{store: store, feed: feed, now: time.Now}
}

func (s *Sync) Configured() bool { return s != nil && s.feed != nil && s.feed.Configured() }

// Sync applies the feed and then drops entries past retention. The count is
// the accounts the cursor moved past; the partial last page, re-read every
// tick, is applied but not counted.
func (s *Sync) Sync(ctx context.Context) (int, error) {
	cursor, err := s.store.ChangesCursor(ctx)
	if err != nil {
		return 0, err
	}
	applied := 0
	for range syncMaxPages {
		page, err := s.feed.HistoryChanges(ctx, cursor, catalogv2.HistoryChangesLimitMax)
		if err != nil {
			return applied, fmt.Errorf("fetch browsing history changes: %w", err)
		}
		if err := s.store.ApplyChanges(ctx, page.Items); err != nil {
			return applied, err
		}
		if page.NextCursor == "" {
			break
		}
		applied += len(page.Items)
		cursor = page.NextCursor
		if err := s.store.SaveChangesCursor(ctx, cursor); err != nil {
			return applied, err
		}
	}
	if _, err := s.store.PruneExpired(ctx, s.now()); err != nil {
		return applied, fmt.Errorf("prune expired resource history: %w", err)
	}
	return applied, nil
}
