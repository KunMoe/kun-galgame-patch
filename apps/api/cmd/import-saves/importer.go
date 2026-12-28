package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/catalogv2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var importedAt = time.Date(2024, 10, 29, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))

type status string

const (
	statusOK          status = "ok"
	statusDryRun      status = "dry-run"
	statusSkipped     status = "skipped"
	statusWorkDeleted status = "work-deleted"
	statusWorkMissing status = "work-missing"
	statusFailed      status = "failed"
)

type result struct {
	assetID int64
	status  status
	msg     string
}

type catalog interface {
	GalgameBatch(ctx context.Context, ids []int, contentLimit string) ([]galgameClient.GalgameBrief, error)
	GetGalgame(ctx context.Context, gid int, contentLimit string) (*galgameClient.GalgameDetailEnvelope, error)
}

type fileStore interface {
	UploadFile(ctx context.Context, path, uploadName string, size int64, uploaderSub int) (string, int64, error)
	Delete(ctx context.Context, uuid string) error
}

type importer struct {
	db      *pgxpool.Pool
	catalog catalog
	files   fileStore
	root    string
	userID  int
	dryRun  bool
}

func (imp *importer) importWork(ctx context.Context, workID int, recs []saveRecord) []result {
	all := func(s status, msg string) []result {
		out := make([]result, len(recs))
		for i, r := range recs {
			out[i] = result{r.AssetID, s, msg}
		}
		return out
	}
	st, err := imp.ensurePage(ctx, workID)
	if err != nil {
		return all(statusFailed, "page: "+err.Error())
	}
	if st != statusOK {
		return all(st, "")
	}
	out := make([]result, 0, len(recs))
	for _, r := range recs {
		if ctx.Err() != nil {
			break
		}
		out = append(out, imp.importSave(ctx, r))
	}
	return out
}

func (imp *importer) importSave(ctx context.Context, r saveRecord) result {
	dup, err := database.Value[bool](ctx, imp.db, `SELECT EXISTS (SELECT 1 FROM patch_resource
		WHERE galgame_id = $1 AND user_id = $2 AND strpos(note, $3) > 0)`,
		r.WorkID, imp.userID, r.OriginalSHA256)
	if err != nil {
		return result{r.AssetID, statusFailed, "dedup: " + err.Error()}
	}
	if dup {
		return result{r.AssetID, statusSkipped, "already imported"}
	}
	if imp.dryRun {
		return result{r.AssetID, statusDryRun, ""}
	}
	uuid, size, err := imp.files.UploadFile(ctx, filepath.Join(imp.root, r.Path), r.Filename, r.Bytes, imp.userID)
	if err != nil {
		return result{r.AssetID, statusFailed, "upload: " + err.Error()}
	}
	if err := database.InTx(ctx, imp.db, func(tx pgx.Tx) error { return imp.insertSave(ctx, tx, r, uuid, size) }); err != nil {
		_ = imp.files.Delete(context.WithoutCancel(ctx), uuid)
		return result{r.AssetID, statusFailed, "db: " + err.Error()}
	}
	return result{r.AssetID, statusOK, uuid}
}

func (imp *importer) insertSave(ctx context.Context, tx pgx.Tx, r saveRecord, uuid string, size int64) error {
	resourceID, err := database.Value[int](ctx, tx, `
		INSERT INTO patch_resource (storage, artifact_uuid, name, size, note, type, language, platform, user_id, galgame_id,
			update_time, created, updated)
		VALUES ('s3', $1, $2, $3, $4, '["save"]', '["ja"]', '["windows"]', $5, $6, $7, $7, $7)
		RETURNING id`,
		uuid, resourceName(r), fmt.Sprintf("%.3f MB", float64(size)/(1024*1024)), resourceNote(r),
		imp.userID, r.WorkID, importedAt)
	if err != nil {
		return err
	}
	// PatchRepository.RecalculatePatchAggregates would do, but it moves
	// patch.updated to now.
	if _, err := tx.Exec(ctx, `
UPDATE patch p SET resource_count = p.resource_count + 1,
	type = COALESCE((SELECT jsonb_agg(DISTINCT v ORDER BY v) FROM patch_resource r, jsonb_array_elements_text(r.type) v WHERE r.galgame_id = p.id), '[]'),
	language = COALESCE((SELECT jsonb_agg(DISTINCT v ORDER BY v) FROM patch_resource r, jsonb_array_elements_text(r.language) v WHERE r.galgame_id = p.id), '[]'),
	platform = COALESCE((SELECT jsonb_agg(DISTINCT v ORDER BY v) FROM patch_resource r, jsonb_array_elements_text(r.platform) v WHERE r.galgame_id = p.id), '[]')
WHERE p.id = $1`, r.WorkID); err != nil {
		return err
	}
	if err := imp.ensureContributor(ctx, tx, r.WorkID); err != nil {
		return err
	}
	return markBackfill(ctx, tx, "key = $1", fmt.Sprintf("patch_resource:%d", resourceID))
}

