package catalogsync

import (
	"context"
	"fmt"

	"kun-galgame-patch-api/internal/infrastructure/cronstate"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/catalogsync/sqlcgen"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/pkg/catalogv2"
)

const (
	// Its own cursor namespace: this feed pages by opaque cur_ strings over
	// catalog_work, the claim feed by an integer event id. Sharing a row would
	// hand one of them the other's watermark. The _v2 row starts a fresh drain:
	// verdicts written under the old name came from content_rating whenever a
	// work had no kungal claim, and only a walk from an empty cursor revisits
	// every one of them.
	mirrorSyncCronName = "catalog_display_mirror_v2"
	// Staggered off the claim sync's */10 so the two do not queue behind each
	// other on the same catalog origin.
	MirrorSchedule     = "3-59/10 * * * *"
	mirrorSyncPageSize = catalogv2.ChangesMaxLimit
	// The first drain walks catalog's whole galgame population — ~63k works,
	// not the ~10k moyu carries — because an empty cursor is how the feed
	// bootstraps. Bounded per tick at 50 pages (100 requests), so the backlog
	// clears over a couple of hours instead of in one long call. Steady state
	// is a single page that comes back short.
	mirrorSyncMaxPages = 50
	// A work catalog does not hydrate stays NULL and is asked about again every
	// tick, so the fill is capped; newest first keeps those from starving new pages.
	mirrorFillMax = 500
)

// RunCatalogMirrorSync mirrors catalog's display verdict onto patch.content_limit
// so the galgame lists can filter the axis in SQL instead of losing rows after
// the LIMIT. Catalog's own gate at hydrate time stays the authority; this column
// only decides which ids reach it, which is what makes a stale value cost a
// short row rather than an NSFW leak. The same drain stamps a page whose work
// catalog deleted, and lifts the stamp when the work is restored (051).
func RunCatalogMirrorSync(
	ctx context.Context,
	db database.Conn,
	catalog *catalogv2.Client,
	galgame *galgameClient.Client,
) (updated int, caughtUp bool, err error) {
	if db == nil || catalog == nil || galgame == nil || !catalog.Configured() {
		return 0, false, fmt.Errorf("catalog mirror sync: missing db, catalog client or galgame client")
	}

	state := cronstate.NewCursor(db, mirrorSyncCronName)
	cursor, err := state.Load(ctx)
	if err != nil {
		return 0, false, err
	}

	for page := 0; page < mirrorSyncMaxPages; page++ {
		feed, ferr := catalog.Changes(ctx, cursor, mirrorSyncPageSize)
		if ferr != nil {
			return updated, false, fmt.Errorf("fetch changes feed: %w", ferr)
		}
		live := make([]int64, 0, len(feed.Items))
		var gone []int64
		for i := range feed.Items {
			if feed.Items[i].Gone {
				gone = append(gone, feed.Items[i].ID)
				continue
			}
			live = append(live, feed.Items[i].ID)
		}
		n, aerr := applyDisplayVerdicts(ctx, db, galgame, live)
		updated += n
		if aerr != nil {
			return updated, false, aerr
		}
		n, aerr = clearRestoredPages(ctx, db, live)
		updated += n
		if aerr != nil {
			return updated, false, aerr
		}
		n, aerr = markDeletedPages(ctx, db, catalog, gone)
		updated += n
		if aerr != nil {
			return updated, false, aerr
		}
		// A short page has no next cursor, so the watermark stays at the last
		// full page and the tail is re-read next tick. Re-applying it is free:
		// every UPDATE matches nothing when the state has not moved.
		if feed.NextCursor == "" {
			caughtUp = true
			break
		}
		cursor = feed.NextCursor
		if werr := state.Save(ctx, cursor); werr != nil {
			return updated, false, werr
		}
	}
	if caughtUp {
		n, ferr := fillUnmirroredPages(ctx, db, galgame)
		updated += n
		if ferr != nil {
			return updated, false, ferr
		}
	}
	return updated, caughtUp, nil
}

// A page row created after its work last moved on the feed — a stub, a first
// publish, an import, an undone merge — starts NULL, and the feed never hands
// that id over again. On 2026-10-25 three stubs created minutes after a full
// drain sat NULL with nothing left to fill them.
func fillUnmirroredPages(ctx context.Context, db database.Conn, galgame *galgameClient.Client) (int, error) {
	ids, err := sqlcgen.New(db).ListUnmirroredPages(ctx, mirrorFillMax)
	if err != nil {
		return 0, fmt.Errorf("list unmirrored pages: %w", err)
	}
	filled := 0
	for start := 0; start < len(ids); start += galgameClient.CatalogWorksIDsMax {
		n, err := applyDisplayVerdicts(ctx, db, galgame, ids[start:min(start+galgameClient.CatalogWorksIDsMax, len(ids))])
		filled += n
		if err != nil {
			return filled, err
		}
	}
	return filled, nil
}

func applyDisplayVerdicts(
	ctx context.Context,
	db database.Conn,
	galgame *galgameClient.Client,
	ids []int64,
) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	rows, err := galgame.DisplayVerdictsByCatalogIDs(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("hydrate display verdicts: %w", err)
	}
	byLimit := map[string][]int{}
	for _, r := range rows {
		switch r.ContentLimit {
		case "sfw", "nsfw":
			byLimit[r.ContentLimit] = append(byLimit[r.ContentLimit], r.GID)
		}
	}
	updated := 0
	for limit, gids := range byLimit {
		n, err := sqlcgen.New(db).SetContentLimit(ctx, sqlcgen.SetContentLimitParams{ContentLimit: limit, Ids: gids})
		if err != nil {
			return updated, fmt.Errorf("write content_limit=%s: %w", limit, err)
		}
		updated += int(n)
	}
	return updated, nil
}
