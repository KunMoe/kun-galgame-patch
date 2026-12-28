package repository

import (
	"context"
	"errors"
	"log/slog"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/comment/model"
	"kun-galgame-patch-api/internal/platform/comment/repository/sqlcgen"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"

	"github.com/jackc/pgx/v5"
)

type Repository struct {
	q       *sqlcgen.Queries
	patches *patchRepo.PatchRepository
}

func New(db database.Conn, patches *patchRepo.PatchRepository) *Repository {
	return &Repository{q: sqlcgen.New(db), patches: patches}
}

// FindMapByLegacyID resolves a pre-cutover comment id. A miss is not an error:
// links to comments posted after the cutover already carry a post id.
func (r *Repository) FindMapByLegacyID(ctx context.Context, legacyID int) (*model.PatchCommentCommunityMap, error) {
	row, err := r.q.GetLegacyComment(ctx, legacyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m := model.PatchCommentCommunityMap(row)
	return &m, nil
}

func (r *Repository) MapByLegacyIDs(ctx context.Context, ids []int) map[int]model.PatchCommentCommunityMap {
	out := make(map[int]model.PatchCommentCommunityMap, len(ids))
	if len(ids) == 0 {
		return out
	}
	rows, err := r.q.ListLegacyComments(ctx, ids)
	if err != nil {
		slog.Warn("comment: legacy map lookup failed (best-effort)", "error", err)
	}
	for _, row := range rows {
		out[row.OldCommentID] = model.PatchCommentCommunityMap(row)
	}
	return out
}

// Bookkeeping the comment walls still own on moyu's own side. patch.comment_count
// is a cached display counter: nothing can recompute it from SQL any more, so
// the write path is the only thing that keeps it true.

func (r *Repository) BumpCommentCount(ctx context.Context, patchID, delta int) {
	if patchID <= 0 || delta == 0 {
		return
	}
	if err := r.patches.AddCommentCount(ctx, patchID, delta); err != nil {
		slog.Warn("comment: comment_count adjust failed (best-effort)",
			"patch_id", patchID, "delta", delta, "error", err)
	}
}

func (r *Repository) EnsureContributor(ctx context.Context, userID, patchID int) {
	if userID <= 0 || patchID <= 0 {
		return
	}
	if err := r.patches.EnsureContributor(ctx, userID, patchID); err != nil {
		slog.Warn("comment: contributor upsert failed (best-effort)",
			"patch_id", patchID, "user_id", userID, "error", err)
	}
}

// PatchOwner is 0 for a page this site has no row for.
func (r *Repository) PatchOwner(ctx context.Context, patchID int) int {
	uid, err := r.q.GetPatchOwner(ctx, patchID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("comment: page owner lookup failed", "patch_id", patchID, "error", err)
	}
	return uid
}

// ResourceRef is what a resource comment wall needs to know about its resource:
// who published it (the notification recipient) and which game it hangs off.
type ResourceRef struct {
	OwnerID   int
	GalgameID int
	Status    int
}

// ResourceRef answers pgx.ErrNoRows for a resource that is gone.
func (r *Repository) ResourceRef(ctx context.Context, resourceID int) (*ResourceRef, error) {
	row, err := r.q.GetResourceRef(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	return &ResourceRef{OwnerID: row.UserID, GalgameID: row.GalgameID, Status: row.Status}, nil
}

// ResourcePatchIDs answers a whole page of resource walls at once. A feed can
// carry fifty of them, and the resolver used to ask for each one on its own.
func (r *Repository) ResourcePatchIDs(ctx context.Context, resourceIDs []int) (map[int]int, error) {
	out := make(map[int]int, len(resourceIDs))
	if len(resourceIDs) == 0 {
		return out, nil
	}
	rows, err := r.q.ListResourcePatches(ctx, resourceIDs)
	for _, row := range rows {
		out[row.ID] = row.GalgameID
	}
	return out, err
}
