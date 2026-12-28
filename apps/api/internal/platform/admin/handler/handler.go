package handler

import (
	"context"
	stderrors "errors"
	"strconv"
	"strings"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/admin/dto"
	adminModel "kun-galgame-patch-api/internal/platform/admin/model"
	adminRepo "kun-galgame-patch-api/internal/platform/admin/repository"
	"kun-galgame-patch-api/internal/platform/admin/service"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	settingService "kun-galgame-patch-api/internal/platform/setting/service"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
	"kun-galgame-patch-api/pkg/utils"

	"github.com/gofiber/fiber/v3"
)

type AdminHandler struct {
	service *service.AdminService
	galgame *galgameClient.Client
	users   *userclient.Client
}

func New(svc *service.AdminService, galgame *galgameClient.Client, users *userclient.Client) *AdminHandler {
	return &AdminHandler{service: svc, galgame: galgame, users: users}
}

func (h *AdminHandler) attachResourceUsers(ctx context.Context, rs []patchModel.PatchResource) {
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

func (h *AdminHandler) attachPatchSummaries(ctx context.Context, resources []patchModel.PatchResource) {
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
	summaries := enricher.BuildPatchSummaryMap(ctx, h.galgame, h.service, ids)
	for i := range resources {
		if s, ok := summaries[resources[i].GalgameID]; ok {
			summary := s
			resources[i].Patch = &summary
		}
	}
}

func (h *AdminHandler) attachLogUsers(ctx context.Context, ls []adminModel.AdminLog) {
	uids := make([]int, 0, len(ls))
	for _, l := range ls {
		uids = append(uids, l.UserID)
	}
	briefs := userclient.BriefMapByInt(ctx, h.users, uids)
	for i := range ls {
		if b := briefs[ls[i].UserID]; b != nil {
			ls[i].User = patchModel.NewPatchUser(b)
		}
	}
}

func getIDParam(c fiber.Ctx, name string) (int, error) {
	id, err := strconv.Atoi(c.Params(name))
	if err != nil || id < 1 {
		return 0, errors.ErrBadRequest("invalid ID")
	}
	return id, nil
}

func (h *AdminHandler) GetResources(c fiber.Ctx) error {
	var req dto.AdminPaginationRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}

	resources, total, err := h.service.GetResources(c.Context(), req.Search, req.Page, req.Limit)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	h.attachResourceUsers(c.Context(), resources)
	h.attachPatchSummaries(c.Context(), resources)
	return response.Paginated(c, resources, total)
}

func (h *AdminHandler) UpdateResource(c fiber.Ctx) error {
	id, err := getIDParam(c, "id")
	if err != nil {
		return response.Error(c, err.(*errors.AppError))
	}

	var req dto.AdminUpdateResourceRequest
	if err := utils.ParseAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}

	admin := middleware.MustGetUser(c)
	if err := h.service.UpdateResource(c.Context(), id, req.Note, admin.ID); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	return response.OKMessage(c, "Resource updated")
}

func (h *AdminHandler) DeleteResource(c fiber.Ctx) error {
	id, err := getIDParam(c, "id")
	if err != nil {
		return response.Error(c, err.(*errors.AppError))
	}

	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.Bind().JSON(&body)
	reason := strings.TrimSpace(body.Reason)
	if rs := []rune(reason); len(rs) > 500 {
		reason = string(rs[:500])
	}

	admin := middleware.MustGetUser(c)
	if err := h.service.DeleteResource(c.Context(), id, admin.ID, reason); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	return response.OKMessage(c, "Resource deleted")
}

func (h *AdminHandler) GetUserPurgePreview(c fiber.Ctx) error {
	id, err := getIDParam(c, "id")
	if err != nil {
		return response.Error(c, err.(*errors.AppError))
	}
	preview, perr := h.service.PurgeUserPreview(c.Context(), id,
		fiber.Query(c, "purge_owned_patches", false), middleware.GetAccessToken(c))
	if perr != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OK(c, preview)
}

func (h *AdminHandler) PurgeUser(c fiber.Ctx) error {
	id, err := getIDParam(c, "id")
	if err != nil {
		return response.Error(c, err.(*errors.AppError))
	}
	var req dto.PurgeUserRequest
	if err := utils.ParseAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}

	admin := middleware.MustGetUser(c)
	res, perr := h.service.PurgeUser(c.Context(), id, req.PurgeOwnedPatches, admin.ID)
	if perr != nil {
		if appErr, ok := perr.(*errors.AppError); ok {
			return response.Error(c, appErr)
		}
		return response.Upstream(c, perr, "")
	}
	return response.OK(c, res)
}

func (h *AdminHandler) GetGalgame(c fiber.Ctx) error {
	var req dto.AdminPaginationRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}

	patches, total, err := h.service.GetAllPatches(c.Context(), req.Search, req.Page, req.Limit)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	cards := enricher.EnrichPatches(c.Context(), h.galgame, h.users, patches, "all")
	return response.Paginated(c, cards, total)
}

func (h *AdminHandler) GetCreatorOnly(c fiber.Ctx) error {
	return response.OK(c, map[string]bool{"enabled": h.service.GetSetting(c.Context(), settingService.KeyCreatorOnly)})
}

