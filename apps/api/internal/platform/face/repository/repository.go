package repository

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/face/repository/sqlcgen"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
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

// PatchFilter is the parsed query, every field already validated against a
// closed vocabulary by the service.
type PatchFilter struct {
	IDs      []int
	VndbIDs  []string
	WorkIDs  []int64
	Batch    bool
	Types    []string
	Language []string
	Platform []string
	// ContentLimit is "" for both gates open. A named gate keeps the rows
	// catalog has not been mirrored for yet, which is the same call the site's
	// own list makes: a stale NULL costs a short page, never an nsfw leak.
	ContentLimit string
	HasResources *bool
	Sort         string
	Offset       int
	Limit        int
}

var sortOrders = map[string]patchRepo.Order{
	"updated":   `patch.resource_update_time DESC, patch.id DESC`,
	"created":   `patch.created DESC, patch.id DESC`,
	"downloads": `patch.download DESC, patch.id DESC`,
	"views":     `patch.view DESC, patch.id DESC`,
}

// SortKeys is the collection's declared sort vocabulary, in the order the
// documentation lists them.
var SortKeys = []string{"updated", "created", "downloads", "views"}

func (f PatchFilter) where() database.Where {
	var w database.Where
	w.And(`patch.status = 0`)
	if f.Batch {
		whereAnchored(&w, f)
	}
	patchRepo.WhereAnyOf(&w, "patch.type", f.Types)
	patchRepo.WhereAnyOf(&w, "patch.language", f.Language)
	patchRepo.WhereAnyOf(&w, "patch.platform", f.Platform)
	patchRepo.WhereListable(&w, f.ContentLimit)
	if f.HasResources != nil {
		w.And(`(patch.resource_count > 0) = ?`, *f.HasResources)
	}
	return w
}

// whereAnchored ORs the anchors a caller may arrive by. A `catalog:<n>` token
// and a bare page id are the same number since migration 037, so both land on
// patch.id; the vndb key is this site's own string and still needs its own
// column. The two used to be separate id spaces matched column by column.
func whereAnchored(w *database.Where, f PatchFilter) {
	ids := slices.Clone(f.WorkIDs)
	for _, id := range f.IDs {
		ids = append(ids, int64(id))
	}
	w.And(`patch.id = ANY(?::bigint[]) OR patch.vndb_id = ANY(?::text[])`, ids, f.VndbIDs)
}

func (r *Repository) ListPatches(ctx context.Context, f PatchFilter) ([]patchModel.Patch, error) {
	order, ok := sortOrders[f.Sort]
	if !ok {
		order = sortOrders["updated"]
	}
	offset := f.Offset
	if f.Batch {
		offset = 0
	}
	return r.patches.QueryPatches(ctx, f.where(), order, offset, f.Limit)
}

func (r *Repository) CountPatches(ctx context.Context, f PatchFilter) (int64, error) {
	return r.patches.CountPatches(ctx, f.where())
}

// GetPatch answers pgx.ErrNoRows for a page the face does not show.
func (r *Repository) GetPatch(ctx context.Context, id int) (*patchModel.Patch, error) {
	var w database.Where
	w.And(`patch.id = ? AND patch.status = 0`, id)
	w.And(patchRepo.LivePage)
	return first(r.patches.QueryPatches(ctx, w, `patch.id`, 0, 1))
}

func first[T any](rows []T, err error) (*T, error) {
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, pgx.ErrNoRows
	}
	return &rows[0], nil
}

// liveResources only ever selects live rows. status 1 is a resource its
// publisher disabled and status 2 one moderation hid; both are 404 on every
// public surface of the site, and this face is one. So is a resource of a work
// catalog deleted.
func liveResources() database.Where {
	var w database.Where
	w.And(`patch_resource.status = 0`)
	w.And(patchRepo.LiveResource)
	return w
}

func resourcesOf(patchID int, types []string) database.Where {
	w := liveResources()
	w.And(`patch_resource.galgame_id = ?`, patchID)
	patchRepo.WhereAnyOf(&w, "patch_resource.type", types)
	return w
}

const newestUpload patchRepo.Order = `patch_resource.update_time DESC, patch_resource.id DESC`

func (r *Repository) ListResources(ctx context.Context, patchID int, types []string, offset, limit int) ([]patchModel.PatchResource, error) {
	return r.patches.QueryResources(ctx, resourcesOf(patchID, types), newestUpload, offset, limit)
}

func (r *Repository) CountResources(ctx context.Context, patchID int, types []string) (int64, error) {
	return r.patches.CountResources(ctx, resourcesOf(patchID, types))
}

// ResourcesForPatches is the include=resources lane: one query for the whole
// page rather than one per row.
func (r *Repository) ResourcesForPatches(ctx context.Context, patchIDs []int) ([]patchModel.PatchResource, error) {
	if len(patchIDs) == 0 {
		return nil, nil
	}
	w := liveResources()
	w.And(`patch_resource.galgame_id = ANY(?::int[])`, patchIDs)
	return r.patches.QueryResources(ctx, w, `patch_resource.galgame_id ASC, `+newestUpload, 0, 0)
}

// GetResource answers pgx.ErrNoRows for a resource the face does not show.
func (r *Repository) GetResource(ctx context.Context, id int) (*patchModel.PatchResource, error) {
	w := liveResources()
	w.And(`patch_resource.id = ?`, id)
	return first(r.patches.QueryResources(ctx, w, `patch_resource.id`, 0, 1))
}

// GetRepack answers nil for a resource without one.
func (r *Repository) GetRepack(ctx context.Context, resourceID int) (*patchModel.PatchResourceRepack, error) {
	k, err := r.q.GetRepack(ctx, resourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &patchModel.PatchResourceRepack{
		ResourceID: k.ResourceID, ArtifactUUID: k.ArtifactUUID, SourceArtifactUUID: k.SourceArtifactUUID,
		Blake3: k.Blake3, Bytes: k.Bytes, FileCount: k.FileCount, SourceBlake3: k.SourceBlake3, CreatedAt: k.CreatedAt,
	}, nil
}

func (r *Repository) IsNormalized(ctx context.Context, artifactUUID string) (bool, error) {
	return r.q.IsForgeZip(ctx, artifactUUID)
}

type ChangeRow = sqlcgen.ListChangesRow

func (r *Repository) ListChanges(ctx context.Context, afterTxid, afterSeq int64, limit int) ([]ChangeRow, error) {
	return r.q.ListChanges(ctx, sqlcgen.ListChangesParams{
		AfterTxid: strconv.FormatInt(afterTxid, 10), AfterSeq: afterSeq, PageLimit: limit,
	})
}
