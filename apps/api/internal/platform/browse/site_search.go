package browse

import (
	"context"
	stderrors "errors"
	"log/slog"
	"strings"
	"sync"

	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/pkg/response"

	"kun-galgame-patch-api/internal/infrastructure/database"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
)

// One keyword across the three things moyu holds: the games catalog answers
// for, the patch resources uploaded here, and the accounts that uploaded them.

const (
	// How many rows each lane contributes to the all-categories overview.
	// Games get a grid, the other two get rows.
	searchOverviewGalgameLimit  = 12
	searchOverviewResourceLimit = 6
	searchOverviewUserLimit     = 8
	searchOverviewEntityLimit   = 6

	// Per lane in the command palette, which is a preview of the search page
	// rather than a second one.
	searchQuickLimit = 5

	// OAuth's /users/search takes q and limit only — it has no offset, so the
	// page is cut here out of one capped fetch rather than asked for upstream.
	searchUserMax = 50

	// The ceiling on how many games one keyword can pull resources in by.
	searchResourceGalgameIDs = 60

	// The 补丁资源 lane's narrow match: the AI model the uploader recorded, and
	// nothing else.
	searchScopeModel = "model"
)

type searchUserItem struct {
	ID              int      `json:"id"`
	Name            string   `json:"name"`
	Avatar          string   `json:"avatar"`
	AvatarImageHash string   `json:"avatar_image_hash"`
	Bio             string   `json:"bio"`
	Roles           []string `json:"roles"`
	SiteRoles       []string `json:"site_roles"`
	Moemoepoint     int      `json:"moemoepoint"`
	PatchCount      int      `json:"patch_count"`
	ResourceCount   int      `json:"resource_count"`
	CommentCount    int      `json:"comment_count"`
}

type searchTotals struct {
	Galgame  int64 `json:"galgame"`
	Entity   int64 `json:"entity"`
	Resource int64 `json:"resource"`
	User     int64 `json:"user"`
}

type searchLanes struct {
	Galgames  []enricher.GalgameCard     `json:"galgames"`
	Entities  []searchEntityGroup        `json:"entities"`
	Resources []patchModel.PatchResource `json:"resources"`
	Users     []searchUserItem           `json:"users"`
	Totals    searchTotals               `json:"totals"`
}

// A zero entity limit skips the 论坛数据 lane, and an empty entityFamily runs all
// five families. Catalog's search face takes one object per request, so the
// command palette names 会社 alone rather than paying five on a debounced
// keystroke.
type searchLaneLimits struct {
	galgame      int
	entity       int
	entityFamily string
	resource     int
	user         int
}

func searchKeywords(raw string) []string {
	return strings.Fields(strings.TrimSpace(raw))
}

// runSearchLanes answers the overview and the command palette: every lane at
// once, so the reader sees which categories their keyword actually lives in
// before choosing one. A lane that fails is dropped rather than failing the
// request — catalog and OAuth are both remote.
func (h *Handler) runSearchLanes(
	ctx context.Context, raw, cl string, lim searchLaneLimits, exclude catalogv2.TagExclusion,
) searchLanes {
	out := searchLanes{
		Galgames:  []enricher.GalgameCard{},
		Entities:  []searchEntityGroup{},
		Resources: []patchModel.PatchResource{},
		Users:     []searchUserItem{},
	}

	var wg sync.WaitGroup
	run := func(name string, lane func() error) {
		wg.Add(1)
		go func() {
			// The recover middleware only wraps the handler goroutine, so a
			// panic in a lane would take the process down with it instead of
			// failing this one request.
			defer func() {
				if r := recover(); r != nil {
					slog.Error("站内搜索 lane panic", "lane", name, "panic", r)
				}
			}()
			defer wg.Done()
			if err := lane(); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "站内搜索 lane 失败", "lane", name, "error", err)
			}
		}()
	}

	run("galgame", func() error {
		cards, total, err := h.searchGalgameLane(ctx, raw, 1, lim.galgame, galgameSearchFilter{Exclude: exclude})
		if err == nil {
			out.Galgames, out.Totals.Galgame = cards, total
		}
		return err
	})
	if lim.entity > 0 {
		run("entity", func() error {
			groups, err := h.searchEntityLane(ctx, raw, lim.entityFamily, 1, lim.entity, cl)
			if err != nil {
				return err
			}
			out.Entities = groups
			for _, group := range groups {
				out.Totals.Entity += group.Total
			}
			return nil
		})
	}
	run("resource", func() error {
		rows, total, err := h.searchResourceLane(ctx, raw, 1, lim.resource, cl, "", exclude)
		if err == nil {
			out.Resources, out.Totals.Resource = rows, total
		}
		return err
	})
	run("user", func() error {
		users, total, err := h.searchUserLane(ctx, raw, 1, lim.user)
		if err == nil {
			out.Users, out.Totals.User = users, total
		}
		return err
	})
	wg.Wait()

	return out
}

