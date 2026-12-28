package handler

import (
	"context"
	stderrors "errors"
	"strings"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/admin/dto"
	adminModel "kun-galgame-patch-api/internal/platform/admin/model"
	adminRepo "kun-galgame-patch-api/internal/platform/admin/repository"
	"kun-galgame-patch-api/internal/platform/admin/service"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchMerge "kun-galgame-patch-api/internal/platform/patch/merge"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	settingService "kun-galgame-patch-api/internal/platform/setting/service"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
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

func (h *AdminHandler) GetResources(ctx context.Context, in *dto.AdminPaginationRequest) (response.Page[patchModel.PatchResource], error) {
	resources, total, err := h.service.GetResources(ctx, in.Search, in.Page, in.Limit)
	if err != nil {
		return response.Page[patchModel.PatchResource]{}, errors.ErrInternal("")
	}
	h.attachResourceUsers(ctx, resources)
	h.attachPatchSummaries(ctx, resources)
	return response.PageOf(resources, total), nil
}

type updateResourceInput struct {
	httpapi.PathID
	Body dto.AdminUpdateResourceRequest
}

func (h *AdminHandler) UpdateResource(ctx context.Context, in *updateResourceInput) (httpapi.Message, error) {
	admin := middleware.MustGetUser(ctx)
	if err := h.service.UpdateResource(ctx, in.ID, in.Body.Note, admin.ID); err != nil {
		return "", httpapi.Refused(err, errors.ErrBadRequest)
	}
	return "Resource updated", nil
}

type deleteResourceInput struct {
	httpapi.PathID
	Body *httpapi.Reason
}

func (h *AdminHandler) DeleteResource(ctx context.Context, in *deleteResourceInput) (httpapi.Message, error) {
	admin := middleware.MustGetUser(ctx)
	if err := h.service.DeleteResource(ctx, in.ID, admin.ID, in.Body.Text()); err != nil {
		return "", httpapi.Refused(err, errors.ErrBadRequest)
	}
	return "Resource deleted", nil
}

type getUserPurgePreviewInput struct {
	httpapi.PathID
	PurgeOwnedPatches bool `query:"purge_owned_patches"`
}

func (h *AdminHandler) GetUserPurgePreview(ctx context.Context, in *getUserPurgePreviewInput) (*dto.UserPurgePreview, error) {
	preview, perr := h.service.PurgeUserPreview(ctx, in.ID,
		in.PurgeOwnedPatches, middleware.GetAccessToken(ctx))
	if perr != nil {
		return nil, errors.ErrInternal("")
	}
	return preview, nil
}

type purgeUserInput struct {
	httpapi.PathID
	Body dto.PurgeUserRequest
}

func (h *AdminHandler) PurgeUser(ctx context.Context, in *purgeUserInput) (*dto.UserPurgeResult, error) {
	admin := middleware.MustGetUser(ctx)
	res, perr := h.service.PurgeUser(ctx, in.ID, in.Body.PurgeOwnedPatches, admin.ID)
	if perr != nil {
		if appErr, ok := perr.(*errors.AppError); ok {
			return nil, appErr
		}
		return nil, response.Upstream(ctx, perr, "")
	}
	return res, nil
}

func (h *AdminHandler) GetGalgame(ctx context.Context, in *dto.AdminPaginationRequest) (response.Page[enricher.GalgameCard], error) {
	patches, total, err := h.service.GetAllPatches(ctx, in.Search, in.Page, in.Limit)
	if err != nil {
		return response.Page[enricher.GalgameCard]{}, errors.ErrInternal("")
	}
	cards := enricher.EnrichPatches(ctx, h.galgame, h.users, patches, "all")
	return response.PageOf(cards, total), nil
}

type switched struct {
	Enabled bool `json:"enabled"`
}

func (h *AdminHandler) GetCreatorOnly(ctx context.Context, _ *struct{}) (*switched, error) {
	return &switched{Enabled: h.service.GetSetting(ctx, settingService.KeyCreatorOnly)}, nil
}

type setCreatorOnlyInput struct {
	Body dto.AdminSettingBoolRequest
}

func (h *AdminHandler) SetCreatorOnly(ctx context.Context, in *setCreatorOnlyInput) (httpapi.Message, error) {
	if err := h.service.SetSetting(ctx, settingService.KeyCreatorOnly, in.Body.Enabled, middleware.MustGetUser(ctx).ID); err != nil {
		return "", errors.ErrInternal("")
	}
	return "Setting updated", nil
}

func (h *AdminHandler) GetDlsiteSetting(ctx context.Context, _ *struct{}) (*dto.AdminDlsiteSetting, error) {
	setting := h.service.GetDlsiteSetting(ctx)
	return &setting, nil
}

type setDlsiteSettingInput struct {
	Body dto.AdminDlsiteSetting
}

func (h *AdminHandler) SetDlsiteSetting(ctx context.Context, in *setDlsiteSettingInput) (*dto.AdminDlsiteSetting, error) {
	in.Body.LinkTemplate, in.Body.CouponURL = strings.TrimSpace(in.Body.LinkTemplate), strings.TrimSpace(in.Body.CouponURL)
	if in.Body.LinkTemplate != "" && (!isHTTPSLink(in.Body.LinkTemplate) || !strings.Contains(in.Body.LinkTemplate, "{workno}")) {
		return nil, errors.ErrBadRequest("联盟链接模板必须是 https 链接, 且包含 {workno}")
	}
	if in.Body.CouponURL != "" && !isHTTPSLink(in.Body.CouponURL) {
		return nil, errors.ErrBadRequest("优惠券页必须是 https 链接")
	}
	if err := h.service.SetDlsiteSetting(ctx, in.Body, middleware.MustGetUser(ctx).ID); err != nil {
		return nil, errors.ErrInternal("")
	}
	setting := h.service.GetDlsiteSetting(ctx)
	return &setting, nil
}

func isHTTPSLink(s string) bool {
	return strings.HasPrefix(s, "https://") && len(s) > len("https://") && !strings.ContainsAny(s, " \t\r\n")
}

func (h *AdminHandler) GetStats(ctx context.Context, in *dto.AdminStatsRequest) (*dto.AdminStatsResponse, error) {
	stats, err := h.service.GetStats(ctx, in.Days)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return stats, nil
}

func (h *AdminHandler) GetStatsSum(ctx context.Context, _ *struct{}) (*dto.AdminStatsSumResponse, error) {
	stats, err := h.service.GetStatsSum(ctx)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return stats, nil
}

type getResourceFileHistoryInput struct {
	dto.AdminPaginationRequest
	httpapi.PathID
}

func (h *AdminHandler) GetResourceFileHistory(ctx context.Context, in *getResourceFileHistoryInput) (response.Page[patchModel.PatchResourceFileHistory], error) {
	items, total, err := h.service.GetResourceFileHistory(ctx, in.ID, in.Page, in.Limit)
	if err != nil {
		return response.Page[patchModel.PatchResourceFileHistory]{}, errors.ErrInternal("")
	}
	return response.PageOf(items, total), nil
}

func (h *AdminHandler) GetLogs(ctx context.Context, in *dto.AdminPaginationRequest) (response.Page[adminModel.AdminLog], error) {
	logs, total, err := h.service.GetLogs(ctx, in.Page, in.Limit)
	if err != nil {
		return response.Page[adminModel.AdminLog]{}, errors.ErrInternal("")
	}
	h.attachLogUsers(ctx, logs)
	return response.PageOf(logs, total), nil
}

type getMergeRecordsInput struct {
	dto.AdminPaginationRequest
	Issues bool `query:"issues" doc:"Only what an undo could not put back"`
}

// GetMergeRecords lists what the catalog merge cron did and what each undo
// could not put back (?issues=true).
func (h *AdminHandler) GetMergeRecords(ctx context.Context, in *getMergeRecordsInput) (response.Page[adminRepo.MergeRecord], error) {
	items, total, err := h.service.ListMergeRecords(ctx, in.Page, in.Limit, in.Issues)
	if err != nil {
		return response.Page[adminRepo.MergeRecord]{}, errors.ErrInternal("")
	}
	return response.PageOf(items, total), nil
}

type retryMergeUndoInput struct {
	httpapi.PathID64
}

func (h *AdminHandler) RetryMergeUndo(ctx context.Context, in *retryMergeUndoInput) (*patchMerge.UndoReport, error) {
	report, err := h.service.RetryMergeUndo(ctx, in.ID)
	switch {
	case stderrors.Is(err, adminRepo.ErrNoFailedUndo):
		return nil, errors.ErrConflict("这条合并没有失败的撤销可以重试")
	case err != nil:
		return nil, errors.ErrInternal("撤销仍然失败：" + err.Error())
	}
	return report, nil
}

type orphanPage struct {
	Items        []patchModel.Patch `json:"items"`
	Total        int64              `json:"total"`
	PendingCount int64              `json:"pending_count"`
	BadVndbCount int64              `json:"bad_vndb_count"`
}

func (h *AdminHandler) GetOrphanPatches(ctx context.Context, in *dto.AdminPaginationRequest) (*orphanPage, error) {
	candidateIDs, err := h.service.GetOrphanCandidateIDs(ctx)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	existing := make([]int, 0, len(candidateIDs))
	for start := 0; start < len(candidateIDs); start += galgameClient.BatchMaxIDs {
		end := min(start+galgameClient.BatchMaxIDs, len(candidateIDs))
		briefs, bErr := h.galgame.GalgameBatch(ctx, candidateIDs[start:end], "")
		if bErr != nil {
			return nil, errors.ErrInternal("鲲 Galgame 论坛数据校验失败")
		}
		for _, b := range briefs {
			existing = append(existing, b.ID)
		}
	}

	items, total, err := h.service.GetOrphanPatches(ctx, in.Page, in.Limit, existing)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	pending, badVndb, cErr := h.service.CountOrphanPatches(ctx, existing)
	if cErr != nil {
		return nil, errors.ErrInternal("")
	}
	return &orphanPage{Items: items, Total: total, PendingCount: pending, BadVndbCount: badVndb}, nil
}
