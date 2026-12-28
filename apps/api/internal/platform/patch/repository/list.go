package repository

import (
	"context"
	"encoding/json"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/repository/sqlcgen"

	"github.com/jackc/pgx/v5"
)

const (
	patchColumns = `patch.id, patch.vndb_id, patch.status, patch.download, patch.view, patch.type, patch.language,
		patch.platform, patch.user_id, patch.created, patch.updated, patch.resource_update_time, patch.favorite_count,
		patch.contribute_count, patch.comment_count, patch.resource_count, patch.release_date, patch.is_stub,
		patch.creator_id, patch.published, patch.content_limit, patch.bangumi_id, patch.catalog_deleted_at,
		patch.catalog_deleted_reason`
	resourceColumns = `patch_resource.id, patch_resource.storage, patch_resource.size, patch_resource.code,
		patch_resource.password, patch_resource.note, patch_resource.blake3, patch_resource.content,
		patch_resource.type, patch_resource.language, patch_resource.platform, patch_resource.download,
		patch_resource.status, patch_resource.user_id, patch_resource.galgame_id, patch_resource.created,
		patch_resource.updated, patch_resource.model_name, patch_resource.name, patch_resource.update_time,
		patch_resource.localization_group_name, patch_resource.like_count, patch_resource.s3_key,
		patch_resource.artifact_uuid, patch_resource.archive_comment, patch_resource.display_order`

	// LivePage and LiveResource keep a work catalog deleted (051) off a public
	// read, for a page or a resource. Its rows stay in the tables and come back
	// with the work.
	LivePage     = `patch.catalog_deleted_at IS NULL`
	LiveResource = `NOT EXISTS (SELECT 1 FROM patch deleted_work
		WHERE deleted_work.id = patch_resource.galgame_id AND deleted_work.catalog_deleted_at IS NOT NULL)`
)

// Order is an ORDER BY this package vouches for: it is written into the
// statement as it is.
type Order string

const (
	PatchesNewest   Order = `patch.created DESC, patch.id DESC`
	ResourcesNewest Order = `patch_resource.created DESC, patch_resource.id DESC`
)

// WhereListable narrows a patch query to the rows that survive enrichment for
// this reader, so a page and its count agree.
//
// What actually hides a work is catalog's own gate, applied when the page is
// hydrated; patch.content_limit (032) only decides which ids get that far. NULL
// means "not mirrored yet" and passes — which is why the column could ship
// ahead of its sync, and why a stale value costs a short row and never a leak.
// A work catalog deleted (051) hydrates under no gate at all.
func WhereListable(w *database.Where, contentLimit string) {
	w.And(LivePage)
	if contentLimit == "sfw" || contentLimit == "nsfw" {
		w.And(`patch.content_limit IS NULL OR patch.content_limit = ?`, contentLimit)
	}
}

// WhereNotIn leaves out the rows whose column is one of ids.
//
// NOT IN (SELECT unnest) rather than <> ALL: once pgx's cached statement runs
// on a generic plan, <> ALL compares every row against the whole array — 100k
// rows against 49k ids took 5.9 s; this hashes them in 12 ms.
func WhereNotIn(w *database.Where, column string, ids []int) {
	if len(ids) > 0 {
		w.And(column+` NOT IN (SELECT unnest(?::int[]))`, ids)
	}
}

// WhereAnyOf keeps the rows whose jsonb array column holds any of values:
// ticking two languages asks for either, not for a game whose patches cover both.
func WhereAnyOf(w *database.Where, column string, values []string) {
	if len(values) == 0 {
		return
	}
	docs := make([]string, len(values))
	for i, v := range values {
		b, _ := json.Marshal([]string{v})
		docs[i] = string(b)
	}
	w.And(column+` @> ANY(?::text[]::jsonb[])`, docs)
}

func (r *PatchRepository) CountPatches(ctx context.Context, w database.Where) (int64, error) {
	return database.Value[int64](ctx, r.pool, `SELECT count(*) FROM patch`+w.SQL(), w.Args()...)
}

