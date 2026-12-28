package browse

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"kun-galgame-patch-api/internal/platform/galgame/filter"

	"kun-galgame-patch-api/internal/infrastructure/database"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

type GalgameListRequest struct {
	SelectedType   string `query:"selected_type" required:"true" minLength:"1" maxLength:"107"`
	SortField      string `query:"sort_field" required:"true" enum:"resource_update_time,created,view,download,release_date,popularity,updated"`
	SortOrder      string `query:"sort_order" required:"true" enum:"asc,desc"`
	Page           int    `query:"page" required:"true" minimum:"1"`
	Limit          int    `query:"limit" required:"true" minimum:"1" maximum:"24"`
	ReleasedFrom   string `query:"released_from"`
	ReleasedTo     string `query:"released_to"`
	ReleasedMonths string `query:"released_months"`
	Indexed        bool   `query:"indexed"`
	Library        bool   `query:"library"`
	Language       string `query:"language" maxLength:"107"`
	Platform       string `query:"platform" maxLength:"107"`
	CompanyID      int    `query:"company_id" minimum:"1"`
	TagIDs         string `query:"tag_ids" maxLength:"107"`
}

// /galgame is the patch resource list and /galgame?library=true is the catalog
// information library — the same split kungal draws between /galgame and
// /gallib. indexed=true is the sitemap's own lane and stays local whatever else
// the query says.
func catalogLibraryRequest(req GalgameListRequest) bool {
	return req.Library && !req.Indexed
}

func catalogLibrarySort(field, order string) string {
	switch field {
	case "release_date":
		if order == "asc" {
			return "released_asc"
		}
		return "released_desc"
	case "created":
		return "id"
	case "updated", "resource_update_time":
		return "updated"
	default:
		return "popularity"
	}
}

// patch.language and patch.platform are jsonb arrays aggregated from the row's
// resources, and both land inside a jsonb literal — so an unknown value is
// dropped rather than escaped: `language @> '["a\""]'` is not a filter, it is a
// Postgres error the reader sees as a 500.
var (
	patchLanguages = []string{"zh-Hans", "zh-Hant", "ja", "en", "other"}
	patchPlatforms = []string{"windows", "android", "macos", "ios", "linux", "other"}
)

func allowedValues(raw string, allowed []string) []string {
	out := make([]string, 0, len(allowed))
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if slices.Contains(allowed, value) && !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}

type galgameList struct {
	Galgames []enricher.GalgameCard `json:"galgames"`
	Total    int64                  `json:"total"`
}

type getGalgameListInput struct {
	GalgameListRequest
	filter.Audience
	filter.Empties
	filter.Tags
}

func (h *Handler) GetGalgameList(ctx context.Context, in *getGalgameListInput) (*galgameList, error) {
	cl := in.Limited()

	lower, err := filter.ParseReleaseLowerBound(in.ReleasedFrom)
	if err != nil {
		return nil, errors.ErrBadRequest(err.Error())
	}
	upper, err := filter.ParseReleaseUpperBound(in.ReleasedTo)
	if err != nil {
		return nil, errors.ErrBadRequest(err.Error())
	}
	months, err := filter.ParseMonthSet(in.ReleasedMonths)
	if err != nil {
		return nil, errors.ErrBadRequest(err.Error())
	}
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}

	if catalogLibraryRequest(in.GalgameListRequest) {
		return h.catalogLibrary(ctx, in.GalgameListRequest, cl, exclude)
	}
	excluded, err := h.excludedWorkIDs(ctx, exclude)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	switch in.SortField {
	case "popularity", "updated":
		in.SortField = "resource_update_time"
	}

	var w database.Where
	if in.Indexed {
		w.And(`patch.published`)
	}
	if in.SelectedType != "all" {
		patchRepo.WhereAnyOf(&w, "patch.type", []string{in.SelectedType})
	}
	patchRepo.WhereAnyOf(&w, "patch.language", allowedValues(in.Language, patchLanguages))
	patchRepo.WhereAnyOf(&w, "patch.platform", allowedValues(in.Platform, patchPlatforms))
	patchRepo.WhereReleased(&w, lower, upper, months)
	if !in.Indexed && !in.IncludeEmpty {
		w.And(`patch.resource_count > 0`)
	}
	patchRepo.WhereListable(&w, cl)
	patchRepo.WhereNotIn(&w, "patch.id", excluded)

	// Both halves come from the request's closed vocabularies.
	order := patchRepo.Order("patch." + in.SortField + " " + in.SortOrder + ", patch.id DESC")
	patches, total, err := h.patches.PagePatches(ctx, w, order, (in.Page-1)*in.Limit, in.Limit)
	if err != nil {
		return nil, errors.ErrInternal("")
	}

	cards := enricher.EnrichPatchCards(ctx, h.galgame, h.users, patches, cl)

	return &galgameList{Galgames: cards, Total: total}, nil
}

