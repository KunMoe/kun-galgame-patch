package repository

import (
	"context"
	"encoding/json"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	adminModel "kun-galgame-patch-api/internal/platform/admin/model"
	"kun-galgame-patch-api/internal/platform/admin/repository/sqlcgen"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AdminRepository struct {
	pool    *pgxpool.Pool
	q       *sqlcgen.Queries
	patches *patchRepo.PatchRepository
}

func New(pool *pgxpool.Pool, patches *patchRepo.PatchRepository) *AdminRepository {
	return &AdminRepository{pool: pool, q: sqlcgen.New(pool), patches: patches}
}

func (r *AdminRepository) GetResources(ctx context.Context, search string, offset, limit int) ([]patchModel.PatchResource, int64, error) {
	var w database.Where
	if search != "" {
		like := "%" + search + "%"
		w.And(`patch_resource.name ILIKE ? OR patch_resource.content ILIKE ?`, like, like)
	}
	return r.patches.PageResources(ctx, w, patchRepo.ResourcesNewest, offset, limit)
}

func (r *AdminRepository) UpdateResource(ctx context.Context, resourceID int, note string) error {
	return r.q.SetResourceNote(ctx, sqlcgen.SetResourceNoteParams{ID: resourceID, Note: note})
}

func (r *AdminRepository) GetAllPatches(ctx context.Context, search string, offset, limit int) ([]patchModel.Patch, int64, error) {
	var w database.Where
	if search != "" {
		w.And(`patch.vndb_id ILIKE ?`, "%"+search+"%")
	}
	return r.patches.PagePatches(ctx, w, patchRepo.PatchesNewest, offset, limit)
}

// Comment totals are gone from both of these. They are posts in the community
// primitive, which counts per author and per thread but has no site-wide total
// and no "created since" face, so the dashboard prints the counts it can still
// answer rather than the frozen table's snapshot.
func (r *AdminRepository) GetStats(ctx context.Context, since time.Time) (sqlcgen.CountSinceRow, error) {
	return r.q.CountSince(ctx, sqlcgen.CountSinceParams{Since: since, SinceText: since.Format(time.RFC3339)})
}

func (r *AdminRepository) GetStatsSum(ctx context.Context) (sqlcgen.CountAllRow, error) {
	return r.q.CountAll(ctx)
}

func (r *AdminRepository) GetResourceFileHistory(ctx context.Context, resourceID, offset, limit int) ([]patchModel.PatchResourceFileHistory, int64, error) {
	total, err := r.q.CountFileHistory(ctx, resourceID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.q.ListFileHistory(ctx, sqlcgen.ListFileHistoryParams{ResourceID: resourceID, PageOffset: offset, PageLimit: limit})
	out := make([]patchModel.PatchResourceFileHistory, len(rows))
	for i, h := range rows {
		out[i] = patchModel.PatchResourceFileHistory{
			ID: h.ID, ResourceID: h.ResourceID, OldStorage: h.OldStorage, OldS3Key: h.OldS3Key,
			OldArtifactUUID: h.OldArtifactUUID, OldBlake3: h.OldBlake3, OldSize: h.OldSize, OldContent: h.OldContent,
			Reason: h.Reason, ActorID: h.ActorID, ActorRole: h.ActorRole, CreatedAt: h.CreatedAt,
		}
	}
	return out, total, err
}

func (r *AdminRepository) GetLogs(ctx context.Context, offset, limit int) ([]adminModel.AdminLog, int64, error) {
	total, err := r.q.CountLogs(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.q.ListLogs(ctx, sqlcgen.ListLogsParams{PageOffset: offset, PageLimit: limit})
	out := make([]adminModel.AdminLog, len(rows))
	for i, l := range rows {
		out[i] = adminModel.AdminLog{
			ID: l.ID, Type: l.Type, Content: l.Content, Status: l.Status, UserID: l.UserID,
			Created: l.Created, Updated: l.Updated,
		}
	}
	return out, total, err
}

func (r *AdminRepository) CreateLog(ctx context.Context, adminUID int, logType string, data any) error {
	content, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return r.q.CreateLog(ctx, sqlcgen.CreateLogParams{Type: logType, Content: string(content), UserID: adminUID})
}

func (r *AdminRepository) GetOrphanCandidateIDs(ctx context.Context) ([]int, error) {
	return r.q.ListOrphanCandidateIDs(ctx)
}

func (r *AdminRepository) GetOrphanPatches(ctx context.Context, offset, limit int, excludeIDs []int) ([]patchModel.Patch, int64, error) {
	var w database.Where
	w.And(`patch.vndb_id !~ '^v[0-9]+$'`)
	w.And(patchRepo.LivePage)
	patchRepo.WhereNotIn(&w, "patch.id", excludeIDs)
	const mostCarried patchRepo.Order = `patch.resource_count DESC, patch.comment_count DESC, patch.favorite_count DESC, patch.id ASC`
	return r.patches.PagePatches(ctx, w, mostCarried, offset, limit)
}

func (r *AdminRepository) CountOrphanPatches(ctx context.Context, excludeIDs []int) (pending, badVndb int64, err error) {
	if excludeIDs == nil {
		excludeIDs = []int{}
	}
	n, err := r.q.CountOrphans(ctx, excludeIDs)
	return n.Pending, n.BadVndb, err
}
