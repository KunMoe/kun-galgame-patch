package handler

import (
	"context"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/community/anchor"
	"kun-galgame-patch-api/internal/platform/community/engagement"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

type EngagementHandler struct {
	service *engagement.Service
}

func NewEngagementHandler(service *engagement.Service) *EngagementHandler {
	return &EngagementHandler{service: service}
}

type WallRequest struct {
	Kind string `json:"kind" enum:"patch,resource"`
	ID   int    `json:"id" minimum:"1"`
}

type wallNotificationRequest struct {
	WallRequest
	Level int32 `json:"level" required:"false"`
}

type readWallInput struct {
	Body WallRequest
}

// ReadWall is a POST and not a side effect of the wall's GET: a read face that
// writes cannot be cached, retried or prefetched safely.
func (h *EngagementHandler) ReadWall(ctx context.Context, in *readWallInput) (*engagement.State, error) {
	user := middleware.MustGetUser(ctx)
	kind, id := wallAnchor(in.Body.Kind, in.Body.ID)
	return h.service.ReadWall(ctx, user.ID, kind, id), nil
}

type setWallNotificationInput struct {
	Body wallNotificationRequest
}

func (h *EngagementHandler) SetWallNotification(ctx context.Context, in *setWallNotificationInput) (*engagement.State, error) {
	user := middleware.MustGetUser(ctx)
	kind, id := wallAnchor(in.Body.Kind, in.Body.ID)
	state, err := h.service.SetWallLevel(ctx, user.ID, kind, id, in.Body.Level)
	if err != nil {
		return nil, fail(ctx, err)
	}
	return state, nil
}

type unreadInput struct {
	Cursor string `query:"cursor" maxLength:"256"`
	Limit  int    `query:"limit" minimum:"1" maximum:"50"`
}

func (h *EngagementHandler) Unread(ctx context.Context, in *unreadInput) (*engagement.UnreadResult, error) {
	user := middleware.MustGetUser(ctx)
	res, err := h.service.Unread(ctx, user.ID, in.Cursor, in.Limit)
	if err != nil {
		return nil, fail(ctx, err)
	}
	return res, nil
}

func fail(ctx context.Context, err error) error {
	if appErr, ok := err.(*errors.AppError); ok {
		return appErr
	}
	return response.Upstream(ctx, err, "评论区不存在")
}

func wallAnchor(kind string, id int) (int32, string) {
	if kind == "resource" {
		return anchor.ResourceAnchor(id)
	}
	return anchor.PatchAnchor(id)
}
