package permission

import (
	"context"
	"encoding/json"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/permission/sqlcgen"
	"kun-galgame-patch-api/pkg/perm"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type change = sqlcgen.PermissionChange

type ChangeFilter struct {
	Role   string
	UserID int
}

type store struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

func newStore(pool *pgxpool.Pool) *store { return &store{pool: pool, q: sqlcgen.New(pool)} }

func roleOverrides(ctx context.Context, q *sqlcgen.Queries) (map[string][]perm.Override, error) {
	rows, err := q.ListRoleOverrides(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]perm.Override{}
	for _, r := range rows {
		out[r.Role] = append(out[r.Role], perm.Override{Permission: perm.Permission(r.Permission), Effect: r.Effect})
	}
	return out, nil
}

// userOverrides reads one account's, or every account's for uid 0.
func userOverrides(ctx context.Context, q *sqlcgen.Queries, uid int) (map[int][]perm.Override, error) {
	rows, err := q.ListUserOverrides(ctx, max(uid, 0))
	if err != nil {
		return nil, err
	}
	out := map[int][]perm.Override{}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], perm.Override{Permission: perm.Permission(r.Permission), Effect: r.Effect})
	}
	return out, nil
}

// The version of a target is the id of its newest change, 0 before the first.
// Role layers share one version: the moderator ⊆ admin rule ties them together.
//
// lockedTx serialises every override write: the moderator ⊆ admin check reads
// rows of more than one role, so the read, the judgement and the write share
// one lock or two writers can break it between them.
func (s *store) lockedTx(ctx context.Context, fn func(q *sqlcgen.Queries) error) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockOverrides(ctx); err != nil {
			return err
		}
		return fn(q)
	})
}

func replaceRole(ctx context.Context, q *sqlcgen.Queries, actor int, reason, role string, before, after []perm.Override) error {
	if err := q.DeleteRoleOverrides(ctx, role); err != nil {
		return err
	}
	for _, ov := range after {
		if err := q.CreateRoleOverride(ctx, sqlcgen.CreateRoleOverrideParams{
			Role: role, Permission: string(ov.Permission), Effect: ov.Effect, UpdatedBy: actor,
		}); err != nil {
			return err
		}
	}
	return q.RecordChange(ctx, sqlcgen.RecordChangeParams{
		ActorID: actor, TargetRole: &role, Before: deltas(before), After: deltas(after), Reason: reason,
	})
}

func replaceUser(ctx context.Context, q *sqlcgen.Queries, actor int, reason string, uid int, before, after []perm.Override) error {
	if err := q.DeleteUserOverrides(ctx, uid); err != nil {
		return err
	}
	for _, ov := range after {
		if err := q.CreateUserOverride(ctx, sqlcgen.CreateUserOverrideParams{
			UserID: uid, Permission: string(ov.Permission), Effect: ov.Effect, UpdatedBy: actor,
		}); err != nil {
			return err
		}
	}
	return q.RecordChange(ctx, sqlcgen.RecordChangeParams{
		ActorID: actor, TargetUserID: &uid, Before: deltas(before), After: deltas(after), Reason: reason,
	})
}

func (s *store) changes(ctx context.Context, f ChangeFilter, offset, limit int) ([]change, int64, error) {
	uid := max(f.UserID, 0)
	total, err := s.q.CountChanges(ctx, sqlcgen.CountChangesParams{Role: f.Role, UserID: uid})
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListChanges(ctx, sqlcgen.ListChangesParams{
		Role: f.Role, UserID: uid, PageOffset: offset, PageLimit: limit,
	})
	return rows, total, err
}

func deltas(ovs []perm.Override) json.RawMessage {
	if ovs == nil {
		ovs = []perm.Override{}
	}
	b, _ := json.Marshal(ovs)
	return b
}

func decode(raw json.RawMessage) []perm.Override {
	var out []perm.Override
	_ = json.Unmarshal(raw, &out)
	return nonNil(out)
}
