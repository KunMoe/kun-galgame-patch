package handler

import (
	"errors"
	"strconv"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/doc/dto"
	"kun-galgame-patch-api/internal/platform/doc/service"
	apperrors "kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/utils"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

type DocHandler struct {
	svc *service.DocService
}

func New(svc *service.DocService) *DocHandler {
	return &DocHandler{svc: svc}
}

func docID(c fiber.Ctx) (int, *apperrors.AppError) {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id < 1 {
		return 0, apperrors.ErrBadRequest("invalid doc id")
	}
	return id, nil
}

func (h *DocHandler) ListPosts(c fiber.Ctx) error {
	out, err := h.svc.List(c.Context())
	if err != nil {
		return response.Error(c, apperrors.ErrInternal(""))
	}
	return response.OK(c, out)
}

func (h *DocHandler) ListPinnedPosts(c fiber.Ctx) error {
	items, err := h.svc.ListPinned(c.Context())
	if err != nil {
		return response.Error(c, apperrors.ErrInternal(""))
	}
	return response.OK(c, items)
}

func (h *DocHandler) GetPost(c fiber.Ctx) error {
	slug := c.Query("slug")
	if slug == "" {
		return response.Error(c, apperrors.ErrBadRequest("slug 不能为空"))
	}
	out, err := h.svc.GetPost(c.Context(), slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return response.Error(c, apperrors.ErrNotFound("文档不存在"))
		}
		return response.Error(c, apperrors.ErrInternal(""))
	}
	return response.OK(c, out)
}

func (h *DocHandler) IncrementView(c fiber.Ctx) error {
	slug := c.Query("slug")
	if slug != "" {
		h.svc.IncrementViewBySlug(c.Context(), slug)
	}
	return response.OKMessage(c, "OK")
}

func (h *DocHandler) AdminListPosts(c fiber.Ctx) error {
	items, err := h.svc.ListAdmin(c.Context())
	if err != nil {
		return response.Error(c, apperrors.ErrInternal(""))
	}
	return response.OK(c, items)
}

func (h *DocHandler) AdminGetPost(c fiber.Ctx) error {
	id, appErr := docID(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	out, err := h.svc.GetForEdit(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return response.Error(c, apperrors.ErrNotFound("文档不存在"))
		}
		return response.Error(c, apperrors.ErrInternal(""))
	}
	return response.OK(c, out)
}

func (h *DocHandler) CreatePost(c fiber.Ctx) error {
	var req dto.DocCreateRequest
	if err := utils.ParseAndValidate(c, &req); err != nil {
		return response.Error(c, apperrors.ErrBadRequest(err.Error()))
	}
	user := middleware.MustGetUser(c)
	doc, err := h.svc.Create(c.Context(), user.ID, req)
	if err != nil {
		return response.Error(c, apperrors.ErrBadRequest(err.Error()))
	}
	return response.OK(c, doc)
}

func (h *DocHandler) UpdatePost(c fiber.Ctx) error {
	id, appErr := docID(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	var req dto.DocUpdateRequest
	if err := utils.ParseAndValidate(c, &req); err != nil {
		return response.Error(c, apperrors.ErrBadRequest(err.Error()))
	}
	doc, err := h.svc.Update(c.Context(), id, req)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return response.Error(c, apperrors.ErrNotFound("文档不存在"))
		}
		return response.Error(c, apperrors.ErrBadRequest(err.Error()))
	}
	return response.OK(c, doc)
}

func (h *DocHandler) DeletePost(c fiber.Ctx) error {
	id, appErr := docID(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	if err := h.svc.Delete(c.Context(), id); err != nil {
		return response.Error(c, apperrors.ErrInternal(""))
	}
	return response.OKMessage(c, "删除成功")
}