// QueryPatches lists the pages w selects. A limit of 0 is no limit.
func (r *PatchRepository) QueryPatches(ctx context.Context, w database.Where, order Order, offset, limit int) ([]model.Patch, error) {
	sql := `SELECT ` + patchColumns + ` FROM patch` + w.SQL() + ` ORDER BY ` + string(order) + page(&w, offset, limit)
	rows, err := database.Rows[sqlcgen.Patch](ctx, r.pool, sql, w.Args()...)
	if err != nil {
		return nil, err
	}
	out := make([]model.Patch, len(rows))
	for i, row := range rows {
		out[i] = patchFromRow(row)
	}
	return out, nil
}

// PagePatches is QueryPatches with the count its pager needs.
func (r *PatchRepository) PagePatches(ctx context.Context, w database.Where, order Order, offset, limit int) ([]model.Patch, int64, error) {
	total, err := r.CountPatches(ctx, w)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.QueryPatches(ctx, w, order, offset, limit)
	return rows, total, err
}

// from is what the resource lists read. The join is LEFT: a resource whose page
// row went missing is still a row every list shows.
const fromResources = ` FROM patch_resource LEFT JOIN patch ON patch.id = patch_resource.galgame_id`

func (r *PatchRepository) CountResources(ctx context.Context, w database.Where) (int64, error) {
	return database.Value[int64](ctx, r.pool, `SELECT count(*)`+fromResources+w.SQL(), w.Args()...)
}

func (r *PatchRepository) QueryResources(ctx context.Context, w database.Where, order Order, offset, limit int) ([]model.PatchResource, error) {
	sql := `SELECT ` + resourceColumns + fromResources + w.SQL() + ` ORDER BY ` + string(order) + page(&w, offset, limit)
	rows, err := r.pool.Query(ctx, sql, w.Args()...)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[sqlcgen.PatchResource])
	return resourcesFromRows(found), err
}

func (r *PatchRepository) PageResources(ctx context.Context, w database.Where, order Order, offset, limit int) ([]model.PatchResource, int64, error) {
	total, err := r.CountResources(ctx, w)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.QueryResources(ctx, w, order, offset, limit)
	return rows, total, err
}

// ResourceText is what a keyword is looked for in. Migration 064 indexes this
// very expression, so the two change together or a search reads the whole table.
const ResourceText = `(patch_resource.name || E'\n' || patch_resource.note || E'\n' || patch_resource.model_name
	|| E'\n' || patch_resource.localization_group_name)`

// SearchResources is PageResources for a keyword. It finds the matching rows
// once: counting them and then reading a page of them took two scans.
func (r *PatchRepository) SearchResources(ctx context.Context, w database.Where, order Order, offset, limit int) ([]model.PatchResource, int64, error) {
	sql := `WITH hit AS MATERIALIZED (SELECT patch_resource.id, row_number() OVER (ORDER BY ` + string(order) + `) AS place` +
		fromResources + w.SQL() + `) SELECT (SELECT count(*) FROM hit), ARRAY(SELECT id FROM hit ORDER BY place` + page(&w, offset, limit) + `)`
	var total int64
	var ids []int
	if err := r.pool.QueryRow(ctx, sql, w.Args()...).Scan(&total, &ids); err != nil {
		return nil, 0, err
	}
	var found database.Where
	found.And(`patch_resource.id = ANY(?::int[])`, ids)
	rows, err := r.QueryResources(ctx, found, Order(found.Bind(`array_position(?::int[], patch_resource.id)`, ids)), 0, 0)
	return rows, total, err
}

func page(w *database.Where, offset, limit int) string {
	if limit <= 0 {
		return ""
	}
	return w.Bind(` LIMIT ? OFFSET ?`, limit, offset)
}

// WhereReleased narrows by the page's release date; nil bounds and no months
// ask for nothing.
func WhereReleased(w *database.Where, from, to *time.Time, months []int) {
	if from != nil {
		w.And(`patch.release_date >= ?`, *from)
	}
	if to != nil {
		w.And(`patch.release_date <= ?`, *to)
	}
	if len(months) > 0 {
		w.And(`EXTRACT(MONTH FROM patch.release_date)::int = ANY(?::int[])`, months)
	}
}
