package browse

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

// Everything below Limit is a per-lane filter: scope belongs to 补丁资源 and the
// rest to Galgame. They are on one struct because they arrive on one endpoint;
// a filter sent to the wrong lane is ignored rather than refused, the way an
// unread query parameter always is.
type SiteSearchRequest struct {
	Keywords     string `query:"keywords" required:"true" minLength:"1" maxLength:"107"`
	Type         string `query:"type" required:"true" enum:"galgame,resource,user"`
	Page         int    `query:"page" required:"true" minimum:"1" maximum:"1000000"`
	Limit        int    `query:"limit" required:"true" minimum:"1" maximum:"24"`
	Scope        string `query:"scope" enum:"model"`
	Sort         string `query:"sort" enum:"relevance,released_desc,released_asc,updated,popularity"`
	TagIDs       string `query:"tag_ids" maxLength:"107"`
	CompanyID    int    `query:"company_id" minimum:"1"`
	ReleasedFrom int    `query:"released_from" minimum:"1980" maximum:"2100"`
	ReleasedTo   int    `query:"released_to" minimum:"1980" maximum:"2100"`
}

// Catalog takes at most ten tag ids and answers 400 past that, which is the
// panel's own ceiling; anything unparseable is dropped rather than refused
// because a hand-edited URL should still search.
func parseSearchIDs(raw string) []int {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[int]struct{})
	ids := make([]int, 0, 10)
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

type SiteSearchKeywordsRequest struct {
	Keywords string `query:"keywords" required:"true" minLength:"1" maxLength:"107"`
}

// An empty family is 全部: every family at once, which is what the 论坛数据 tab
// opens on. Page and limit only mean anything once one family is named.
type SiteSearchEntityRequest struct {
	Keywords string `query:"keywords" required:"true" minLength:"1" maxLength:"107"`
	Family   string `query:"family" enum:"character,company,staff,tag,series"`
	Page     int    `query:"page" required:"true" minimum:"1" maximum:"1000000"`
	Limit    int    `query:"limit" required:"true" minimum:"1" maximum:"24"`
}

type siteSearchInput struct {
	SiteSearchRequest
	filter.Audience
	filter.Tags
}

// SiteSearch answers one category, paged. The overview below answers all of
// them at once and is what the category rail counts with, so a deep link
// straight into 用户 still knows how many games the keyword matched.
func (h *Handler) SiteSearch(ctx context.Context, in *siteSearchInput) (searchPage, error) {
	if len(searchKeywords(in.Keywords)) == 0 {
		return searchPage{}, errors.ErrBadRequest("搜索关键词不能为空")
	}
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return searchPage{}, appErr
	}

	switch in.Type {
	case "galgame":
		items, total, err := h.searchGalgameLane(
			ctx, in.Keywords, in.Page, in.Limit, galgameSearchFilter{
				TagIDs:       parseSearchIDs(in.TagIDs),
				CompanyID:    in.CompanyID,
				ReleasedFrom: in.ReleasedFrom,
				ReleasedTo:   in.ReleasedTo,
				Sort:         in.Sort,
				Exclude:      exclude,
			})
		if err != nil {
			return searchPage{}, response.Upstream(ctx, err, "")
		}
		return searchPage{response.PageOf(items, total)}, nil
	case "resource":
		items, total, err := h.searchResourceLane(
			ctx, in.Keywords, in.Page, in.Limit,
			in.Limited(), in.Scope, exclude)
		if err != nil {
			return searchPage{}, err
		}
		return searchPage{response.PageOf(items, total)}, nil
	default:
		items, total, err := h.searchUserLane(ctx, in.Keywords, in.Page, in.Limit)
		if err != nil {
			return searchPage{}, err
		}
		return searchPage{response.PageOf(items, total)}, nil
	}
}

type siteSearchOverviewInput struct {
	SiteSearchKeywordsRequest
	filter.Audience
	filter.Tags
}