// galgameSearchFilter is what the 高级筛选 panel adds to a keyword. Catalog keeps
// company_id / tag_id / released_* live on the search index, so a filtered
// search is the same single request an unfiltered one is. There is no rating
// here because the index carries no rating attribute: filtering or sorting by
// 评分 is an infra change, not a parameter this side can add.
type galgameSearchFilter struct {
	TagIDs       []int
	CompanyID    int
	ReleasedFrom int
	ReleasedTo   int
	Sort         string
	Exclude      catalogv2.TagExclusion
}

// searchGalgameLane names every game the catalog holds, NSFW included: what a
// reader's gate hides is the download, not the title, and /patch/:id runs its
// own gate when a card is opened. kungal's search page draws the same line.
func (h *Handler) searchGalgameLane(
	ctx context.Context, raw string, page, limit int, f galgameSearchFilter,
) ([]enricher.GalgameCard, int64, error) {
	if h.galgame == nil {
		return nil, 0, stderrors.New("galgame client is not configured")
	}
	res, err := h.galgame.SearchGalgame(ctx, galgameClient.SearchGalgameParams{
		Q:            raw,
		ContentLimit: filter.All,
		Page:         page,
		Limit:        limit,
		Sort:         f.Sort,
		TagIDs:       f.TagIDs,
		OfficialIDs:  companyIDs(f.CompanyID),
		ReleasedFrom: f.ReleasedFrom,
		ReleasedTo:   f.ReleasedTo,
		Exclude:      f.Exclude,
	})
	if err != nil {
		return nil, 0, err
	}

	ids := make([]int, 0, len(res.Items))
	for i := range res.Items {
		if res.Items[i].ID > 0 {
			ids = append(ids, res.Items[i].ID)
		}
	}
	return overlayCatalogHits(res.Items, h.localPatchMap(ctx, ids)), res.Total, nil
}

func companyIDs(id int) []int {
	if id <= 0 {
		return nil
	}
	return []int{id}
}

