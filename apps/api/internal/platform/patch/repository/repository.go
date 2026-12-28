// Package repository reads and writes the pages of this site and the patch
// resources on them. Other domains read those two tables through it.
package repository

import (
	"context"
	"errors"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/repository/sqlcgen"
	"kun-galgame-patch-api/pkg/catalogv2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrForeignResource = errors.New("resource does not belong to this page")

type PatchRepository struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

func New(pool *pgxpool.Pool) *PatchRepository {
	return &PatchRepository{pool: pool, q: sqlcgen.New(pool)}
}

func (r *PatchRepository) inTx(ctx context.Context, fn func(*sqlcgen.Queries) error) error {
	return database.InTx(ctx, r.pool, func(tx pgx.Tx) error { return fn(r.q.WithTx(tx)) })
}

// GetPatch answers pgx.ErrNoRows for a page that does not exist.
func (r *PatchRepository) GetPatch(ctx context.Context, id int) (*model.Patch, error) {
	row, err := r.q.GetPatch(ctx, id)
	if err != nil {
		return nil, err
	}
	p := patchFromRow(row)
	return &p, nil
}

// ListPatches keeps the order of ids and drops the ones without a page. A
// folder is shared with the forum, so a shelf routinely holds games that were
// never published here.
func (r *PatchRepository) ListPatches(ctx context.Context, ids []int) ([]model.Patch, error) {
	byID, err := r.PatchMap(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]model.Patch, 0, len(byID))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *PatchRepository) PatchMap(ctx context.Context, ids []int) (map[int]model.Patch, error) {
	out := make(map[int]model.Patch, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListPatchesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = patchFromRow(row)
	}
	return out, nil
}

func (r *PatchRepository) ExistingPatchIDs(ctx context.Context, ids []int) (map[int]bool, error) {
	out := make(map[int]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	found, err := r.q.ListExistingPatchIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range found {
		out[id] = true
	}
	return out, nil
}

// Sitemap lists every page and resource a search engine may index, newest first.
func (r *PatchRepository) Sitemap(ctx context.Context) (pages, resources []model.SitemapEntry, err error) {
	works, err := r.q.ListSitemapPages(ctx)
	if err != nil {
		return nil, nil, err
	}
	files, err := r.q.ListSitemapResources(ctx)
	if err != nil {
		return nil, nil, err
	}
	pages, resources = make([]model.SitemapEntry, len(works)), make([]model.SitemapEntry, len(files))
	for i, row := range works {
		pages[i] = model.SitemapEntry(row)
	}
	for i, row := range files {
		resources[i] = model.SitemapEntry(row)
	}
	return pages, resources, nil
}

// CreatePatch opens a page with its publisher as the first contributor.
func (r *PatchRepository) CreatePatch(ctx context.Context, p *model.Patch) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if err := q.CreatePatch(ctx, sqlcgen.CreatePatchParams{
			ID: p.ID, VndbID: p.VndbID, UserID: p.UserID, ReleaseDate: p.ReleaseDate,
		}); err != nil {
			return err
		}
		return addContributor(ctx, q, p.UserID, p.ID)
	})
}

// CreateStub opens a page nobody has published to yet, for the first resource
// to hang from. An existing page is left alone.
func (r *PatchRepository) CreateStub(ctx context.Context, id int, vndbID string, userID int) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if userID > 0 {
			if err := q.EnsureUser(ctx, userID); err != nil {
				return err
			}
		}
		return q.CreateStubPatch(ctx, sqlcgen.CreateStubPatchParams{ID: id, VndbID: vndbID, UserID: userID})
	})
}

// AdoptStub hands a stub to its publisher, and reports whether it was one.
func (r *PatchRepository) AdoptStub(ctx context.Context, id, userID int) (bool, error) {
	adopted := false
	err := r.inTx(ctx, func(q *sqlcgen.Queries) error {
		n, err := q.AdoptStubPatch(ctx, sqlcgen.AdoptStubPatchParams{ID: id, UserID: userID})
		if err != nil || n == 0 {
			return err
		}
		adopted = true
		return addContributor(ctx, q, userID, id)
	})
	return adopted, err
}

func (r *PatchRepository) SetVndbID(ctx context.Context, id int, vndbID string) error {
	return r.q.SetPatchVndbID(ctx, sqlcgen.SetPatchVndbIDParams{ID: id, VndbID: vndbID})
}

func (r *PatchRepository) TouchResourceUpdateTime(ctx context.Context, id int) error {
	return r.q.TouchResourceUpdateTime(ctx, id)
}

// MarkIndexed publishes the page on a resource landing.
func (r *PatchRepository) MarkIndexed(ctx context.Context, id int) error {
	return MarkIndexed(ctx, r.pool, id)
}