// markBackfill keeps the community push of what this job wrote from
// notifying anyone: a backfill row never notifies.
func markBackfill(ctx context.Context, tx pgx.Tx, where string, arg any) error {
	_, err := tx.Exec(ctx, `UPDATE activity_push_queue SET backfill = true WHERE `+where, arg)
	return err
}

func (imp *importer) ensureContributor(ctx context.Context, tx pgx.Tx, workID int) error {
	n, err := database.Exec(ctx, tx, `
		INSERT INTO user_patch_contribute_relation (user_id, galgame_id, created, updated) VALUES ($1, $2, $3, $3)
		ON CONFLICT DO NOTHING`, imp.userID, workID, importedAt)
	if err != nil || n == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE patch SET contribute_count = contribute_count + 1 WHERE id = $1`, workID)
	return err
}

type pageState struct {
	ID               int
	IsStub           bool
	CatalogDeletedAt *time.Time
}

// ensurePage creates the work's page when it has none and adopts a stub, both
// dated importedAt and published unless a claim event hid the work; a page
// that already holds resources is left as it is.
func (imp *importer) ensurePage(ctx context.Context, workID int) (status, error) {
	pages, err := database.Rows[pageState](ctx, imp.db, `SELECT id, is_stub, catalog_deleted_at FROM patch WHERE id = $1`, workID)
	if err != nil {
		return "", err
	}
	if len(pages) > 0 {
		page := pages[0]
		if page.CatalogDeletedAt != nil {
			return statusWorkDeleted, nil
		}
		if !page.IsStub || imp.dryRun {
			return statusOK, nil
		}
		return statusOK, database.InTx(ctx, imp.db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE patch SET user_id = $3, is_stub = false, published = `+publishedUnlessHidden+`,
				created = $4, updated = $4, resource_update_time = $4 WHERE id = $1::int AND is_stub`,
				workID, catalogv2.ClaimStateHidden, imp.userID, importedAt); err != nil {
				return err
			}
			if err := imp.ensureContributor(ctx, tx, workID); err != nil {
				return err
			}
			return markBackfill(ctx, tx, "key IN (SELECT 'patch_resource:' || id FROM patch_resource WHERE galgame_id = $1)", workID)
		})
	}

	briefs, err := imp.catalog.GalgameBatch(ctx, []int{workID}, "")
	if err != nil {
		return "", err
	}
	var brief *galgameClient.GalgameBrief
	for i := range briefs {
		if briefs[i].ID == workID {
			brief = &briefs[i]
		}
	}
	if brief == nil {
		return statusWorkMissing, nil
	}
	if imp.dryRun {
		return statusOK, nil
	}
	vndb := brief.VndbID
	if vndb == "" {
		vndb = fmt.Sprintf("wiki-%d", workID)
	}
	var releaseDate *time.Time
	if env, err := imp.catalog.GetGalgame(ctx, workID, ""); err == nil && env != nil && env.Galgame.ReleaseDate != nil {
		releaseDate = filter.ParseGalgameReleaseDate(*env.Galgame.ReleaseDate)
	}
	err = database.InTx(ctx, imp.db, func(tx pgx.Tx) error {
		if err := patchRepo.EnsureUser(ctx, tx, imp.userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO patch (id, vndb_id, user_id, release_date, published, resource_update_time, created, updated)
			VALUES ($1::int, $3, $4, $5, `+publishedUnlessHidden+`, $6, $6, $6)`,
			workID, catalogv2.ClaimStateHidden, vndb, imp.userID, releaseDate, importedAt); err != nil {
			return err
		}
		return imp.ensureContributor(ctx, tx, workID)
	})
	if err != nil {
		if _, e := database.Value[int](ctx, imp.db, `SELECT id FROM patch WHERE id = $1`, workID); e == nil {
			return statusOK, nil
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return "", errors.Join(err, e)
		}
		return "", err
	}
	return statusOK, nil
}

// The same rule as PatchRepository.MarkIndexed: a work whose latest claim
// event hid it stays unpublished. $1 is the work, $2 the hidden state.
const publishedUnlessHidden = `COALESCE((SELECT to_state FROM claim_event_processed
	WHERE work_id = $1::int ORDER BY event_id DESC LIMIT 1), '') <> $2::text`