func (h *Handler) SiteSearchOverview(ctx context.Context, in *siteSearchOverviewInput) (*searchLanes, error) {
	if len(searchKeywords(in.Keywords)) == 0 {
		return nil, errors.ErrBadRequest("搜索关键词不能为空")
	}
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}

	lanes := h.runSearchLanes(
		ctx, in.Keywords, in.Limited(),
		searchLaneLimits{
			galgame:  searchOverviewGalgameLimit,
			entity:   searchOverviewEntityLimit,
			resource: searchOverviewResourceLimit,
			user:     searchOverviewUserLimit,
		}, exclude,
	)
	return &lanes, nil
}

type entityGroups struct {
	Groups []searchEntityGroup `json:"groups"`
}

type siteSearchEntityInput struct {
	SiteSearchEntityRequest
	filter.Audience
}

// SiteSearchEntity is its own endpoint rather than a type of SiteSearch: the
// 论坛数据 tab pages one family at a time and 全部 pages none of them, so neither
// the response shape nor the paginator matches the other three lanes.
func (h *Handler) SiteSearchEntity(ctx context.Context, in *siteSearchEntityInput) (*entityGroups, error) {
	if len(searchKeywords(in.Keywords)) == 0 {
		return nil, errors.ErrBadRequest("搜索关键词不能为空")
	}

	groups, err := h.searchEntityLane(
		ctx, in.Keywords, in.Family, in.Page, in.Limit,
		in.Limited())
	if err != nil {
		return nil, err
	}
	return &entityGroups{Groups: groups}, nil
}

type SiteSearchEntityResolveRequest struct {
	Family string `query:"family" required:"true" enum:"company,tag"`
	IDs    string `query:"ids" required:"true" minLength:"1" maxLength:"1100"`
}

type entityItems struct {
	Items []galgameClient.EntitySearchItem `json:"items"`
}

// SiteSearchEntityResolve turns the ids in a shared 高级筛选 link back into the
// names its chips are drawn with. Only the two families the panel filters by
// have a batch face worth spending a request on.
func (h *Handler) SiteSearchEntityResolve(ctx context.Context, in *SiteSearchEntityResolveRequest) (*entityItems, error) {
	if h.galgame == nil {
		return nil, errors.ErrInternal("鲲 Galgame 论坛数据未启用")
	}
	items, err := h.galgame.ResolveEntities(ctx, in.Family, parseSearchIDs(in.IDs))
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return &entityItems{Items: items}, nil
}

type siteSearchQuickInput struct {
	SiteSearchKeywordsRequest
	filter.Audience
	filter.Tags
}

func (h *Handler) SiteSearchQuick(ctx context.Context, in *siteSearchQuickInput) (*searchLanes, error) {
	if len(searchKeywords(in.Keywords)) == 0 {
		return nil, errors.ErrBadRequest("搜索关键词不能为空")
	}
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}

	lanes := h.runSearchLanes(
		ctx, in.Keywords, in.Limited(),
		searchLaneLimits{
			galgame:      searchQuickLimit,
			entity:       searchQuickLimit,
			entityFamily: galgameClient.EntityFamilyCompany,
			resource:     searchQuickLimit,
			user:         searchQuickLimit,
		}, exclude,
	)
	return &lanes, nil
}

// searchPage is a page of whichever category the request named.
type searchPage struct{ page any }

func (p searchPage) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, p.page)
}

func (searchPage) Schema(r huma.Registry) *huma.Schema {
	page := func(t reflect.Type) *huma.Schema { return r.Schema(t, true, "SearchPage") }
	return &huma.Schema{OneOf: []*huma.Schema{
		page(reflect.TypeFor[response.Page[enricher.GalgameCard]]()),
		page(reflect.TypeFor[response.Page[patchModel.PatchResource]]()),
		page(reflect.TypeFor[response.Page[searchUserItem]]()),
	}}
}
