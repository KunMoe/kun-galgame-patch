package handler

import (
	"context"
	stderrors "errors"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/user/dto"
	"kun-galgame-patch-api/internal/platform/user/model"
	"kun-galgame-patch-api/internal/platform/user/service"
	"kun-galgame-patch-api/pkg/communityclient"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/moemoepoint"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
)

type UserHandler struct {
	service *service.UserService
	galgame *galgameClient.Client
	users   *userclient.Client
}

func New(svc *service.UserService, galgame *galgameClient.Client, users *userclient.Client) *UserHandler {
	return &UserHandler{service: svc, galgame: galgame, users: users}
}

type getUserInfoInput struct {
	httpapi.PathID
	filter.Audience
}

func (h *UserHandler) GetUserInfo(ctx context.Context, in *getUserInfoInput) (*dto.UserInfoResponse, error) {
	currentUID := middleware.GetUserID(ctx)
	info, err := h.service.GetUserInfo(ctx, in.ID, currentUID,
		middleware.GetAccessToken(ctx), in.Limited())
	if err != nil {
		return nil, httpapi.Refused(err, errors.ErrNotFound)
	}

	return info, nil
}

func (h *UserHandler) GetUserFloating(ctx context.Context, in *httpapi.PathID) (*dto.UserInfoResponse, error) {
	info, err := h.service.GetUserFloating(ctx, in.ID)
	if err != nil {
		return nil, httpapi.Refused(err, errors.ErrNotFound)
	}

	return info, nil
}

type getUserPatchesInput struct {
	httpapi.PathID
	dto.GetUserProfileRequest
	filter.Audience
	filter.Empties
}

func (h *UserHandler) GetUserPatches(ctx context.Context, in *getUserPatchesInput) (response.Page[enricher.GalgameCard], error) {
	cl := in.Limited()
	patches, total, err := h.service.GetUserPatches(ctx, in.ID, in.Page, in.Limit, in.IncludeEmpty, cl)
	if err != nil {
		return response.Page[enricher.GalgameCard]{}, errors.ErrInternal("")
	}
	return response.PageOf(enricher.EnrichPatchCards(ctx, h.galgame, h.users, patches, cl), total), nil
}

type getUserResourcesInput struct {
	httpapi.PathID
	dto.GetUserProfileRequest
	filter.Audience
}

func (h *UserHandler) GetUserResources(ctx context.Context, in *getUserResourcesInput) (response.Page[patchModel.PatchResource], error) {
	data, total, err := h.service.GetUserResources(ctx, in.ID, in.Page, in.Limit)
	if err != nil {
		return response.Page[patchModel.PatchResource]{}, errors.ErrInternal("")
	}
	data = enricher.FilterByGalgameContentLimit(ctx, h.galgame, data, func(r patchModel.PatchResource) int { return r.GalgameID }, in.Limited())
	patchModel.StripResourceSecrets(data)
	return response.PageOf(data, total), nil
}

type getUserFavoritesInput struct {
	httpapi.PathID
	dto.GetUserProfileRequest
	filter.Audience
}

func (h *UserHandler) GetUserFavorites(ctx context.Context, in *getUserFavoritesInput) (response.Page[enricher.GalgameCard], error) {
	cl := in.Limited()
	viewer := middleware.GetUser(ctx)
	isOwner := viewer != nil && viewer.ID == in.ID
	patches, total, err := h.service.GetUserFavorites(ctx, in.ID,
		middleware.GetAccessToken(ctx), isOwner, in.Page, in.Limit, true, cl)
	if err != nil {
		return response.Page[enricher.GalgameCard]{}, errors.ErrInternal("")
	}
	return response.PageOf(enricher.EnrichPatchCards(ctx, h.galgame, h.users, patches, cl), total), nil
}

type getUserContributionsInput struct {
	httpapi.PathID
	dto.GetUserProfileRequest
	filter.Audience
	filter.Empties
}

func (h *UserHandler) GetUserContributions(ctx context.Context, in *getUserContributionsInput) (response.Page[enricher.GalgameCard], error) {
	cl := in.Limited()
	patches, total, err := h.service.GetUserContributions(ctx, in.ID, in.Page, in.Limit, in.IncludeEmpty, cl)
	if err != nil {
		return response.Page[enricher.GalgameCard]{}, errors.ErrInternal("")
	}
	return response.PageOf(enricher.EnrichPatchCards(ctx, h.galgame, h.users, patches, cl), total), nil
}

