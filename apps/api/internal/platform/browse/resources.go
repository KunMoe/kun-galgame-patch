package browse

import (
	"context"
	stderrors "errors"
	"log/slog"
	"math/rand"
	"strings"

	"kun-galgame-patch-api/internal/platform/galgame/filter"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"

	"github.com/jackc/pgx/v5"
)

func (h *Handler) attachResourceUsers(ctx context.Context, rs []patchModel.PatchResource) {
	if len(rs) == 0 {
		return
	}
	uids := make([]int, 0, len(rs))
	for _, r := range rs {
		uids = append(uids, r.UserID)
	}
	briefs := userclient.BriefMapByInt(ctx, h.users, uids)
	for i := range rs {
		if b := briefs[rs[i].UserID]; b != nil {
			rs[i].User = patchModel.NewPatchUser(b)
		}
	}
}

// wherePublicResources are the resources every list shows.
func wherePublicResources(excludedWorks []int) database.Where {
	var w database.Where
	w.And(`patch_resource.status = 0`)
	w.And(patchRepo.LiveResource)
	patchRepo.WhereNotIn(&w, "patch_resource.galgame_id", excludedWorks)
	return w
}

func (h *Handler) attachPatchSummaries(ctx context.Context, resources []patchModel.PatchResource) {
	if len(resources) == 0 {
		return
	}

	idSet := make(map[int]struct{}, len(resources))
	for _, r := range resources {
		idSet[r.GalgameID] = struct{}{}
	}
	if len(idSet) == 0 {
		return
	}
	ids := make([]int, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}

	summaries := enricher.BuildPatchSummaryMap(ctx, h.galgame, h.patches, ids)
	for i := range resources {
		if s, ok := summaries[resources[i].GalgameID]; ok {
			summary := s
			resources[i].Patch = &summary
		}
	}
}

type ResourceListRequest struct {
	SortField string `query:"sort_field" required:"true" enum:"update_time,created,download,like_count"`
	SortOrder string `query:"sort_order" required:"true" enum:"asc,desc"`
	Model     string `query:"model" maxLength:"100"`
	Page      int    `query:"page" required:"true" minimum:"1"`
	Limit     int    `query:"limit" required:"true" minimum:"1" maximum:"50"`
}

type getGlobalResourcesInput struct {
	ResourceListRequest
	filter.Audience
	filter.Tags
}

func (h *Handler) GetGlobalResources(ctx context.Context, in *getGlobalResourcesInput) (response.Page[patchModel.PatchResource], error) {
	cl := in.Limited()
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return response.Page[patchModel.PatchResource]{}, appErr
	}
	excluded, xerr := h.excludedWorkIDs(ctx, exclude)
	if xerr != nil {
		return response.Page[patchModel.PatchResource]{}, response.Upstream(ctx, xerr, "")
	}

	w := wherePublicResources(excluded)
	if m := strings.TrimSpace(in.Model); m != "" {
		w.And(`patch_resource.model_name ILIKE ?`, "%"+m+"%")
	}
	// Both halves come from the request's closed vocabularies.
	order := patchRepo.Order("patch_resource." + in.SortField + " " + in.SortOrder + ", patch_resource.id DESC")
	resources, total, err := h.patches.PageResources(ctx, w, order, (in.Page-1)*in.Limit, in.Limit)
	if err != nil {
		return response.Page[patchModel.PatchResource]{}, errors.ErrInternal("")
	}
	resources = enricher.FilterByGalgameContentLimit(ctx, h.galgame, resources, func(r patchModel.PatchResource) int { return r.GalgameID }, cl)
	patchModel.RenderResourceNotes(resources)
	h.attachResourceUsers(ctx, resources)
	h.attachPatchSummaries(ctx, resources)
	patchModel.StripResourceSecrets(resources)
	return response.PageOf(resources, total), nil
}

func (h *Handler) ResourceCards(ctx context.Context, ids []int, cl string) ([]patchModel.PatchResource, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var w database.Where
	w.And(`patch_resource.id = ANY(?::int[]) AND patch_resource.status <> 2`, ids)
	w.And(patchRepo.LiveResource)
	rows, err := h.patches.QueryResources(ctx, w, patchRepo.ResourcesNewest, 0, 0)
	if err != nil {
		return nil, err
	}
	rows = enricher.FilterByGalgameContentLimit(ctx, h.galgame, rows, func(r patchModel.PatchResource) int { return r.GalgameID }, cl)
	patchModel.RenderResourceNotes(rows)
	h.attachResourceUsers(ctx, rows)
	h.attachPatchSummaries(ctx, rows)
	patchModel.StripResourceSecrets(rows)
	return rows, nil
}

