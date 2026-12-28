package handler

import (
	"context"
	"strings"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/internal/platform/patch/service"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
)

const (
	folderNameMax        = 60
	folderDescriptionMax = 500
)

type folderWriteRequest struct {
	Name        *string `json:"name" required:"false"`
	Description *string `json:"description" required:"false"`
	Visibility  *string `json:"visibility" required:"false"`
	SubmitKey   string  `json:"submit_key" required:"false"`
}

type setFoldersRequest struct {
	FolderIDs []int64 `json:"folder_ids" required:"false" nullable:"true"`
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

type folderList struct {
	Folders []service.FolderView `json:"folders"`
}

func (h *PatchHandler) MyFolders(ctx context.Context, in *filter.Audience) (*folderList, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	folders, err := h.service.MyFolders(ctx, middleware.MustGetUser(ctx).ID, token, in.Limited())
	if err != nil {
		return nil, catalogErr(ctx, err, "收藏夹不存在或未公开")
	}
	return &folderList{Folders: folders}, nil
}

type userFoldersInput struct {
	httpapi.PathID
	filter.Audience
}

func (h *PatchHandler) UserFolders(ctx context.Context, in *userFoldersInput) (*folderList, error) {
	// Somebody else's shelf shows only what they published. Their own shelf is
	// MyFolders, which is the only face that knows about private folders.
	cl := in.Limited()
	if user := middleware.GetUser(ctx); user != nil && user.ID == in.ID {
		if token := middleware.GetAccessToken(ctx); token != "" {
			folders, mErr := h.service.MyFolders(ctx, in.ID, token, cl)
			if mErr != nil {
				return nil, catalogErr(ctx, mErr, "收藏夹不存在或未公开")
			}
			return &folderList{Folders: folders}, nil
		}
	}
	folders, pErr := h.service.PublicFolders(ctx, in.ID, cl)
	if pErr != nil {
		return nil, catalogErr(ctx, pErr, "收藏夹不存在或未公开")
	}
	return &folderList{Folders: folders}, nil
}

type createFolderInput struct {
	Body folderWriteRequest
}

func (h *PatchHandler) CreateFolder(ctx context.Context, in *createFolderInput) (*service.FolderView, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	if vErr := validFolderWrite(in.Body, true); vErr != nil {
		return nil, vErr
	}
	visibility := catalogv2.FolderVisibilityPublic
	if in.Body.Visibility != nil {
		visibility = *in.Body.Visibility
	}
	description := ""
	if in.Body.Description != nil {
		description = *in.Body.Description
	}
	userID := middleware.MustGetUser(ctx).ID
	folder, err := h.service.CreateFolder(ctx, userID, token,
		pressKey(userID, "catalog.folder", in.Body.SubmitKey), *in.Body.Name, description, visibility)
	if err != nil {
		return nil, catalogErr(ctx, err, "无法创建收藏夹")
	}
	return folder, nil
}

type updateFolderInput struct {
	httpapi.PathID64
	Body folderWriteRequest
}

func (h *PatchHandler) UpdateFolder(ctx context.Context, in *updateFolderInput) (*service.FolderView, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	if vErr := validFolderWrite(in.Body, false); vErr != nil {
		return nil, vErr
	}
	if in.Body.Name == nil && in.Body.Description == nil && in.Body.Visibility == nil {
		return nil, errors.ErrBadRequest("没有要修改的内容")
	}
	folder, err := h.service.UpdateFolder(ctx, middleware.MustGetUser(ctx).ID, token, in.ID, catalogv2.FolderWrite{
		Name: in.Body.Name, Description: in.Body.Description, Visibility: in.Body.Visibility,
	})
	if err != nil {
		return nil, catalogErr(ctx, err, "无法更新该收藏夹，请刷新后重试")
	}
	return folder, nil
}

type deleted struct {
	Deleted bool `json:"deleted"`
}

func (h *PatchHandler) DeleteFolder(ctx context.Context, in *httpapi.PathID64) (*deleted, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	if err := h.service.DeleteFolder(ctx, middleware.MustGetUser(ctx).ID, token, in.ID); err != nil {
		return nil, catalogErr(ctx, err, "无法删除该收藏夹")
	}
	return &deleted{Deleted: true}, nil
}

type folderPage struct {
	Folder  *service.FolderView    `json:"folder"`
	Patches []enricher.GalgameCard `json:"patches"`
	Total   int                    `json:"total"`
}

type folderDetailInput struct {
	httpapi.PathID64
	filter.Audience
	Page  int `query:"page" default:"1" minimum:"1" maximum:"1000000"`
	Limit int `query:"limit" default:"24" minimum:"1" maximum:"24"`
}

func (h *PatchHandler) FolderDetail(ctx context.Context, in *folderDetailInput) (*folderPage, error) {
	token := middleware.GetAccessToken(ctx)
	// The public lane first, off the application key: it answers every public
	// folder, the reader's own included. Owner's lane first spent one of the
	// reader's catalog calls on a 404 for every folder of somebody else's they
	// opened. Only the reader's own private folder needs their token, and the
	// owner's lane 404s just the same for anybody else's, so nothing leaks.
	folder, patches, total, err := h.service.FolderPatches(ctx, "", in.ID, false, in.Page, in.Limit)
	if token != "" && catalogv2.IsNotFound(err) {
		folder, patches, total, err = h.service.FolderPatches(ctx, token, in.ID, true, in.Page, in.Limit)
	}
	if err != nil {
		return nil, catalogErr(ctx, err, "收藏夹不存在或未公开")
	}
	// The rows have to leave here as cards. Sent raw they carry no name, no
	// cover and no count, and the shelf drew ten framed placeholders reading
	// 暂无补丁 that still linked to the right game — the card reads count.resource,
	// which a bare patch row does not have at all.
	cards := enricher.EnrichPatchCards(ctx, h.galgame, h.users, patches,
		in.Limited())
	return &folderPage{Folder: folder, Patches: cards, Total: total}, nil
}

type folderPicker struct {
	Folders []service.FolderMembership `json:"folders"`
}

func (h *PatchHandler) FoldersForPatch(ctx context.Context, in *httpapi.PathID) (*folderPicker, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	folders, fErr := h.service.FoldersForPatch(ctx, token, in.ID, middleware.MustGetUser(ctx).ID)
	if fErr != nil {
		return nil, catalogErr(ctx, fErr, "收藏夹不存在或已被删除，请刷新后重试")
	}
	return &folderPicker{Folders: folders}, nil
}

type setPatchFoldersInput struct {
	httpapi.PathID
	Body setFoldersRequest
}

func (h *PatchHandler) SetPatchFolders(ctx context.Context, in *setPatchFoldersInput) (*favoriteState, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	if len(in.Body.FolderIDs) > catalogv2.FoldersPerUserMax {
		return nil, errors.ErrBadRequest("收藏夹数量超出上限")
	}
	if sErr := h.service.SetPatchFolders(ctx, token, in.ID, middleware.MustGetUser(ctx).ID, in.Body.FolderIDs); sErr != nil {
		return nil, catalogErr(ctx, sErr, "无法更新收藏，请刷新后重试")
	}
	return &favoriteState{Favorited: len(in.Body.FolderIDs) > 0}, nil
}