func (h *AdminHandler) SetCreatorOnly(c fiber.Ctx) error {
	var req dto.AdminSettingBoolRequest
	if err := utils.ParseAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	if err := h.service.SetSetting(c.Context(), settingService.KeyCreatorOnly, req.Enabled, middleware.MustGetUser(c).ID); err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OKMessage(c, "Setting updated")
}

func (h *AdminHandler) GetDlsiteSetting(c fiber.Ctx) error {
	return response.OK(c, h.service.GetDlsiteSetting(c.Context()))
}

func (h *AdminHandler) SetDlsiteSetting(c fiber.Ctx) error {
	var req dto.AdminDlsiteSetting
	if err := utils.ParseAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	req.LinkTemplate, req.CouponURL = strings.TrimSpace(req.LinkTemplate), strings.TrimSpace(req.CouponURL)
	if req.LinkTemplate != "" && (!isHTTPSLink(req.LinkTemplate) || !strings.Contains(req.LinkTemplate, "{workno}")) {
		return response.Error(c, errors.ErrBadRequest("联盟链接模板必须是 https 链接, 且包含 {workno}"))
	}
	if req.CouponURL != "" && !isHTTPSLink(req.CouponURL) {
		return response.Error(c, errors.ErrBadRequest("优惠券页必须是 https 链接"))
	}
	if err := h.service.SetDlsiteSetting(c.Context(), req, middleware.MustGetUser(c).ID); err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OK(c, h.service.GetDlsiteSetting(c.Context()))
}

func isHTTPSLink(s string) bool {
	return strings.HasPrefix(s, "https://") && len(s) > len("https://") && !strings.ContainsAny(s, " \t\r\n")
}

func (h *AdminHandler) GetStats(c fiber.Ctx) error {
	var req dto.AdminStatsRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	stats, err := h.service.GetStats(c.Context(), req.Days)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OK(c, stats)
}

func (h *AdminHandler) GetStatsSum(c fiber.Ctx) error {
	stats, err := h.service.GetStatsSum(c.Context())
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OK(c, stats)
}

func (h *AdminHandler) GetResourceFileHistory(c fiber.Ctx) error {
	resourceID, perr := strconv.Atoi(c.Params("id"))
	if perr != nil || resourceID <= 0 {
		return response.Error(c, errors.ErrBadRequest("invalid resource id"))
	}
	var req dto.AdminPaginationRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	items, total, err := h.service.GetResourceFileHistory(c.Context(), resourceID, req.Page, req.Limit)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.Paginated(c, items, total)
}

func (h *AdminHandler) GetLogs(c fiber.Ctx) error {
	var req dto.AdminPaginationRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}

	logs, total, err := h.service.GetLogs(c.Context(), req.Page, req.Limit)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	h.attachLogUsers(c.Context(), logs)
	return response.Paginated(c, logs, total)
}

// GetMergeRecords lists what the catalog merge cron did and what each undo
// could not put back (?issues=true).
func (h *AdminHandler) GetMergeRecords(c fiber.Ctx) error {
	var req dto.AdminPaginationRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	items, total, err := h.service.ListMergeRecords(c.Context(), req.Page, req.Limit, c.Query("issues") == "true")
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.Paginated(c, items, total)
}

func (h *AdminHandler) RetryMergeUndo(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return response.Error(c, errors.ErrBadRequest("invalid id"))
	}
	report, err := h.service.RetryMergeUndo(c.Context(), id)
	switch {
	case stderrors.Is(err, adminRepo.ErrNoFailedUndo):
		return response.Error(c, errors.ErrConflict("这条合并没有失败的撤销可以重试"))
	case err != nil:
		return response.Error(c, errors.ErrInternal("撤销仍然失败："+err.Error()))
	}
	return response.OK(c, report)
}

func (h *AdminHandler) GetOrphanPatches(c fiber.Ctx) error {
	var req dto.AdminPaginationRequest
	if err := utils.ParseQueryAndValidate(c, &req); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}

	candidateIDs, err := h.service.GetOrphanCandidateIDs(c.Context())
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	existing := make([]int, 0, len(candidateIDs))
	for start := 0; start < len(candidateIDs); start += galgameClient.BatchMaxIDs {
		end := min(start+galgameClient.BatchMaxIDs, len(candidateIDs))
		briefs, bErr := h.galgame.GalgameBatch(c.Context(), candidateIDs[start:end], "")
		if bErr != nil {
			return response.Error(c, errors.ErrInternal("鲲 Galgame 论坛数据校验失败"))
		}
		for _, b := range briefs {
			existing = append(existing, b.ID)
		}
	}

	items, total, err := h.service.GetOrphanPatches(c.Context(), req.Page, req.Limit, existing)
	if err != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	pending, badVndb, cErr := h.service.CountOrphanPatches(c.Context(), existing)
	if cErr != nil {
		return response.Error(c, errors.ErrInternal(""))
	}
	return response.OK(c, map[string]any{
		"items":          items,
		"total":          total,
		"pending_count":  pending,
		"bad_vndb_count": badVndb,
	})
}
