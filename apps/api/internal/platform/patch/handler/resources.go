package handler

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/internal/platform/patch/dto"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/internal/platform/patch/service"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/response"
)

type getResourcesInput struct {
	httpapi.PathID
	filter.Audience
}

func (h *PatchHandler) GetResources(ctx context.Context, in *getResourcesInput) ([]model.PatchResource, error) {
	if !h.gatePatchByContentLimit(ctx, in.ID, in.Limited()) {
		return nil, errors.ErrNotFound("patch not found")
	}

	currentUID := middleware.GetUserID(ctx)
	resources, err := h.service.GetResources(ctx, in.ID, currentUID)
	if err != nil {
		return nil, errors.ErrInternal("")
	}

	return resources, nil
}

type createResourceInput struct {
	httpapi.PathID
	Body dto.PatchResourceCreateRequest
}

func (h *PatchHandler) CreateResource(ctx context.Context, in *createResourceInput) (*model.PatchResource, error) {
	if msg := validateResourceVocab(&in.Body); msg != "" {
		return nil, errors.ErrBadRequest(msg)
	}

	user := middleware.MustGetUser(ctx)
	resource := &model.PatchResource{
		GalgameID:    in.ID,
		Storage:      in.Body.Storage,
		Name:         in.Body.Name,
		ModelName:    in.Body.ModelName,
		ArtifactUUID: in.Body.ArtifactUUID,
		S3Key:        in.Body.S3Key,
		Content:      in.Body.Content,
		Size:         in.Body.Size,
		Code:         in.Body.Code,
		Password:     in.Body.Password,
		Note:         in.Body.Note,
		Type:         model.JSONArray(in.Body.Type),
		Language:     model.JSONArray(in.Body.Language),
		Platform:     model.JSONArray(in.Body.Platform),
	}

	if err := h.service.CreateResource(ctx, resource, user.ID); err != nil {
		return nil, errors.ErrBadRequest(err.Error())
	}

	h.adoptUnlessLive(ctx, in.ID)
	return resource, nil
}

type updateResourceInput struct {
	httpapi.PathID
	Body dto.PatchResourceUpdateRequest
}

func (h *PatchHandler) UpdateResource(ctx context.Context, in *updateResourceInput) (*model.PatchResource, error) {
	if msg := validateResourceVocab(&in.Body.PatchResourceCreateRequest); msg != "" {
		return nil, errors.ErrBadRequest(msg)
	}

	user := middleware.MustGetUser(ctx)
	update := &model.PatchResource{
		Storage:      in.Body.Storage,
		Name:         in.Body.Name,
		ModelName:    in.Body.ModelName,
		ArtifactUUID: in.Body.ArtifactUUID,
		S3Key:        in.Body.S3Key,
		Content:      in.Body.Content,
		Size:         in.Body.Size,
		Code:         in.Body.Code,
		Password:     in.Body.Password,
		Note:         in.Body.Note,
		Type:         model.JSONArray(in.Body.Type),
		Language:     model.JSONArray(in.Body.Language),
		Platform:     model.JSONArray(in.Body.Platform),
	}

	actorRole := 1
	// ast-grep-ignore: staff-power-through-permission -- a role label for the edit history; the power is resource.edit_any
	if middleware.IsAdmin(ctx) {
		actorRole = 3
	} else if middleware.HasRole(ctx, "moderator") {
		actorRole = 2
	}

	updated, err := h.service.UpdateResource(ctx, in.ID, user.ID, update, in.Body.Reason, actorRole, middleware.Can(ctx, perm.ResourceEditAny))
	if err != nil {
		return nil, errors.ErrBadRequest(err.Error())
	}

	return updated, nil
}

type deleteResourceInput struct {
	httpapi.PathID
	Body *httpapi.Reason
}

func (h *PatchHandler) DeleteResource(ctx context.Context, in *deleteResourceInput) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.service.DeleteResource(ctx, in.ID, user.ID, middleware.Can(ctx, perm.ResourceDeleteAny), in.Body.Text()); err != nil {
		return "", errors.ErrBadRequest(err.Error())
	}

	return "Resource deleted", nil
}

type resourceOrder struct {
	ResourceIDs []int `json:"resource_ids"`
}

type reorderResourcesRequest struct {
	ResourceIDs []int `json:"resource_ids" required:"false" nullable:"true" maxItems:"500" uniqueItems:"true"`
}

type reorderResourcesInput struct {
	httpapi.PathID
	Body reorderResourcesRequest
}

