package history

import (
	stderrors "errors"
	"strconv"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/utils"

	"github.com/gofiber/fiber/v3"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

type settingBody struct {
	BrowsingHistory string `json:"browsing_history"`
}

func settingOf(on bool) settingBody {
	if on {
		return settingBody{BrowsingHistory: catalogv2.BrowsingHistoryOn}
	}
	return settingBody{BrowsingHistory: catalogv2.BrowsingHistoryOff}
}

func (h *Handler) GetSetting(c fiber.Ctx) error {
	on, err := h.svc.Enabled(c.Context(), middleware.GetAccessToken(c))
	if err != nil {
		return fail(c, err)
	}
	return response.OK(c, settingOf(on))
}

func (h *Handler) PutSetting(c fiber.Ctx) error {
	var req settingBody
	if err := c.Bind().JSON(&req); err != nil {
		return response.Error(c, errors.ErrBadRequest("请求参数错误"))
	}
	if req.BrowsingHistory != catalogv2.BrowsingHistoryOn && req.BrowsingHistory != catalogv2.BrowsingHistoryOff {
		return response.Error(c, errors.ErrValidation("browsing_history 只能是 on 或 off"))
	}
	on, err := h.svc.SetEnabled(c.Context(), middleware.GetUserID(c), middleware.GetAccessToken(c),
		req.BrowsingHistory == catalogv2.BrowsingHistoryOn)
	if err != nil {
		return fail(c, err)
	}
	return response.OK(c, settingOf(on))
}

type listQuery struct {
	Cursor string `query:"cursor" validate:"omitempty,max=512"`
}

func (h *Handler) Works(c fiber.Ctx) error {
	var q listQuery
	if err := utils.ParseQueryAndValidate(c, &q); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	page, err := h.svc.Works(c.Context(), middleware.GetAccessToken(c), utils.ContentLimitForListBrowse(c), q.Cursor)
	if err != nil {
		return fail(c, err)
	}
	return response.OK(c, page)
}

func (h *Handler) Resources(c fiber.Ctx) error {
	var q listQuery
	if err := utils.ParseQueryAndValidate(c, &q); err != nil {
		return response.Error(c, errors.ErrBadRequest(err.Error()))
	}
	page, err := h.svc.Resources(c.Context(), middleware.GetUserID(c), middleware.GetAccessToken(c),
		utils.ContentLimitForListBrowse(c), q.Cursor)
	if err != nil {
		return fail(c, err)
	}
	return response.OK(c, page)
}

func (h *Handler) RecordWork(c fiber.Ctx) error {
	id, ok := positiveID(c)
	if !ok {
		return response.Error(c, errors.ErrBadRequest("无效的游戏 ID"))
	}
	if err := h.svc.RecordWork(c.Context(), middleware.GetAccessToken(c), int64(id)); err != nil {
		return fail(c, err)
	}
	return response.OK(c, nil)
}

func (h *Handler) RecordResource(c fiber.Ctx) error {
	id, ok := positiveID(c)
	if !ok {
		return response.Error(c, errors.ErrBadRequest("无效的资源 ID"))
	}
	if err := h.svc.RecordResource(c.Context(), middleware.GetUserID(c), id); err != nil {
		return fail(c, err)
	}
	return response.OK(c, nil)
}

func (h *Handler) Clear(c fiber.Ctx) error {
	scope := c.Query("scope", "site")
	if scope != "site" && scope != "all" {
		return response.Error(c, errors.ErrValidation("scope 只能是 site 或 all"))
	}
	if err := h.svc.Clear(c.Context(), middleware.GetUserID(c), middleware.GetAccessToken(c), scope == "all"); err != nil {
		return fail(c, err)
	}
	return response.OK(c, nil)
}

func positiveID(c fiber.Ctx) (int, bool) {
	id, err := strconv.Atoi(c.Params("id"))
	return id, err == nil && id > 0
}

func fail(c fiber.Ctx, err error) error {
	switch {
	case stderrors.Is(err, errBadCursor):
		return response.Error(c, errors.ErrBadRequest("无效的分页游标"))
	case stderrors.Is(err, catalogv2.ErrNoAccessToken):
		return response.Error(c, errors.ErrUnauthorized())
	case catalogv2.ReauthRequired(err):
		return response.Error(c, errors.ErrCatalogReauthRequired("鲲 Galgame 论坛数据拒绝了当前登录凭证，请退出登录后重新登录一次"))
	}
	return response.Upstream(c, err, "")
}