// MarkIndexed is PatchRepository.MarkIndexed inside a caller's transaction.
func MarkIndexed(ctx context.Context, db database.Conn, id int) error {
	q := sqlcgen.New(db)
	if err := q.ClearPatchStub(ctx, id); err != nil {
		return err
	}
	return q.PublishPatch(ctx, sqlcgen.PublishPatchParams{ID: id, HiddenState: catalogv2.ClaimStateHidden})
}

// Unpublish takes the page out of the index, inside a caller's transaction.
func Unpublish(ctx context.Context, db database.Conn, id int) error {
	return sqlcgen.New(db).UnpublishPatch(ctx, id)
}

func (r *PatchRepository) DeletePatch(ctx context.Context, id int) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if err := q.DeletePatchMessages(ctx, id); err != nil {
			return err
		}
		return q.DeletePatch(ctx, id)
	})
}

func (r *PatchRepository) IncrementView(ctx context.Context, id int) error {
	return r.q.IncrementPatchView(ctx, id)
}

func (r *PatchRepository) RandomPatchIDs(ctx context.Context, n int, includeEmpty bool) ([]int, error) {
	return r.q.ListRandomPatchIDs(ctx, sqlcgen.ListRandomPatchIDsParams{IncludeEmpty: includeEmpty, PageLimit: n})
}

func (r *PatchRepository) AddResourceCount(ctx context.Context, id, delta int) error {
	return r.q.AddResourceCount(ctx, sqlcgen.AddResourceCountParams{ID: id, Delta: delta})
}

func (r *PatchRepository) AddCommentCount(ctx context.Context, id, delta int) error {
	return r.q.AddCommentCount(ctx, sqlcgen.AddCommentCountParams{ID: id, Delta: delta})
}

func (r *PatchRepository) AddFavoriteCount(ctx context.Context, id, delta int) error {
	return r.q.AddFavoriteCount(ctx, sqlcgen.AddFavoriteCountParams{ID: id, Delta: delta})
}

func (r *PatchRepository) RecalculatePatchAggregates(ctx context.Context, id int) error {
	return r.q.RecalculatePatchFacets(ctx, id)
}

func (r *PatchRepository) GetContributorIDs(ctx context.Context, patchID int) ([]int, error) {
	return r.q.ListContributorIDs(ctx, patchID)
}

func (r *PatchRepository) EnsureContributor(ctx context.Context, userID, patchID int) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error { return addContributor(ctx, q, userID, patchID) })
}

func addContributor(ctx context.Context, q *sqlcgen.Queries, userID, patchID int) error {
	n, err := q.AddContributor(ctx, sqlcgen.AddContributorParams{UserID: userID, GalgameID: patchID})
	if err != nil || n == 0 {
		return err
	}
	return q.IncrementContributeCount(ctx, patchID)
}

// EnsureUser writes the local account row the foreign keys point at.
func (r *PatchRepository) EnsureUser(ctx context.Context, userID int) error {
	return EnsureUser(ctx, r.pool, userID)
}

// EnsureUser is PatchRepository.EnsureUser inside a caller's transaction.
func EnsureUser(ctx context.Context, db database.Conn, userID int) error {
	return sqlcgen.New(db).EnsureUser(ctx, userID)
}

// LocalUserIDs narrows central accounts to the ones this site has a row for.
func (r *PatchRepository) LocalUserIDs(ctx context.Context, ids []int64, except int) ([]int, error) {
	return r.q.ListLocalUserIDs(ctx, sqlcgen.ListLocalUserIDsParams{Ids: ids, ExceptUser: except})
}

// A page id can move twice for unrelated reasons, and the two must not be
// looked up on the same URL. See migration 037: `legacy` rows name a pre-037
// page number and are honoured only by the /patch/<n> shim, because that same
// number is usually also a live catalog work with a legitimate /galgame/<n> of
// its own. `merge` rows name a catalog work that catalog merged away, which
// stops being a work at all and is therefore unambiguous on the new path.
const (
	RedirectScopeLegacy = "legacy"
	RedirectScopeMerge  = "merge"
)

// LegacyRedirect answers the /patch/<n> shim: where the page that used to carry
// this number lives now.
func (r *PatchRepository) LegacyRedirect(ctx context.Context, oldID int) (int, bool) {
	return r.redirectTarget(ctx, RedirectScopeLegacy, oldID)
}

// MergeRedirect answers /galgame/<id> once catalog has merged that work away.
func (r *PatchRepository) MergeRedirect(ctx context.Context, workID int) (int, bool) {
	return r.redirectTarget(ctx, RedirectScopeMerge, workID)
}

func (r *PatchRepository) redirectTarget(ctx context.Context, scope string, oldID int) (int, bool) {
	if oldID <= 0 {
		return 0, false
	}
	newID, err := r.q.GetRedirect(ctx, sqlcgen.GetRedirectParams{Scope: scope, OldID: oldID})
	return newID, err == nil && newID > 0
}
