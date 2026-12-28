package handler

import (
	"context"
	"errors"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/doc/dto"
	"kun-galgame-patch-api/internal/platform/doc/model"
	"kun-galgame-patch-api/internal/platform/doc/service"
	apperrors "kun-galgame-patch-api/pkg/errors"

	"github.com/jackc/pgx/v5"
)

type DocHandler struct {
	svc *service.DocService
}

func New(svc *service.DocService) *DocHandler {
	return &DocHandler{svc: svc}
}

func (h *DocHandler) ListPosts(ctx context.Context, _ *struct{}) (*model.PostsResponse, error) {
	out, err := h.svc.List(ctx)
	if err != nil {
		return nil, apperrors.ErrInternal("")
	}
	return out, nil
}

func (h *DocHandler) ListPinnedPosts(ctx context.Context, _ *struct{}) ([]model.CarouselItem, error) {
	items, err := h.svc.ListPinned(ctx)
	if err != nil {
		return nil, apperrors.ErrInternal("")
	}
	return items, nil
}

type getPostInput struct {
	Slug string `query:"slug"`
}

func (h *DocHandler) GetPost(ctx context.Context, in *getPostInput) (*model.PostDetail, error) {
	if in.Slug == "" {
		return nil, apperrors.ErrBadRequest("slug 不能为空")
	}
	out, err := h.svc.GetPost(ctx, in.Slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound("文档不存在")
		}
		return nil, apperrors.ErrInternal("")
	}
	return out, nil
}

type incrementViewInput struct {
	Slug string `query:"slug"`
}

func (h *DocHandler) IncrementView(ctx context.Context, in *incrementViewInput) (httpapi.Message, error) {
	if in.Slug != "" {
		h.svc.IncrementViewBySlug(ctx, in.Slug)
	}
	return "OK", nil
}

func (h *DocHandler) AdminListPosts(ctx context.Context, _ *struct{}) ([]model.AdminItem, error) {
	items, err := h.svc.ListAdmin(ctx)
	if err != nil {
		return nil, apperrors.ErrInternal("")
	}
	return items, nil
}

func (h *DocHandler) AdminGetPost(ctx context.Context, in *httpapi.PathID) (*model.AdminDetail, error) {
	out, err := h.svc.GetForEdit(ctx, in.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound("文档不存在")
		}
		return nil, apperrors.ErrInternal("")
	}
	return out, nil
}

type createPostInput struct {
	Body dto.DocCreateRequest
}

func (h *DocHandler) CreatePost(ctx context.Context, in *createPostInput) (*model.Doc, error) {
	user := middleware.MustGetUser(ctx)
	doc, err := h.svc.Create(ctx, user.ID, in.Body)
	if err != nil {
		return nil, apperrors.ErrBadRequest(err.Error())
	}
	return doc, nil
}

type updatePostInput struct {
	httpapi.PathID
	Body dto.DocUpdateRequest
}

func (h *DocHandler) UpdatePost(ctx context.Context, in *updatePostInput) (*model.Doc, error) {
	doc, err := h.svc.Update(ctx, in.ID, in.Body)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound("文档不存在")
		}
		return nil, apperrors.ErrBadRequest(err.Error())
	}
	return doc, nil
}

func (h *DocHandler) DeletePost(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	if err := h.svc.Delete(ctx, in.ID); err != nil {
		return "", apperrors.ErrInternal("")
	}
	return "删除成功", nil
}
