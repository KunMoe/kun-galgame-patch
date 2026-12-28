package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/artifactclient"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type status string

const (
	statusOK             status = "ok"
	statusSkipped        status = "skipped"
	statusDryRun         status = "dry-run"
	statusUnrecognized   status = "unrecognized"
	statusCatalogMissing status = "catalog-missing"
	statusFailed         status = "failed"
)

type fileResult struct {
	file   string
	status status
	msg    string
}

type Importer struct {
	db      *pgxpool.Pool
	repo    *patchRepo.PatchRepository
	galgame *galgameClient.Client
	art     *artifactclient.Client
	userID  int
	dryRun  bool
	touched map[int]struct{}
}

func (imp *Importer) processFile(ctx context.Context, path string) fileResult {
	name := filepath.Base(path)

	p := parsePatchFileName(path)
	if p == nil {
		return fileResult{name, statusUnrecognized, "unrecognized filename"}
	}

	exists, galgameID, err := imp.galgame.CheckGalgameByVndbID(ctx, p.VndbID)
	if err != nil {
		return fileResult{name, statusFailed, "catalog check: " + err.Error()}
	}
	if !exists {
		return fileResult{name, statusCatalogMissing, "vndb " + p.VndbID + " not in catalog"}
	}
	if imp.touched != nil {
		imp.touched[galgameID] = struct{}{}
	}

	sanitized := sanitizeFileName(p.FileName)
	if _, err := imp.findResource(ctx, galgameID, sanitized); err == nil {
		return fileResult{name, statusSkipped, "already imported"}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fileResult{name, statusFailed, "dedup: " + err.Error()}
	}

	fi, err := os.Stat(path)
	if err != nil {
		return fileResult{name, statusFailed, err.Error()}
	}
	if fi.Size() == 0 {
		return fileResult{name, statusSkipped, "empty placeholder file"}
	}

	if imp.dryRun {
		return fileResult{name, statusDryRun, fmt.Sprintf("would import -> galgame %d", galgameID)}
	}

	if err := imp.ensurePatch(ctx, galgameID, p.VndbID); err != nil {
		return fileResult{name, statusFailed, "ensure patch: " + err.Error()}
	}
	slog.Info("uploading", "file", name, "galgame", galgameID, "size", formatSize(fi.Size()))
	uuid, size, err := imp.art.UploadFile(ctx, path, sanitized, fi.Size(), imp.userID)
	if err != nil {
		return fileResult{name, statusFailed, "upload: " + err.Error()}
	}

	if err := imp.createResource(ctx, galgameID, p, sanitized, uuid, size); err != nil {
		return fileResult{name, statusFailed, "db: " + err.Error()}
	}
	return fileResult{name, statusOK, fmt.Sprintf("galgame %d, %s, %s", galgameID, formatSize(size), uuid)}
}

func (imp *Importer) ensurePatch(ctx context.Context, galgameID int, vndbID string) error {
	if _, err := imp.repo.GetPatch(ctx, galgameID); err == nil {
		_ = imp.repo.EnsureContributor(ctx, imp.userID, galgameID)
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("get patch: %w", err)
	}

	var releaseDate *time.Time
	if env, gErr := imp.galgame.GetGalgame(ctx, galgameID, ""); gErr == nil && env != nil && env.Galgame.ReleaseDate != nil {
		releaseDate = filter.ParseGalgameReleaseDate(*env.Galgame.ReleaseDate)
	}

	err := imp.repo.CreatePatch(ctx, &model.Patch{ID: galgameID, VndbID: vndbID, UserID: imp.userID, ReleaseDate: releaseDate})
	if err != nil {
		if _, e := imp.repo.GetPatch(ctx, galgameID); e == nil {
			return nil
		}
		return fmt.Errorf("create patch: %w", err)
	}
	return nil
}

// findResource answers pgx.ErrNoRows for a file this account has not imported.
func (imp *Importer) findResource(ctx context.Context, galgameID int, sanitized string) (*model.PatchResource, error) {
	id, err := database.Value[int](ctx, imp.db, `SELECT id FROM patch_resource
		WHERE galgame_id = $1 AND user_id = $2 AND (name = $3 OR strpos(note, $3) > 0) ORDER BY id LIMIT 1`,
		galgameID, imp.userID, sanitized)
	if err != nil {
		return nil, err
	}
	return imp.repo.GetResource(ctx, id)
}

