package browse

import (
	"context"
	"log/slog"

	"kun-galgame-patch-api/internal/platform/galgame/filter"

	"kun-galgame-patch-api/internal/infrastructure/database"
	commentService "kun-galgame-patch-api/internal/platform/comment/service"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/response"
)

type homeResponse struct {
	Galgames  []enricher.GalgameCard     `json:"galgames"`
	Resources []patchModel.PatchResource `json:"resources"`
	Comments  []*commentService.FeedItem `json:"comments"`
}

const homeGalgameCount = 12

// EnrichPatches drops the rows the catalog answers as outside the reader's
// content limit, and it runs after the SQL LIMIT — so asking for 12 rendered 6
// under the default SFW gate. ScopeListablePatches now filters the axis in
// SQL, but a row catalog has not been mirrored for yet still passes it and can
// still be dropped, so the strip keeps reading wider and cutting. The extra
// rows cost nothing: enrichment batches up to 100 ids in one catalog call
// either way.
const homeGalgameOverfetch = 4

const homeCommentCount = 6

type getHomeInput struct {
	filter.Audience
	filter.Empties
	filter.Tags
}

func (h *Handler) GetHome(ctx context.Context, in *getHomeInput) (*homeResponse, error) {
	cl := in.Limited()
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}
	excluded, err := h.excludedWorkIDs(ctx, exclude)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}

	var onHome database.Where
	if !in.IncludeEmpty {
		onHome.And(`patch.resource_count > 0`)
	}
	patchRepo.WhereListable(&onHome, cl)
	patchRepo.WhereNotIn(&onHome, "patch.id", excluded)
	patches, err := h.patches.QueryPatches(ctx, onHome, patchRepo.PatchesNewest, 0, homeGalgameCount*homeGalgameOverfetch)
	if err != nil {
		slog.ErrorContext(ctx, "home: patches failed", "error", err)
	}
	resources, err := h.patches.QueryResources(ctx, wherePublicResources(excluded), patchRepo.ResourcesNewest, 0, 6)
	if err != nil {
		slog.ErrorContext(ctx, "home: resources failed", "error", err)
	}

	resources = enricher.FilterByGalgameContentLimit(ctx, h.galgame, resources, func(r patchModel.PatchResource) int { return r.GalgameID }, cl)

	patchModel.RenderResourceNotes(resources)
	h.attachResourceUsers(ctx, resources)
	h.attachPatchSummaries(ctx, resources)
	patchModel.StripResourceSecrets(resources)

	// The comment strip comes from the community primitive's site feed, which
	// keysets on creation time rather than id — the import gives historical
	// comments fresh ids, so id order is import order.
	comments := []*commentService.FeedItem{}
	if page, err := h.comments.SiteFeed(ctx, "", homeCommentCount, cl, h.patches); err != nil {
		slog.ErrorContext(ctx, "home: comment strip failed", "error", err)
	} else {
		comments = page.Items
	}

	galgames := enricher.EnrichPatchCards(ctx, h.galgame, h.users, patches, cl)
	if len(galgames) > homeGalgameCount {
		galgames = galgames[:homeGalgameCount]
	}

	return &homeResponse{
		Galgames:  galgames,
		Resources: resources,
		Comments:  comments,
	}, nil
}