type resourceDetail struct {
	Resource        patchModel.PatchResource   `json:"resource"`
	Patch           *enricher.GalgameCard      `json:"patch"`
	Recommendations []patchModel.PatchResource `json:"recommendations"`
}

type getResourceDetailInput struct {
	filter.Audience
	httpapi.PathID
}

func (h *Handler) GetResourceDetail(ctx context.Context, in *getResourceDetailInput) (*resourceDetail, error) {
	cl := in.Limited()

	found, dbErr := h.patches.GetResource(ctx, in.ID)
	if dbErr != nil && !stderrors.Is(dbErr, pgx.ErrNoRows) {
		return nil, errors.ErrInternal("")
	}
	if dbErr != nil || found.Status == 2 {
		return nil, errors.ErrNotFound("resource not found")
	}

	resource := *found
	var patchCard *enricher.GalgameCard
	if patch, err := h.patches.GetPatch(ctx, resource.GalgameID); err == nil {
		patchCard = enricher.EnrichPatch(ctx, h.galgame, h.users, patch, cl)
	}
	if patchCard == nil {
		return nil, errors.ErrNotFound("resource not found")
	}

	const recTarget = 5
	const mostDownloaded patchRepo.Order = `patch_resource.download DESC, patch_resource.id DESC`
	var sameGame database.Where
	sameGame.And(`patch_resource.galgame_id = ? AND patch_resource.id <> ? AND patch_resource.status = 0`, resource.GalgameID, resource.ID)
	recs, recErr := h.patches.QueryResources(ctx, sameGame, mostDownloaded, 0, recTarget)

	if len(recs) < recTarget {
		var popular database.Where
		popular.And(`patch_resource.galgame_id <> ? AND patch_resource.status = 0 AND patch_resource.download > 500`, resource.GalgameID)
		pool, err := h.patches.QueryResources(ctx, popular, `patch_resource.id`, 0, 20)
		recErr = stderrors.Join(recErr, err)
		seen := make(map[int]bool, len(recs))
		for _, r := range recs {
			seen[r.ID] = true
		}
		extras := pool[:0]
		for _, r := range pool {
			if !seen[r.ID] {
				extras = append(extras, r)
			}
		}
		rand.Shuffle(len(extras), func(i, j int) {
			extras[i], extras[j] = extras[j], extras[i]
		})
		if need := recTarget - len(recs); need > 0 && len(extras) > 0 {
			if need > len(extras) {
				need = len(extras)
			}
			recs = append(recs, extras[:need]...)
		}
	}

	if recErr != nil {
		slog.Warn("resource detail: recommendations failed", "resource_id", resource.ID, "error", recErr)
	}

	recs = enricher.FilterByGalgameContentLimit(ctx, h.galgame, recs, func(r patchModel.PatchResource) int { return r.GalgameID }, cl)

	resource.NoteHTML = markdown.MustRender(resource.Note)
	patchModel.RenderResourceNotes(recs)

	if resource.Status != 0 {
		resource.Content = ""
		resource.S3Key = ""
		resource.Code = ""
		resource.Password = ""
		resource.ArchiveComment = ""
	} else if resource.ArtifactUUID != "" && h.art != nil {
		if dl, derr := h.art.Download(ctx, resource.ArtifactUUID); derr == nil {
			resource.DownloadURL = dl.Url
		} else {
			slog.Warn("resource detail renders without a download link",
				"resource_id", resource.ID, "artifact_uuid", resource.ArtifactUUID, "error", derr)
		}
	}

	one := []patchModel.PatchResource{resource}
	if err := h.patches.MarkAwaitingPassword(ctx, one); err != nil {
		slog.Warn("resource detail: reading normalize failures failed", "resource_id", resource.ID, "error", err)
	}
	h.attachResourceUsers(ctx, one)
	resource = one[0]
	h.attachResourceUsers(ctx, recs)
	patchModel.StripResourceSecrets(recs)

	if u := middleware.GetUser(ctx); u != nil && u.ID > 0 {
		ids := make([]int, 0, len(recs)+1)
		ids = append(ids, resource.ID)
		for i := range recs {
			ids = append(ids, recs[i].ID)
		}
		likedIDs, err := h.patches.LikedResourceIDs(ctx, u.ID, ids)
		if err != nil {
			slog.Warn("resource detail: likes failed", "resource_id", resource.ID, "error", err)
		}
		likedSet := make(map[int]bool, len(likedIDs))
		for _, id := range likedIDs {
			likedSet[id] = true
		}
		resource.IsLiked = likedSet[resource.ID]
		for i := range recs {
			recs[i].IsLiked = likedSet[recs[i].ID]
		}

		_, err = h.patches.FindResourceFavorite(ctx, u.ID, resource.ID)
		resource.IsFavorite = err == nil
	}

	return &resourceDetail{Resource: resource, Patch: patchCard, Recommendations: recs}, nil
}
