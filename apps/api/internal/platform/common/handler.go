package common

import (
	"context"
	stderrors "errors"
	"log/slog"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/internal/middleware"
	commentService "kun-galgame-patch-api/internal/platform/comment/service"
	"kun-galgame-patch-api/internal/platform/favorite"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/artifactclient"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
	"kun-galgame-patch-api/pkg/utils"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

type CommonHandler struct {
	db        database.Conn
	patches   *patchRepo.PatchRepository
	galgame   *galgameClient.Client
	favorites *favorite.Service
	users     *userclient.Client
	art       *artifactclient.Client
	// comments answers the two things this file still needs from the comment
	// walls now that they live in the community primitive: the home page's
	// newest rows, and how many comments a listed user has written.
	comments CommentSource
}

// CommentSource is the community-backed comment service, narrowed to what the
// mixed lists here ask of it.
type CommentSource interface {
	SiteFeed(ctx context.Context, cursor string, limit int, cl string, db commentService.PatchSummaryDB) (*commentService.FeedPage, error)
	AuthorBoard(ctx context.Context, limit int) []int
	AuthorCounts(ctx context.Context, userIDs []int) map[int]int64
}

func NewHandler(db database.Conn, patches *patchRepo.PatchRepository, galgame *galgameClient.Client, favorites *favorite.Service, users *userclient.Client, art *artifactclient.Client, comments CommentSource) *CommonHandler {
	return &CommonHandler{db: db, patches: patches, galgame: galgame, favorites: favorites, users: users, art: art, comments: comments}
}

func (h *CommonHandler) attachResourceUsers(ctx context.Context, rs []patchModel.PatchResource) {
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

func (h *CommonHandler) GetHome(c fiber.Ctx) error {
	cl := utils.ContentLimitForListBrowse(c)
	exclude, appErr := utils.TagExclusionFromQuery(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	excluded, err := h.excludedWorkIDs(c.Context(), exclude)
	if err != nil {
		return response.Upstream(c, err, "")
	}

	var onHome database.Where
	if !utils.IncludeEmptyGalgames(c) {
		onHome.And(`patch.resource_count > 0`)
	}
	patchRepo.WhereListable(&onHome, cl)
	patchRepo.WhereNotIn(&onHome, "patch.id", excluded)
	patches, err := h.patches.QueryPatches(c.Context(), onHome, patchRepo.PatchesNewest, 0, homeGalgameCount*homeGalgameOverfetch)
	if err != nil {
		slog.ErrorContext(c.Context(), "home: patches failed", "error", err)
	}
	resources, err := h.patches.QueryResources(c.Context(), wherePublicResources(excluded), patchRepo.ResourcesNewest, 0, 6)
	if err != nil {
		slog.ErrorContext(c.Context(), "home: resources failed", "error", err)
	}

	resources = enricher.FilterByGalgameContentLimit(c.Context(), h.galgame, resources, func(r patchModel.PatchResource) int { return r.GalgameID }, cl)

	patchModel.RenderResourceNotes(resources)
	h.attachResourceUsers(c.Context(), resources)
	h.attachPatchSummaries(c.Context(), resources)
	patchModel.StripResourceSecrets(resources)

	// The comment strip comes from the community primitive's site feed, which
	// keysets on creation time rather than id — the import gives historical
	// comments fresh ids, so id order is import order.
	comments := []*commentService.FeedItem{}
	if page, err := h.comments.SiteFeed(c.Context(), "", homeCommentCount, cl, h.patches); err != nil {
		slog.ErrorContext(c.Context(), "home: comment strip failed", "error", err)
	} else {
		comments = page.Items
	}

	galgames := enricher.EnrichPatchCards(c.Context(), h.galgame, h.users, patches, cl)
	if len(galgames) > homeGalgameCount {
		galgames = galgames[:homeGalgameCount]
	}

	return response.OK(c, homeResponse{
		Galgames:  galgames,
		Resources: resources,
		Comments:  comments,
	})
}

type galgameListRequest struct {
	SelectedType   string `query:"selected_type" validate:"required,min=1,max=107"`
	SortField      string `query:"sort_field" validate:"required,oneof=resource_update_time created view download release_date popularity updated"`
	SortOrder      string `query:"sort_order" validate:"required,oneof=asc desc"`
	Page           int    `query:"page" validate:"required,min=1"`
	Limit          int    `query:"limit" validate:"required,min=1,max=24"`
	ReleasedFrom   string `query:"released_from"`
	ReleasedTo     string `query:"released_to"`
	ReleasedMonths string `query:"released_months"`
	Indexed        bool   `query:"indexed"`
	Library        bool   `query:"library"`
	Language       string `query:"language" validate:"omitempty,max=107"`
	Platform       string `query:"platform" validate:"omitempty,max=107"`
	CompanyID      int    `query:"company_id" validate:"omitempty,min=1"`
	TagIDs         string `query:"tag_ids" validate:"omitempty,max=107"`
}

type commentListRequest struct {
	SortField string `query:"sort_field" validate:"required,oneof=created like_count"`
	SortOrder string `query:"sort_order" validate:"required,oneof=asc desc"`
	Page      int    `query:"page" validate:"required,min=1"`
	Limit     int    `query:"limit" validate:"required,min=1,max=50"`
}

// wherePublicResources are the resources every list shows.
func wherePublicResources(excludedWorks []int) database.Where {
	var w database.Where
	w.And(`patch_resource.status = 0`)
	w.And(patchRepo.LiveResource)
	patchRepo.WhereNotIn(&w, "patch_resource.galgame_id", excludedWorks)
	return w
}

func (h *CommonHandler) attachPatchSummaries(ctx context.Context, resources []patchModel.PatchResource) {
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

type resourceListRequest struct {
	SortField string `query:"sort_field" validate:"required,oneof=update_time created download like_count"`
	SortOrder string `query:"sort_order" validate:"required,oneof=asc desc"`
	Model     string `query:"model" validate:"omitempty,max=100"`
	Page      int    `query:"page" validate:"required,min=1"`
	Limit     int    `query:"limit" validate:"required,min=1,max=50"`
}

func (h *CommonHandler) GetGlobalResources(c fiber.Ctx) error {
	var req resourceListRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	cl := utils.ContentLimitForListBrowse(c)
	exclude, appErr := utils.TagExclusionFromQuery(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	excluded, xerr := h.excludedWorkIDs(c.Context(), exclude)
	if xerr != nil {
		return response.Upstream(c, xerr, "")
	}

	w := wherePublicResources(excluded)
	if m := strings.TrimSpace(req.Model); m != "" {
		w.And(`patch_resource.model_name ILIKE ?`, "%"+m+"%")
	}
	// Both halves come from the request's closed vocabularies.
	order := patchRepo.Order("patch_resource." + req.SortField + " " + req.SortOrder + ", patch_resource.id DESC")
	resources, total, err := h.patches.PageResources(c.Context(), w, order, (req.Page-1)*req.Limit, req.Limit)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	resources = enricher.FilterByGalgameContentLimit(c.Context(), h.galgame, resources, func(r patchModel.PatchResource) int { return r.GalgameID }, cl)
	patchModel.RenderResourceNotes(resources)
	h.attachResourceUsers(c.Context(), resources)
	h.attachPatchSummaries(c.Context(), resources)
	patchModel.StripResourceSecrets(resources)
	return response.Paginated(c, resources, total)
}

func (h *CommonHandler) ResourceCards(ctx context.Context, ids []int, cl string) ([]patchModel.PatchResource, error) {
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

func (h *CommonHandler) GetResourceDetail(c fiber.Ctx) error {
	cl := utils.ContentLimitForListBrowse(c)

	resourceID, idErr := strconv.Atoi(c.Params("id"))
	if idErr != nil || resourceID < 1 {
		return response.Error(c, errors.ErrBadRequest("invalid resource id"))
	}
	found, dbErr := h.patches.GetResource(c.Context(), resourceID)
	if dbErr != nil && !stderrors.Is(dbErr, pgx.ErrNoRows) {
		return response.Error(c, errors.ErrInternal(""))
	}
	if dbErr != nil || found.Status == 2 {
		return response.Error(c, errors.ErrNotFound("resource not found"))
	}

	resource := *found
	var patchCard *enricher.GalgameCard
	if patch, err := h.patches.GetPatch(c.Context(), resource.GalgameID); err == nil {
		patchCard = enricher.EnrichPatch(c.Context(), h.galgame, h.users, patch, cl)
	}
	if patchCard == nil {
		return response.Error(c, errors.ErrNotFound("resource not found"))
	}

	const recTarget = 5
	const mostDownloaded patchRepo.Order = `patch_resource.download DESC, patch_resource.id DESC`
	var sameGame database.Where
	sameGame.And(`patch_resource.galgame_id = ? AND patch_resource.id <> ? AND patch_resource.status = 0`, resource.GalgameID, resource.ID)
	recs, recErr := h.patches.QueryResources(c.Context(), sameGame, mostDownloaded, 0, recTarget)

	if len(recs) < recTarget {
		var popular database.Where
		popular.And(`patch_resource.galgame_id <> ? AND patch_resource.status = 0 AND patch_resource.download > 500`, resource.GalgameID)
		pool, err := h.patches.QueryResources(c.Context(), popular, `patch_resource.id`, 0, 20)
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

	recs = enricher.FilterByGalgameContentLimit(c.Context(), h.galgame, recs, func(r patchModel.PatchResource) int { return r.GalgameID }, cl)

	resource.NoteHTML = markdown.MustRender(resource.Note)
	patchModel.RenderResourceNotes(recs)

	if resource.Status != 0 {
		resource.Content = ""
		resource.S3Key = ""
		resource.Code = ""
		resource.Password = ""
		resource.ArchiveComment = ""
	} else if resource.ArtifactUUID != "" && h.art != nil {
		if dl, derr := h.art.Download(c.Context(), resource.ArtifactUUID); derr == nil {
			resource.DownloadURL = dl.Url
		} else {
			slog.Warn("resource detail renders without a download link",
				"resource_id", resource.ID, "artifact_uuid", resource.ArtifactUUID, "error", derr)
		}
	}

	one := []patchModel.PatchResource{resource}
	if err := h.patches.MarkAwaitingPassword(c.Context(), one); err != nil {
		slog.Warn("resource detail: reading normalize failures failed", "resource_id", resource.ID, "error", err)
	}
	h.attachResourceUsers(c.Context(), one)
	resource = one[0]
	h.attachResourceUsers(c.Context(), recs)
	patchModel.StripResourceSecrets(recs)

	if u := middleware.GetUser(c); u != nil && u.ID > 0 {
		ids := make([]int, 0, len(recs)+1)
		ids = append(ids, resource.ID)
		for i := range recs {
			ids = append(ids, recs[i].ID)
		}
		likedIDs, err := h.patches.LikedResourceIDs(c.Context(), u.ID, ids)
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

		_, err = h.patches.FindResourceFavorite(c.Context(), u.ID, resource.ID)
		resource.IsFavorite = err == nil
	}

	return response.OK(c, map[string]any{
		"resource":        resource,
		"patch":           patchCard,
		"recommendations": recs,
	})
}

type rankingUser struct {
	ID              int                   `json:"id"`
	Name            string                `json:"name"`
	Avatar          string                `json:"avatar"`
	AvatarImageHash string                `json:"avatar_image_hash"`
	Cosmetics       *userclient.Cosmetics `json:"cosmetics,omitempty"`
	Moemoepoint     int                   `json:"moemoepoint"`
	PatchCount      int64                 `json:"patch_count"`
	ResourceCount   int64                 `json:"resource_count"`
	CommentCount    int64                 `json:"comment_count"`
}

type userRank struct {
	ID            int
	Moemoepoint   int
	PatchCount    int64
	ResourceCount int64
}

// rankUsers takes orderBy as written. With ids it fills in those rows instead,
// for an order SQL cannot see.
func rankUsers(ctx context.Context, db database.Conn, orderBy string, ids []int, limit int) ([]userRank, error) {
	var w database.Where
	if ids != nil {
		w.And(`u.id = ANY(?::int[])`, ids)
	}
	sql := `SELECT u.id, u.moemoepoint,
		(SELECT count(*) FROM patch p WHERE p.user_id = u.id AND p.catalog_deleted_at IS NULL) AS patch_count,
		(SELECT count(*) FROM patch_resource r WHERE r.user_id = u.id AND NOT EXISTS (
			SELECT 1 FROM patch d WHERE d.id = r.galgame_id AND d.catalog_deleted_at IS NOT NULL)) AS resource_count
		FROM "user" u` + w.SQL() + ` ORDER BY ` + orderBy + w.Bind(` LIMIT ?`, limit)
	return database.Rows[userRank](ctx, db, sql, w.Args()...)
}

func (h *CommonHandler) GetUserRanking(c fiber.Ctx) error {
	sortBy := c.Query("sort_by", c.Query("sortBy", "moemoepoint"))

	const limit = 60
	orderBy := "u.moemoepoint DESC, u.id DESC"
	switch sortBy {
	case "patch", "patch_count":
		orderBy = "patch_count DESC, u.moemoepoint DESC, u.id DESC"
	case "resource", "resource_count":
		orderBy = "resource_count DESC, u.moemoepoint DESC, u.id DESC"
	}

	// Comments cannot be ordered in SQL — they live in the community primitive —
	// so that one sort asks the primitive who the top authors are and this query
	// only fills in the rest of their row.
	var board []int
	if sortBy == "comment" || sortBy == "comment_count" {
		if board = h.comments.AuthorBoard(c.Context(), limit); len(board) == 0 {
			return response.OK(c, []rankingUser{})
		}
	}

	rows, err := rankUsers(c.Context(), h.db, orderBy, board, limit)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	if board != nil {
		rank := make(map[int]int, len(board))
		for i, id := range board {
			rank[id] = i
		}
		slices.SortFunc(rows, func(a, b userRank) int { return rank[a.ID] - rank[b.ID] })
	}

	uids := make([]int, 0, len(rows))
	for _, r := range rows {
		uids = append(uids, r.ID)
	}
	briefs := userclient.BriefMapByInt(c.Context(), h.users, uids)
	commentCounts := h.comments.AuthorCounts(c.Context(), uids)

	out := make([]rankingUser, 0, len(rows))
	for _, r := range rows {
		ru := rankingUser{
			ID:            r.ID,
			Moemoepoint:   r.Moemoepoint,
			PatchCount:    r.PatchCount,
			ResourceCount: r.ResourceCount,
			CommentCount:  commentCounts[r.ID],
		}
		if b := briefs[r.ID]; b != nil {
			if b.Status != 0 {
				continue
			}
			ru.Name = b.Name
			ru.Avatar = b.Avatar
			ru.AvatarImageHash = b.AvatarImageHash
			ru.Cosmetics = b.Cosmetics
		}
		out = append(out, ru)
	}
	return response.OK(c, out)
}

func (h *CommonHandler) GetPatchRanking(c fiber.Ctx) error {
	cl := utils.ContentLimitForListBrowse(c)
	sortBy := c.Query("sort_by", c.Query("sortBy", "view"))
	exclude, appErr := utils.TagExclusionFromQuery(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	excluded, xerr := h.excludedWorkIDs(c.Context(), exclude)
	if xerr != nil {
		return response.Upstream(c, xerr, "")
	}

	// The sort select offers comment and resource too. Without a case here they
	// fell through to the default and the page served the view ranking under the
	// other label, which reads as "the rankings are all the same".
	column := "view"
	switch sortBy {
	case "download":
		column = "download"
	case "favorite", "favorite_by", "favorite_count":
		column = "favorite_count"
	case "comment", "comment_count":
		column = "comment_count"
	case "resource", "resource_count":
		column = "resource_count"
	}

	var w database.Where
	w.And(`patch.status = 0`)
	if !utils.IncludeEmptyGalgames(c) {
		w.And(`patch.resource_count > 0`)
	}
	patchRepo.WhereListable(&w, cl)
	patchRepo.WhereNotIn(&w, "patch.id", excluded)
	patches, err := h.patches.QueryPatches(c.Context(), w, patchRepo.Order("patch."+column+" DESC, patch.id DESC"), 0, 60)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OK(c, enricher.EnrichPatches(c.Context(), h.galgame, h.users, patches, cl))
}

func (h *CommonHandler) GetMoyuHasPatch(c fiber.Ctx) error {
	vndbIDs, err := database.Column[string](c.Context(), h.db, `SELECT DISTINCT p.vndb_id FROM patch p
		JOIN patch_resource r ON r.galgame_id = p.id WHERE p.catalog_deleted_at IS NULL`)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OK(c, vndbIDs)
}

func calendarContentLimits(cl string) []string {
	switch cl {
	case "nsfw":
		return []string{"nsfw"}
	case "all":
		return []string{"sfw", "nsfw"}
	default:
		return []string{"sfw"}
	}
}

func (h *CommonHandler) enrichCalendarItems(c fiber.Ctx, briefs []galgameClient.GalgameBrief) []enricher.CalendarCard {
	ids := make([]int, 0, len(briefs))
	for i := range briefs {
		if briefs[i].ID > 0 {
			ids = append(ids, briefs[i].ID)
		}
	}
	cards := enricher.EnrichCalendarBriefs(briefs, h.localPatchMap(c.Context(), ids))

	if uid := middleware.GetUserID(c); uid > 0 {
		fav := h.calendarFavoriteSet(c, uid, ids)
		for i := range cards {
			if fav[cards[i].ID] {
				cards[i].IsFavorite = true
			}
		}
	}
	return cards
}

// calendarFavoriteSet used to count user_patch_favorite_relation, which the
// 2026-09-07 cutover froze: these hearts went on showing whatever was true
// that day while the game page beside them read the catalog and disagreed.
func (h *CommonHandler) calendarFavoriteSet(c fiber.Ctx, uid int, ids []int) map[int]bool {
	set := make(map[int]bool, len(ids))
	token := middleware.GetAccessToken(c)
	if token == "" || len(ids) == 0 {
		return set
	}
	works := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !patchModel.IsLocalOnly(id) {
			works = append(works, int64(id))
		}
	}
	held, err := h.favorites.HoldsAll(c.Context(), uid, token, works)
	if err != nil {
		slog.Warn("calendar favorite set failed", "error", err)
		return set
	}
	for _, id := range ids {
		if held[int64(id)] {
			set[id] = true
		}
	}
	return set
}

func (h *CommonHandler) GetGalgameCalendar(c fiber.Ctx) error {
	cl := utils.ContentLimitForListBrowse(c)
	month := strings.TrimSpace(c.Query("month"))
	if _, err := time.Parse("2006-01", month); month != "" && err != nil {
		return response.Error(c, errors.ErrBadRequest("月份格式应为 YYYY-MM"))
	}
	exclude, appErr := utils.TagExclusionFromQuery(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}

	merged, err := h.fetchCalendarMonth(c.Context(), month, cl, exclude)
	if err != nil {
		return response.Upstream(c, err, "")
	}
	if merged == nil {
		return response.Error(c, errors.ErrInternal("调用鲲 Galgame 论坛数据失败"))
	}

	return response.OK(c, fiber.Map{
		"month": merged.Month,
		"today": merged.Today,
		"items": h.enrichCalendarItems(c, merged.Items),
		"meta":  merged.Meta,
	})
}

func (h *CommonHandler) fetchCalendarMonth(ctx context.Context, month, cl string, exclude catalogv2.TagExclusion) (*galgameClient.GalgameCalendar, error) {
	var merged *galgameClient.GalgameCalendar
	for _, lim := range calendarContentLimits(cl) {
		cal, err := h.galgame.GetGalgameCalendar(ctx, month, lim, exclude)
		if err != nil {
			return nil, err
		}
		if merged == nil {
			merged = cal
			continue
		}
		merged.Items = append(merged.Items, cal.Items...)
		merged.Meta.Count += cal.Meta.Count
		merged.Meta.HasPrev = merged.Meta.HasPrev || cal.Meta.HasPrev
		merged.Meta.HasNext = merged.Meta.HasNext || cal.Meta.HasNext
		merged.Meta.MinMonth = minMonthStr(merged.Meta.MinMonth, cal.Meta.MinMonth)
		merged.Meta.MaxMonth = maxMonthStr(merged.Meta.MaxMonth, cal.Meta.MaxMonth)
	}
	return merged, nil
}

func minMonthStr(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	case b < a:
		return b
	default:
		return a
	}
}

func maxMonthStr(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	case b > a:
		return b
	default:
		return a
	}
}
