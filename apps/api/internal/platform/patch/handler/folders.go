package handler

import (
	"strconv"
	"strings"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/utils"

	"github.com/gofiber/fiber/v3"
)

const (
	folderNameMax        = 60
	folderDescriptionMax = 500
	// The same page a shelf of galgame cards is drawn at everywhere else.
	folderPageSize = 24
)

type folderWriteRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Visibility  *string `json:"visibility"`
	SubmitKey   string  `json:"submit_key"`
}

type setFoldersRequest struct {
	FolderIDs []int64 `json:"folder_ids"`
}

func folderIDParam(c fiber.Ctx) (int64, *errors.AppError) {
	id, err := strconv.ParseInt(c.Params("folderId"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.ErrBadRequest("无效的收藏夹 ID")
	}
	return id, nil
}

func validFolderWrite(in folderWriteRequest, nameRequired bool) *errors.AppError {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return errors.ErrValidation("收藏夹名称不能为空")
		}
		if len([]rune(name)) > folderNameMax {
			return errors.ErrValidation("收藏夹名称过长")
		}
		*in.Name = name
	} else if nameRequired {
		return errors.ErrValidation("收藏夹名称不能为空")
	}
	if in.Description != nil && len([]rune(*in.Description)) > folderDescriptionMax {
		return errors.ErrValidation("收藏夹简介过长")
	}
	if in.Visibility != nil &&
		*in.Visibility != catalogv2.FolderVisibilityPublic &&
		*in.Visibility != catalogv2.FolderVisibilityPrivate {
		return errors.ErrValidation("未知的可见性")
	}
	return nil
}

