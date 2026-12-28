package catalogsync

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/catalogsync/sqlcgen"
	"kun-galgame-patch-api/pkg/catalogv2"
)

type workDeletions interface {
	WorkDeletion(ctx context.Context, id int64) (*catalogv2.Deletion, error)
}

// markDeletedPages stamps the pages whose work the changes feed reported gone
// and catalog confirms deleted. Gone also means merged away, which the merge
// cron follows, or hidden, which hydration already drops; neither is stamped.
func markDeletedPages(ctx context.Context, db database.Conn, catalog workDeletions, gone []int64) (int, error) {
	if len(gone) == 0 {
		return 0, nil
	}
	q := sqlcgen.New(db)
	pages, err := q.ListLivePages(ctx, gone)
	if err != nil {
		return 0, fmt.Errorf("look up gone pages: %w", err)
	}
	stamped := 0
	for _, id := range pages {
		d, err := catalog.WorkDeletion(ctx, id)
		if err != nil {
			if _, merged := catalogv2.MergedInto(err); merged || catalogv2.IsNotFound(err) {
				continue
			}
			return stamped, fmt.Errorf("ask catalog whether work %d was deleted: %w", id, err)
		}
		if d == nil {
			continue
		}
		at, perr := time.Parse(time.RFC3339, d.DeletedAt)
		if perr != nil {
			at = time.Now()
		}
		n, err := q.StampDeletedPage(ctx, sqlcgen.StampDeletedPageParams{ID: id, DeletedAt: &at, Reason: &d.Reason})
		if err != nil {
			return stamped, fmt.Errorf("stamp deleted page %d: %w", id, err)
		}
		if n > 0 {
			stamped++
			slog.Info("catalog 删除了作品，本站页面随之隐藏", "work_id", id, "reason", d.Reason)
		}
	}
	return stamped, nil
}

// clearRestoredPages lifts the stamp from pages whose work the feed reports
// live again: catalog restores a deleted work under the same id.
func clearRestoredPages(ctx context.Context, db database.Conn, live []int64) (int, error) {
	if len(live) == 0 {
		return 0, nil
	}
	n, err := sqlcgen.New(db).ClearRestoredPages(ctx, live)
	if err != nil {
		return 0, fmt.Errorf("clear restored pages: %w", err)
	}
	return int(n), nil
}