func (h *PatchHandler) ReorderResources(ctx context.Context, in *reorderResourcesInput) (*resourceOrder, error) {
	err := h.service.ReorderResources(ctx, middleware.GetUserID(ctx), in.ID, in.Body.ResourceIDs)
	if stderrors.Is(err, repository.ErrForeignResource) {
		return nil, errors.ErrBadRequest("包含不属于该游戏或已删除的资源")
	}
	if err != nil {
		slog.Error("ReorderResources failed", "patch_id", in.ID, "error", err)
		return nil, errors.ErrInternal("")
	}
	return &resourceOrder{ResourceIDs: in.Body.ResourceIDs}, nil
}

type resourceStatus struct {
	Status int `json:"status"`
}

func (h *PatchHandler) ToggleResourceDisable(ctx context.Context, in *httpapi.PathID) (*resourceStatus, error) {
	user := middleware.MustGetUser(ctx)
	status, err := h.service.ToggleResourceDisable(ctx, in.ID, user.ID, middleware.Can(ctx, perm.ResourceDisableAny))
	if err != nil {
		return nil, errors.ErrBadRequest(err.Error())
	}

	return &resourceStatus{Status: status}, nil
}

type downloadInfo struct {
	Storage     string `json:"storage"`
	Content     string `json:"content"`
	DownloadURL string `json:"download_url"`
	Code        string `json:"code"`
	Password    string `json:"password"`
}

type getResourceDownloadInfoInput struct {
	httpapi.PathID
	filter.Audience
}

func (h *PatchHandler) GetResourceDownloadInfo(ctx context.Context, in *getResourceDownloadInfoInput) (*downloadInfo, error) {
	r, gErr := h.service.GetResourceDownloadInfo(ctx, in.ID)
	if gErr != nil {
		return nil, errors.ErrNotFound("resource not found")
	}
	if !h.gatePatchByContentLimit(ctx, r.GalgameID, in.Limited()) {
		return nil, errors.ErrNotFound("resource not found")
	}
	if r.Status == 2 {
		return nil, errors.ErrNotFound("resource not found")
	}
	if r.Status != 0 {
		return nil, errors.New(40310, "该资源已被禁用，暂时无法下载", http.StatusForbidden)
	}
	if err := h.service.ResolveDownloadURL(ctx, r); err != nil {
		return nil, response.Upstream(ctx, err, "资源文件不存在或已被删除")
	}
	return &downloadInfo{Storage: r.Storage, Content: r.Content, DownloadURL: r.DownloadURL, Code: r.Code, Password: r.Password}, nil
}

func (h *PatchHandler) IncrementResourceDownload(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	if err := h.service.IncrementResourceDownload(ctx, in.ID); err != nil {
		return "", errors.ErrBadRequest(err.Error())
	}

	return "OK", nil
}

type likeState struct {
	Liked bool `json:"liked"`
}

func (h *PatchHandler) ToggleResourceLike(ctx context.Context, in *httpapi.PathID) (*likeState, error) {
	user := middleware.MustGetUser(ctx)
	liked, err := h.service.ToggleResourceLike(ctx, in.ID, user.ID)
	if stderrors.Is(err, service.ErrResourceNotFound) {
		return nil, errors.ErrNotFound("资源不存在")
	}
	if err != nil {
		slog.Error("ToggleResourceLike failed", "resourceID", in.ID, "error", err)
		return nil, errors.ErrInternal("点赞失败，请稍后重试")
	}

	return &likeState{Liked: liked}, nil
}

type favoriteState struct {
	Favorited bool `json:"favorited"`
}

func (h *PatchHandler) ToggleResourceFavorite(ctx context.Context, in *httpapi.PathID) (*favoriteState, error) {
	user := middleware.MustGetUser(ctx)
	favorited, err := h.service.ToggleResourceFavorite(ctx, in.ID, user.ID)
	if err != nil {
		slog.Error("ToggleResourceFavorite failed", "resourceID", in.ID, "error", err)
		return nil, errors.ErrInternal("收藏失败，请稍后重试")
	}

	return &favoriteState{Favorited: favorited}, nil
}

type getResourceRevisionsInput struct {
	httpapi.PathID
	dto.ResourceFileHistoryRequest
}

func (h *PatchHandler) GetResourceRevisions(ctx context.Context, in *getResourceRevisionsInput) (response.Page[model.PatchResourceRevision], error) {
	if public, pErr := h.service.ResourceIsPublic(ctx, in.ID); pErr != nil {
		return response.Page[model.PatchResourceRevision]{}, errors.ErrInternal("")
	} else if !public {
		return response.Page[model.PatchResourceRevision]{}, errors.ErrNotFound("resource not found")
	}
	items, total, gErr := h.service.GetResourceRevisions(ctx, in.ID, in.Page, in.Limit)
	if gErr != nil {
		return response.Page[model.PatchResourceRevision]{}, errors.ErrInternal("")
	}
	return response.PageOf(items, total), nil
}
