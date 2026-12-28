package history

import (
	"context"
	stderrors "errors"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

type settingBody struct {
	BrowsingHistory string `json:"browsing_history" enum:"on,off"`
}

func settingOf(on bool) *settingBody {
	if on {
		return &settingBody{BrowsingHistory: catalogv2.BrowsingHistoryOn}
	}
	return &settingBody{BrowsingHistory: catalogv2.BrowsingHistoryOff}
}

func (h *Handler) GetSetting(ctx context.Context, _ *struct{}) (*settingBody, error) {
	on, err := h.svc.Enabled(ctx, middleware.GetAccessToken(ctx))
	if err != nil {
		return nil, fail(ctx, err)
	}
	return settingOf(on), nil
}

type putSettingInput struct {
	Body settingBody
}

func (h *Handler) PutSetting(ctx context.Context, in *putSettingInput) (*settingBody, error) {
	on, err := h.svc.SetEnabled(ctx, middleware.GetUserID(ctx), middleware.GetAccessToken(ctx),
		in.Body.BrowsingHistory == catalogv2.BrowsingHistoryOn)
	if err != nil {
		return nil, fail(ctx, err)
	}
	return settingOf(on), nil
}

type ListQuery struct {
	Cursor string `query:"cursor" maxLength:"512"`
}

type worksInput struct {
	ListQuery
	filter.Audience
}

func (h *Handler) Works(ctx context.Context, in *worksInput) (Page[WorkItem], error) {
	page, err := h.svc.Works(ctx, middleware.GetAccessToken(ctx), in.Limited(), in.Cursor)
	if err != nil {
		return Page[WorkItem]{}, fail(ctx, err)
	}
	return page, nil
}

type resourcesInput struct {
	ListQuery
	filter.Audience
}

func (h *Handler) Resources(ctx context.Context, in *resourcesInput) (Page[ResourceItem], error) {
	page, err := h.svc.Resources(ctx, middleware.GetUserID(ctx), middleware.GetAccessToken(ctx),
		in.Limited(), in.Cursor)
	if err != nil {
		return Page[ResourceItem]{}, fail(ctx, err)
	}
	return page, nil
}

func (h *Handler) RecordWork(ctx context.Context, in *httpapi.PathID64) (httpapi.Message, error) {
	if err := h.svc.RecordWork(ctx, middleware.GetAccessToken(ctx), in.ID); err != nil {
		return "", fail(ctx, err)
	}
	return httpapi.Done, nil
}

func (h *Handler) RecordResource(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	if err := h.svc.RecordResource(ctx, middleware.GetUserID(ctx), in.ID); err != nil {
		return "", fail(ctx, err)
	}
	return httpapi.Done, nil
}

type clearInput struct {
	Scope string `query:"scope" default:"site" enum:"site,all" doc:"all also clears the history other NextMoe sites recorded"`
}

func (h *Handler) Clear(ctx context.Context, in *clearInput) (httpapi.Message, error) {
	if err := h.svc.Clear(ctx, middleware.GetUserID(ctx), middleware.GetAccessToken(ctx), in.Scope == "all"); err != nil {
		return "", fail(ctx, err)
	}
	return httpapi.Done, nil
}

func fail(ctx context.Context, err error) error {
	switch {
	case stderrors.Is(err, errBadCursor):
		return errors.ErrBadRequest("无效的分页游标")
	case stderrors.Is(err, catalogv2.ErrNoAccessToken):
		return errors.ErrUnauthorized()
	case catalogv2.ReauthRequired(err):
		return errors.ErrCatalogReauthRequired("鲲 Galgame 论坛数据拒绝了当前登录凭证，请退出登录后重新登录一次")
	}
	return response.Upstream(ctx, err, "")
}
