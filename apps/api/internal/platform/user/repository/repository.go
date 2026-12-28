package repository

import (
	"context"
	"log/slog"

	"kun-galgame-patch-api/internal/infrastructure/database"
	authModel "kun-galgame-patch-api/internal/platform/auth/model"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/internal/platform/user/repository/sqlcgen"
)

type UserRepository struct {
	q       *sqlcgen.Queries
	patches *patchRepo.PatchRepository
}

func New(db database.Conn, patches *patchRepo.PatchRepository) *UserRepository {
	return &UserRepository{q: sqlcgen.New(db), patches: patches}
}

func (r *UserRepository) FindByID(ctx context.Context, id int) (*authModel.User, error) {
	row, err := r.q.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	user := authModel.User(row)
	return &user, nil
}

func (r *UserRepository) Exists(ctx context.Context, id int) (bool, error) {
	return r.q.UserExists(ctx, id)
}

func (r *UserRepository) Moemoepoint(ctx context.Context, id int) (int, error) {
	return r.q.GetMoemoepoint(ctx, id)
}

// CheckIn reports whether this was the day's first check-in.
func (r *UserRepository) CheckIn(ctx context.Context, userID int) (bool, error) {
	n, err := r.q.CheckIn(ctx, userID)
	return n > 0, err
}

func (r *UserRepository) CountUserPatches(ctx context.Context, userID int) int64 {
	var w database.Where
	w.And(`patch.user_id = ?`, userID)
	w.And(patchRepo.LivePage)
	n, err := r.patches.CountPatches(ctx, w)
	return countOrLog(n, err, "patches", userID)
}

func (r *UserRepository) CountUserResources(ctx context.Context, userID int) int64 {
	n, err := r.patches.CountResources(ctx, whereResourcesOf(userID))
	return countOrLog(n, err, "resources", userID)
}

func (r *UserRepository) CountPublishedPatchResources(ctx context.Context, userID int) int64 {
	var w database.Where
	w.And(`patch_resource.user_id = ? AND patch_resource.status = 0`, userID)
	w.And(patchRepo.LiveResource)
	n, err := r.patches.CountResources(ctx, w)
	return countOrLog(n, err, "published_resources", userID)
}

func countOrLog(n int64, err error, what string, userID int) int64 {
	if err != nil {
		slog.Warn("user profile count failed", "what", what, "user_id", userID, "error", err)
	}
	return n
}

func (r *UserRepository) GetUserPatches(ctx context.Context, userID, offset, limit int, includeEmpty bool, contentLimit string) ([]patchModel.Patch, int64, error) {
	var w database.Where
	w.And(`patch.user_id = ?`, userID)
	whereOnShelf(&w, includeEmpty, contentLimit)
	return r.patches.PagePatches(ctx, w, patchRepo.PatchesNewest, offset, limit)
}

func (r *UserRepository) GetUserResources(ctx context.Context, userID, offset, limit int) ([]patchModel.PatchResource, int64, error) {
	return r.patches.PageResources(ctx, whereResourcesOf(userID), patchRepo.ResourcesNewest, offset, limit)
}

func (r *UserRepository) GetUserContributions(ctx context.Context, userID, offset, limit int, includeEmpty bool, contentLimit string) ([]patchModel.Patch, int64, error) {
	var w database.Where
	w.And(`patch.id IN (SELECT galgame_id FROM user_patch_contribute_relation WHERE user_id = ?)`, userID)
	whereOnShelf(&w, includeEmpty, contentLimit)
	return r.patches.PagePatches(ctx, w, patchRepo.PatchesNewest, offset, limit)
}

// GetUserFavoritesByIDs draws a shelf from an id list: favourites are catalog
// folder memberships, so the set arrives over HTTP.
func (r *UserRepository) GetUserFavoritesByIDs(ctx context.Context, patchIDs []int, offset, limit int, includeEmpty bool, contentLimit string) ([]patchModel.Patch, int64, error) {
	if len(patchIDs) == 0 {
		return []patchModel.Patch{}, 0, nil
	}
	return r.patches.PagePatches(ctx, whereFavorites(patchIDs, includeEmpty, contentLimit), patchRepo.PatchesNewest, offset, limit)
}

// CountUserFavoritesByIDs is the profile header's number, taken off the very
// conditions the tab's page is taken off. Counted any other way the header and
// the list disagree the moment the reader's NSFW gate hides a row.
func (r *UserRepository) CountUserFavoritesByIDs(ctx context.Context, patchIDs []int, includeEmpty bool, contentLimit string) (int64, error) {
	if len(patchIDs) == 0 {
		return 0, nil
	}
	return r.patches.CountPatches(ctx, whereFavorites(patchIDs, includeEmpty, contentLimit))
}

func whereFavorites(patchIDs []int, includeEmpty bool, contentLimit string) database.Where {
	var w database.Where
	w.And(`patch.id = ANY(?::int[])`, patchIDs)
	whereOnShelf(&w, includeEmpty, contentLimit)
	return w
}

func whereOnShelf(w *database.Where, includeEmpty bool, contentLimit string) {
	if !includeEmpty {
		w.And(`patch.resource_count > 0`)
	}
	patchRepo.WhereListable(w, contentLimit)
}

func whereResourcesOf(userID int) database.Where {
	var w database.Where
	w.And(`patch_resource.user_id = ? AND patch_resource.status <> 2`, userID)
	w.And(patchRepo.LiveResource)
	return w
}
