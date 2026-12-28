package activitypush

import (
	"context"
	"errors"
	"slices"

	"kun-galgame-patch-api/internal/platform/community/activitypush/sqlcgen"

	"github.com/jackc/pgx/v5/pgxpool"
)

type claim = sqlcgen.ActivityPushQueue

// sentRow is what community last accepted for a key (activity_push_sent).
type sentRow struct {
	Key      string
	ActorID  int
	Revision int64
	Removed  bool
}

type store struct {
	q *sqlcgen.Queries
}

func newStore(pool *pgxpool.Pool) store { return store{q: sqlcgen.New(pool)} }

// each reads every result of a batch: pgx runs none of them until one is read,
// and a failed one must not be lost behind the ones after it.
func each(results interface{ Exec(func(int, error)) }) error {
	var errs []error
	results.Exec(func(_ int, err error) {
		if err != nil {
			errs = append(errs, err)
		}
	})
	return errors.Join(errs...)
}

func (s store) claim(ctx context.Context, limit int) ([]claim, error) {
	return s.q.ClaimActivities(ctx, limit)
}

func (s store) sent(ctx context.Context, keys []string) (map[string]sentRow, error) {
	out := make(map[string]sentRow, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	rows, err := s.q.ListActivitiesSent(ctx, keys)
	for _, r := range rows {
		out[r.Key] = sentRow{Key: r.Key, ActorID: r.ActorID, Revision: r.Revision, Removed: r.Removed}
	}
	return out, err
}

// record keeps the newest accepted revision per key.
func (s store) record(ctx context.Context, rows []sentRow) error {
	if len(rows) == 0 {
		return nil
	}
	args := make([]sqlcgen.RecordActivitySentParams, len(rows))
	for i, r := range rows {
		args[i] = sqlcgen.RecordActivitySentParams(r)
	}
	return each(s.q.RecordActivitySent(ctx, args))
}

// ack drops the claimed rows that were not enqueued again while the tick ran.
func (s store) ack(ctx context.Context, claims []claim) error {
	if len(claims) == 0 {
		return nil
	}
	args := make([]sqlcgen.AckActivityParams, len(claims))
	for i, c := range claims {
		args[i] = sqlcgen.AckActivityParams{Key: c.Key, EnqueuedAt: c.EnqueuedAt}
	}
	return each(s.q.AckActivity(ctx, args))
}

// enqueueBackfill queues keys the reconcile found drifted.
func (s store) enqueueBackfill(ctx context.Context, keys []string) error {
	keys = slices.Compact(slices.Sorted(slices.Values(keys)))
	if len(keys) == 0 {
		return nil
	}
	return s.q.EnqueueActivityBackfill(ctx, keys)
}