func (imp *Importer) createResource(ctx context.Context, galgameID int, p *parsedPatch, sanitized, uuid string, size int64) error {
	res := &model.PatchResource{
		GalgameID:             galgameID,
		Storage:               "s3",
		ArtifactUUID:          uuid,
		Name:                  buildResourceName(p.GroupName, p.GameName, sanitized),
		LocalizationGroupName: p.GroupName,
		Size:                  formatSize(size),
		Note:                  renderNote(p, sanitized, imp.userID),
		Type:                  model.JSONArray{"manual"},
		Language:              model.JSONArray(p.Languages),
		Platform:              model.JSONArray{p.Platform},
		UserID:                imp.userID,
	}
	if err := imp.repo.CreateResource(ctx, res); err != nil {
		return err
	}

	if err := imp.repo.AddResourceCount(ctx, galgameID, 1); err != nil {
		slog.Warn("resource_count bump failed", "galgame", galgameID, "err", err)
	}
	if err := imp.repo.RecalculatePatchAggregates(ctx, galgameID); err != nil {
		slog.Warn("recalc aggregates failed", "galgame", galgameID, "err", err)
	}
	if err := imp.repo.TouchResourceUpdateTime(ctx, galgameID); err != nil {
		slog.Warn("resource_update_time bump failed", "galgame", galgameID, "err", err)
	}
	if err := imp.repo.EnsureContributor(ctx, imp.userID, galgameID); err != nil {
		slog.Warn("ensure contributor failed", "galgame", galgameID, "err", err)
	}
	return nil
}

func (imp *Importer) processDelete(ctx context.Context, rawLine string) fileResult {
	name := filepath.Base(strings.TrimSpace(rawLine))
	if name == "" || strings.HasPrefix(name, "#") {
		return fileResult{name, statusSkipped, "blank/comment"}
	}

	p := parsePatchFileName(name)
	if p == nil {
		return fileResult{name, statusUnrecognized, "unrecognized filename"}
	}
	exists, galgameID, err := imp.galgame.CheckGalgameByVndbID(ctx, p.VndbID)
	if err != nil {
		return fileResult{name, statusFailed, "catalog check: " + err.Error()}
	}
	if !exists {
		return fileResult{name, statusCatalogMissing, "vndb " + p.VndbID + " not in catalog"}
	}

	sanitized := sanitizeFileName(name)
	res, err := imp.findResource(ctx, galgameID, sanitized)
	if errors.Is(err, pgx.ErrNoRows) {
		return fileResult{name, statusSkipped, "not present (already gone)"}
	}
	if err != nil {
		return fileResult{name, statusFailed, "lookup: " + err.Error()}
	}

	if imp.dryRun {
		return fileResult{name, statusDryRun, fmt.Sprintf("would delete resource %d (galgame %d)", res.ID, galgameID)}
	}

	if res.ArtifactUUID != "" {
		if e := imp.art.Delete(ctx, res.ArtifactUUID); e != nil {
			slog.Warn("artifact delete failed (continuing with DB delete)", "uuid", res.ArtifactUUID, "err", e)
		}
	}
	if e := imp.repo.DeleteResource(ctx, res.ID); e != nil {
		return fileResult{name, statusFailed, "delete row: " + e.Error()}
	}
	if e := imp.repo.AddResourceCount(ctx, galgameID, -1); e != nil {
		slog.Warn("resource_count decrement failed", "galgame", galgameID, "err", e)
	}
	if e := imp.repo.RecalculatePatchAggregates(ctx, galgameID); e != nil {
		slog.Warn("recalc aggregates failed", "galgame", galgameID, "err", e)
	}
	return fileResult{name, statusOK, fmt.Sprintf("deleted resource %d (galgame %d)", res.ID, galgameID)}
}

func (imp *Importer) unpublishedDrafts(ctx context.Context) []int {
	if len(imp.touched) == 0 {
		return nil
	}
	ids := make([]int, 0, len(imp.touched))
	for id := range imp.touched {
		ids = append(ids, id)
	}
	published := make(map[int]struct{}, len(ids))
	for i := 0; i < len(ids); i += 80 {
		end := min(i+80, len(ids))
		states, err := imp.galgame.ClaimStates(ctx, ids[i:end])
		if err != nil {
			slog.Warn("draft check: catalog claim lookup failed (skipping this chunk)", "err", err)
			for _, id := range ids[i:end] {
				published[id] = struct{}{}
			}
			continue
		}
		for id, state := range states {
			if state == "live" {
				published[id] = struct{}{}
			}
		}
	}
	var drafts []int
	for _, id := range ids {
		if _, ok := published[id]; !ok {
			drafts = append(drafts, id)
		}
	}
	sort.Ints(drafts)
	return drafts
}
