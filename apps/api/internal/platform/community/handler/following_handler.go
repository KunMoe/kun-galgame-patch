package handler

import (
	"context"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/community/following"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/pkg/communityclient"
	"kun-galgame-patch-api/pkg/response"
)

type FollowingHandler struct {
	service *following.Service
}

func NewFollowingHandler(service *following.Service) *FollowingHandler {
	return &FollowingHandler{service: service}
}

type FeedPageQuery struct {
	Cursor string `query:"cursor" maxLength:"512"`
	Limit  int    `query:"limit" minimum:"1" maximum:"50"`
}

type seenRequest struct {
	At *time.Time `json:"at" required:"false"`
}

type activitySettingRequest struct {
	Hidden *bool `json:"hidden" nullable:"false"`
}

type groupsInput struct {
	FeedPageQuery
	filter.Audience
}

func (h *FollowingHandler) Groups(ctx context.Context, in *groupsInput) (*following.Page, error) {
	user := middleware.MustGetUser(ctx)
	page, err := h.service.Groups(ctx, user.ID, in.Cursor, in.Limit, following.FeedLimit(in.ContentLimit))
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return page, nil
}

type groupItemsInput struct {
	FeedPageQuery
	filter.Audience
	httpapi.PathID64
}

func (h *FollowingHandler) GroupItems(ctx context.Context, in *groupItemsInput) (*following.ItemPage, error) {
	user := middleware.MustGetUser(ctx)
	page, err := h.service.GroupItems(ctx, user.ID, in.ID, in.Cursor, in.Limit, following.FeedLimit(in.ContentLimit))
	if err != nil {
		return nil, response.Upstream(ctx, err, "这组动态已不存在")
	}
	return page, nil
}

func (h *FollowingHandler) ActivitySetting(ctx context.Context, _ *struct{}) (*communityclient.ActivitySetting, error) {
	user := middleware.MustGetUser(ctx)
	setting, err := h.service.ActivitySetting(ctx, user.ID)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return setting, nil
}

type setActivitySettingInput struct {
	Body activitySettingRequest
}

func (h *FollowingHandler) SetActivitySetting(ctx context.Context, in *setActivitySettingInput) (*communityclient.ActivitySetting, error) {
	user := middleware.MustGetUser(ctx)
	setting, err := h.service.SetActivityHidden(ctx, user.ID, *in.Body.Hidden)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return setting, nil
}

type unseenCount struct {
	UnseenCount int `json:"unseen_count"`
}

func (h *FollowingHandler) Unseen(ctx context.Context, in *filter.Audience) (*unseenCount, error) {
	user := middleware.MustGetUser(ctx)
	n, err := h.service.Unseen(ctx, user.ID, following.FeedLimit(in.ContentLimit))
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return &unseenCount{UnseenCount: n}, nil
}

type seenAt struct {
	SeenAt time.Time `json:"seen_at"`
}

type markSeenInput struct {
	Body *seenRequest
}

func (h *FollowingHandler) MarkSeen(ctx context.Context, in *markSeenInput) (*seenAt, error) {
	var at *time.Time
	if in.Body != nil {
		at = in.Body.At
	}
	user := middleware.MustGetUser(ctx)
	seen, err := h.service.MarkSeen(ctx, user.ID, at)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return &seenAt{SeenAt: seen}, nil
}