// searchResourceLane matches a resource through what its uploader typed and
// through the game it hangs off. The second half arrives as galgame ids because
// moyu keeps no local copy of a title, and it is what makes this lane useful at
// all: on a patch site "搜索资源" almost always means "找某个游戏的补丁".
//
// searchScopeModel narrows all of that to the AI model the uploader recorded.
// The wide lane already matches model_name, but it also matches the game and
// the note, so "claude" answers every 汉化 whose note mentions it; the narrow
// lane is what "按模型搜索资源" meant before the search page was rewritten.
func (h *Handler) searchResourceLane(
	ctx context.Context, raw string, page, limit int, cl, scope string, exclude catalogv2.TagExclusion,
) ([]patchModel.PatchResource, int64, error) {
	keywords := searchKeywords(raw)
	if len(keywords) == 0 {
		return nil, 0, errors.ErrBadRequest("搜索关键词不能为空")
	}
	modelOnly := scope == searchScopeModel

	excluded, err := h.excludedWorkIDs(ctx, exclude)
	if err != nil {
		return nil, 0, response.Upstream(ctx, err, "")
	}

	var gids []int
	if h.galgame != nil && !modelOnly {
		matched, err := h.galgame.SearchGalgameIDs(ctx, raw, cl, searchResourceGalgameIDs, exclude)
		if err != nil && ctx.Err() == nil {
			slog.Warn("资源搜索的游戏名匹配失败，降级为仅匹配上传者填写的内容", "error", err)
		}
		gids = matched
	}

	var w database.Where
	w.And(`patch_resource.status = 0`)
	for _, kw := range keywords {
		like := "%" + kw + "%"
		if modelOnly {
			w.And(`patch_resource.model_name ILIKE ?`, like)
			continue
		}
		w.And(patchRepo.ResourceText+` ILIKE ? OR patch_resource.galgame_id = ANY(?::int[])`, like, gids)
	}
	patchRepo.WhereListable(&w, cl)
	patchRepo.WhereNotIn(&w, "patch_resource.galgame_id", excluded)

	order := patchRepo.Order(`patch_resource.download DESC, patch_resource.id DESC`)
	if len(gids) > 0 {
		// Resources of the games the keyword names come first.
		order = patchRepo.Order(w.Bind(`(patch_resource.galgame_id = ANY(?::int[])) DESC, `, gids)) + order
	}
	resources, total, err := h.patches.SearchResources(ctx, w, order, (page-1)*limit, limit)
	if err != nil {
		return nil, 0, err
	}

	resources = enricher.FilterByGalgameContentLimit(ctx, h.galgame, resources,
		func(r patchModel.PatchResource) int { return r.GalgameID }, cl)
	patchModel.RenderResourceNotes(resources)
	h.attachResourceUsers(ctx, resources)
	h.attachPatchSummaries(ctx, resources)
	patchModel.StripResourceSecrets(resources)
	return resources, total, nil
}

func (h *Handler) searchUserLane(
	ctx context.Context, raw string, page, limit int,
) ([]searchUserItem, int64, error) {
	if h.users == nil {
		return nil, 0, errors.ErrInternal("用户搜索未启用")
	}
	briefs, err := h.users.Search(ctx, raw, searchUserMax)
	if err != nil {
		return nil, 0, response.Upstream(ctx, err, "")
	}

	items := make([]searchUserItem, 0, len(briefs))
	for _, b := range briefs {
		if b == nil || b.Status != 0 {
			continue
		}
		items = append(items, searchUserItem{
			ID:              int(b.ID),
			Name:            b.Name,
			Avatar:          b.Avatar,
			AvatarImageHash: b.AvatarImageHash,
			Bio:             b.Bio,
			Roles:           b.Roles,
			SiteRoles:       b.SiteRoles,
		})
	}

	total := int64(len(items))
	start := (page - 1) * limit
	if start < 0 || start >= len(items) {
		return []searchUserItem{}, total, nil
	}
	items = items[start:min(start+limit, len(items))]
	h.attachSearchUserCounts(ctx, items)
	return items, total, nil
}

// attachSearchUserCounts fills the same four numbers /ranking/user prints, from
// the same subqueries, so a user never carries two different tallies.
func (h *Handler) attachSearchUserCounts(ctx context.Context, items []searchUserItem) {
	if len(items) == 0 {
		return
	}
	ids := make([]int, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	rows, err := rankUsers(ctx, h.db, `u.id`, ids, len(ids))
	if err != nil {
		slog.Warn("用户搜索的贡献统计失败", "error", err)
		return
	}
	byID := make(map[int]userRank, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	// The comment count is the community primitive's, not a local COUNT: this
	// site stores no comments any more. The batch caps at 100 ids, which is
	// above this lane's own ceiling of 50.
	commentCounts := h.comments.AuthorCounts(ctx, ids)
	for i := range items {
		r, ok := byID[items[i].ID]
		if !ok {
			continue
		}
		items[i].Moemoepoint = r.Moemoepoint
		items[i].PatchCount = int(r.PatchCount)
		items[i].ResourceCount = int(r.ResourceCount)
		items[i].CommentCount = int(commentCounts[items[i].ID])
	}
}