func (h *Handler) catalogLibrary(ctx context.Context, req GalgameListRequest, cl string, exclude catalogv2.TagExclusion) (*galgameList, error) {
	if h.galgame == nil {
		return nil, errors.ErrInternal("Galgame 目录未启用")
	}
	params := galgameClient.SearchGalgameParams{
		ContentLimit: cl,
		Sort:         catalogLibrarySort(req.SortField, req.SortOrder),
		Page:         req.Page,
		Limit:        req.Limit,
		Exclude:      exclude,
	}
	if req.ReleasedFrom != "" {
		if y, err := filter.ParseReleaseLowerBound(req.ReleasedFrom); err == nil && y != nil {
			params.ReleasedFrom = y.Year()
		}
	}
	if req.ReleasedTo != "" {
		if y, err := filter.ParseReleaseUpperBound(req.ReleasedTo); err == nil && y != nil {
			params.ReleasedTo = y.Year()
		}
	}
	// worksQueryFor always names a facet, which is what puts /v2/catalog/works on
	// the search index — so the library lane takes company_id and tag_id with no
	// keyword at all, the same as the search page's.
	if req.CompanyID > 0 {
		params.OfficialIDs = []int{req.CompanyID}
	}
	params.TagIDs = parseSearchIDs(req.TagIDs)

	res, err := h.galgame.SearchGalgame(ctx, params)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}

	ids := make([]int, 0, len(res.Items))
	for i := range res.Items {
		if res.Items[i].ID > 0 {
			ids = append(ids, res.Items[i].ID)
		}
	}
	local := h.localPatchMap(ctx, ids)
	return &galgameList{Galgames: overlayCatalogHits(res.Items, local), Total: res.Total}, nil
}

// localPatchMap is best effort: without it the cards lose this site's counters.
func (h *Handler) localPatchMap(ctx context.Context, ids []int) map[int]patchModel.Patch {
	rows, err := h.patches.PatchMap(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "local page rows failed", "error", err)
	}
	return rows
}

func overlayCatalogHits(hits []galgameClient.GalgameHit, local map[int]patchModel.Patch) []enricher.GalgameCard {
	cards := make([]enricher.GalgameCard, 0, len(hits))
	for i := range hits {
		hit := &hits[i]
		brief := hitToBrief(hit)
		if p, ok := local[hit.ID]; ok {
			card := enricher.CardFromBrief(&brief)
			card.IsOnForum = true
			card.Indexed = p.Published
			card.View = p.View
			card.Download = p.Download
			card.Type = p.Type
			card.Language = p.Language
			card.Platform = p.Platform
			card.Created = p.Created
			card.ResourceUpdateTime = p.ResourceUpdateTime
			card.Count = enricher.Counts{
				FavoriteBy:   p.FavoriteCount,
				ContributeBy: p.ContributeCount,
				Resource:     p.ResourceCount,
				Comment:      p.CommentCount,
			}
			cards = append(cards, card)
			continue
		}
		cards = append(cards, enricher.CardFromBrief(&brief))
	}
	return cards
}

func hitToBrief(h *galgameClient.GalgameHit) galgameClient.GalgameBrief {
	return galgameClient.GalgameBrief{
		ID:                         h.ID,
		VndbID:                     h.VndbID,
		ClaimState:                 h.ClaimState,
		NameEnUs:                   h.NameEnUs,
		NameZhCn:                   h.NameZhCn,
		NameJaJp:                   h.NameJaJp,
		NameZhTw:                   h.NameZhTw,
		DisplayName:                h.DisplayName,
		Latin:                      h.Latin,
		NameMachineTranslated:      h.NameMachineTranslated,
		Banner:                     h.Banner,
		ContentLimit:               h.ContentLimit,
		AgeLimit:                   h.AgeLimit,
		OriginalLanguage:           h.OriginalLanguage,
		ReleaseDate:                h.ReleaseDate,
		ReleasePrecision:           h.ReleasePrecision,
		EffectiveBannerHash:        h.EffectiveBannerHash,
		EffectiveBannerWidth:       h.EffectiveBannerWidth,
		EffectiveBannerHeight:      h.EffectiveBannerHeight,
		EffectiveBannerThumbhash:   h.EffectiveBannerThumbhash,
		EffectivePortraitHash:      h.EffectivePortraitHash,
		EffectivePortraitWidth:     h.EffectivePortraitWidth,
		EffectivePortraitHeight:    h.EffectivePortraitHeight,
		EffectivePortraitThumbhash: h.EffectivePortraitThumbhash,
		Maker:                      h.Maker,
		Facet:                      h.Facet,
	}
}