func followErr(ctx context.Context, err error) error {
	if stderrors.Is(err, service.ErrFollowSelf) || stderrors.Is(err, service.ErrUserMissing) {
		return errors.ErrBadRequest(err.Error())
	}
	msg := ""
	if communityclient.RefusalOf(err) == communityclient.RefusalFollowingLimit {
		msg = "关注人数已达上限（5000）"
	}
	return response.Upstream(ctx, err, msg)
}

func (h *UserHandler) Follow(ctx context.Context, in *httpapi.PathID) (*dto.FollowNotifyResponse, error) {
	user := middleware.MustGetUser(ctx)
	notify, err := h.service.Follow(ctx, user.ID, in.ID)
	if err != nil {
		return nil, followErr(ctx, err)
	}

	return &dto.FollowNotifyResponse{Notify: notify}, nil
}

type setFollowNotifyInput struct {
	httpapi.PathID
	Body dto.FollowNotifyRequest
}

func (h *UserHandler) SetFollowNotify(ctx context.Context, in *setFollowNotifyInput) (*dto.FollowNotifyResponse, error) {
	user := middleware.MustGetUser(ctx)
	notify, err := h.service.SetFollowNotify(ctx, user.ID, in.ID, in.Body.Notify)
	if stderrors.Is(err, service.ErrNotifyInvalid) {
		return nil, errors.ErrBadRequest(err.Error())
	}
	if err != nil {
		return nil, response.Upstream(ctx, err, "您还没有关注该用户")
	}
	return &dto.FollowNotifyResponse{Notify: notify}, nil
}

func (h *UserHandler) Unfollow(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.service.Unfollow(ctx, user.ID, in.ID); err != nil {
		return "", followErr(ctx, err)
	}

	return "Unfollowed", nil
}

type getFollowersInput struct {
	httpapi.PathID
	dto.GetFollowListRequest
}

func (h *UserHandler) GetFollowers(ctx context.Context, in *getFollowersInput) (*dto.FollowListResponse, error) {
	page, err := h.service.GetFollowers(ctx, in.ID, middleware.GetUserID(ctx), in.Cursor, in.Limit)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return page, nil
}

type getFollowingInput struct {
	httpapi.PathID
	dto.GetFollowListRequest
}

func (h *UserHandler) GetFollowing(ctx context.Context, in *getFollowingInput) (*dto.FollowListResponse, error) {
	page, err := h.service.GetFollowing(ctx, in.ID, middleware.GetUserID(ctx), in.Cursor, in.Limit)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return page, nil
}

type checkedIn struct {
	Moemoepoint int `json:"moemoepoint"`
}

func (h *UserHandler) CheckIn(ctx context.Context, _ *struct{}) (*checkedIn, error) {
	user := middleware.MustGetUser(ctx)
	points, err := h.service.CheckIn(ctx, user.ID)
	if err != nil {
		return nil, httpapi.Refused(err, errors.ErrBadRequest)
	}

	return &checkedIn{Moemoepoint: points}, nil
}

type moemoepointLog struct {
	Items   []moemoepoint.LogEntry `json:"items"`
	HasMore bool                   `json:"has_more"`
}

type getMoemoepointLogInput struct {
	Limit    int    `query:"limit" default:"20" minimum:"1" maximum:"50"`
	BeforeID int64  `query:"before_id" minimum:"0"`
	Reason   string `query:"reason"`
}

func (h *UserHandler) GetMoemoepointLog(ctx context.Context, in *getMoemoepointLogInput) (*moemoepointLog, error) {
	user := middleware.MustGetUser(ctx)

	items, hasMore, err := h.service.GetMoemoepointLog(ctx, user.ID, in.Limit, in.BeforeID, in.Reason)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return &moemoepointLog{Items: items, HasMore: hasMore}, nil
}

func (h *UserHandler) SearchUsers(ctx context.Context, in *dto.SearchUserRequest) ([]model.UserBasic, error) {
	users, err := h.service.SearchUsers(ctx, in.Query, 50)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}

	return users, nil
}