func (h *PatchHandler) MyFolders(c fiber.Ctx) error {
	token, appErr := catalogUserToken(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	folders, err := h.service.MyFolders(c.Context(), middleware.MustGetUser(c).ID, token, utils.ContentLimitForListBrowse(c))
	if err != nil {
		return catalogErr(c, err, "收藏夹不存在或未公开")
	}
	return response.OK(c, fiber.Map{"folders": folders})
}

func (h *PatchHandler) UserFolders(c fiber.Ctx) error {
	ownerID, err := getIDParam(c, "id")
	if err != nil {
		return response.Error(c, err.(*errors.AppError))
	}
	// Somebody else's shelf shows only what they published. Their own shelf is
	// MyFolders, which is the only face that knows about private folders.
	cl := utils.ContentLimitForListBrowse(c)
	if user := middleware.GetUser(c); user != nil && user.ID == ownerID {
		if token := middleware.GetAccessToken(c); token != "" {
			folders, mErr := h.service.MyFolders(c.Context(), ownerID, token, cl)
			if mErr != nil {
				return catalogErr(c, mErr, "收藏夹不存在或未公开")
			}
			return response.OK(c, fiber.Map{"folders": folders})
		}
	}
	folders, pErr := h.service.PublicFolders(c.Context(), ownerID, cl)
	if pErr != nil {
		return catalogErr(c, pErr, "收藏夹不存在或未公开")
	}
	return response.OK(c, fiber.Map{"folders": folders})
}

func (h *PatchHandler) CreateFolder(c fiber.Ctx) error {
	token, appErr := catalogUserToken(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	var req folderWriteRequest
	if err := c.Bind().JSON(&req); err != nil {
		return response.Error(c, errors.ErrBadRequest("请求参数错误"))
	}
	if vErr := validFolderWrite(req, true); vErr != nil {
		return response.Error(c, vErr)
	}
	visibility := catalogv2.FolderVisibilityPublic
	if req.Visibility != nil {
		visibility = *req.Visibility
	}
	description := ""
	if req.Description != nil {
		description = *req.Description
	}
	userID := middleware.MustGetUser(c).ID
	folder, err := h.service.CreateFolder(c.Context(), userID, token,
		pressKey(userID, "catalog.folder", req.SubmitKey), *req.Name, description, visibility)
	if err != nil {
		return catalogErr(c, err, "无法创建收藏夹")
	}
	return response.OK(c, folder)
}

func (h *PatchHandler) UpdateFolder(c fiber.Ctx) error {
	token, appErr := catalogUserToken(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	folderID, idErr := folderIDParam(c)
	if idErr != nil {
		return response.Error(c, idErr)
	}
	var req folderWriteRequest
	if err := c.Bind().JSON(&req); err != nil {
		return response.Error(c, errors.ErrBadRequest("请求参数错误"))
	}
	if vErr := validFolderWrite(req, false); vErr != nil {
		return response.Error(c, vErr)
	}
	if req.Name == nil && req.Description == nil && req.Visibility == nil {
		return response.Error(c, errors.ErrBadRequest("没有要修改的内容"))
	}
	folder, err := h.service.UpdateFolder(c.Context(), middleware.MustGetUser(c).ID, token, folderID, catalogv2.FolderWrite{
		Name: req.Name, Description: req.Description, Visibility: req.Visibility,
	})
	if err != nil {
		return catalogErr(c, err, "无法更新该收藏夹，请刷新后重试")
	}
	return response.OK(c, folder)
}

func (h *PatchHandler) DeleteFolder(c fiber.Ctx) error {
	token, appErr := catalogUserToken(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	folderID, idErr := folderIDParam(c)
	if idErr != nil {
		return response.Error(c, idErr)
	}
	if err := h.service.DeleteFolder(c.Context(), middleware.MustGetUser(c).ID, token, folderID); err != nil {
		return catalogErr(c, err, "无法删除该收藏夹")
	}
	return response.OK(c, fiber.Map{"deleted": true})
}

func (h *PatchHandler) FolderDetail(c fiber.Ctx) error {
	folderID, idErr := folderIDParam(c)
	if idErr != nil {
		return response.Error(c, idErr)
	}
	token := middleware.GetAccessToken(c)
	page := max(fiber.Query(c, "page", 1), 1)
	limit := min(max(fiber.Query(c, "limit", folderPageSize), 1), folderPageSize)
	// The public lane first, off the application key: it answers every public
	// folder, the reader's own included. Owner's lane first spent one of the
	// reader's catalog calls on a 404 for every folder of somebody else's they
	// opened. Only the reader's own private folder needs their token, and the
	// owner's lane 404s just the same for anybody else's, so nothing leaks.
	folder, patches, total, err := h.service.FolderPatches(c.Context(), "", folderID, false, page, limit)
	if token != "" && catalogv2.IsNotFound(err) {
		folder, patches, total, err = h.service.FolderPatches(c.Context(), token, folderID, true, page, limit)
	}
	if err != nil {
		return catalogErr(c, err, "收藏夹不存在或未公开")
	}
	// The rows have to leave here as cards. Sent raw they carry no name, no
	// cover and no count, and the shelf drew ten framed placeholders reading
	// 暂无补丁 that still linked to the right game — the card reads count.resource,
	// which a bare patch row does not have at all.
	cards := enricher.EnrichPatchCards(c.Context(), h.galgame, h.users, patches,
		utils.ContentLimitForListBrowse(c))
	return response.OK(c, fiber.Map{"folder": folder, "patches": cards, "total": total})
}

func (h *PatchHandler) FoldersForPatch(c fiber.Ctx) error {
	token, appErr := catalogUserToken(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	id, err := getIDParam(c, "id")
	if err != nil {
		return response.Error(c, err.(*errors.AppError))
	}
	folders, fErr := h.service.FoldersForPatch(c.Context(), token, id, middleware.MustGetUser(c).ID)
	if fErr != nil {
		return catalogErr(c, fErr, "收藏夹不存在或已被删除，请刷新后重试")
	}
	return response.OK(c, fiber.Map{"folders": folders})
}

func (h *PatchHandler) SetPatchFolders(c fiber.Ctx) error {
	token, appErr := catalogUserToken(c)
	if appErr != nil {
		return response.Error(c, appErr)
	}
	id, err := getIDParam(c, "id")
	if err != nil {
		return response.Error(c, err.(*errors.AppError))
	}
	var req setFoldersRequest
	if bErr := c.Bind().JSON(&req); bErr != nil {
		return response.Error(c, errors.ErrBadRequest("请求参数错误"))
	}
	if len(req.FolderIDs) > catalogv2.FoldersPerUserMax {
		return response.Error(c, errors.ErrBadRequest("收藏夹数量超出上限"))
	}
	if sErr := h.service.SetPatchFolders(c.Context(), token, id, middleware.MustGetUser(c).ID, req.FolderIDs); sErr != nil {
		return catalogErr(c, sErr, "无法更新收藏，请刷新后重试")
	}
	return response.OK(c, fiber.Map{"favorited": len(req.FolderIDs) > 0})
}
