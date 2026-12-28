package browse

import (
	"context"
	"log/slog"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/platform/galgame/filter"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

// The works an entity is attached to are a card each, and a card carries the
// attachment's own facts beside the galgame's: which roles this name had here,
// who voiced this character in this release.
type entityWorkCard struct {
	enricher.GalgameCard
	RosterRole string                           `json:"roster_role,omitempty"`
	Spoiler    int                              `json:"spoiler,omitempty"`
	Voices     []galgameClient.GalgamePersonRef `json:"voices,omitempty"`
	Roles      []galgameClient.GalgameStaffRole `json:"roles,omitempty"`
}

type characterDetailResponse struct {
	*galgameClient.GalgameCharacterDetail
	Works      []entityWorkCard `json:"works"`
	NextCursor string           `json:"next_cursor,omitempty"`
}

type staffDetailResponse struct {
	*galgameClient.GalgameStaffDetail
	Works      []entityWorkCard `json:"works"`
	NextCursor string           `json:"next_cursor,omitempty"`
}

type entityWorksResponse struct {
	Works      []entityWorkCard `json:"works"`
	NextCursor string           `json:"next_cursor,omitempty"`
}

type getGalgameCharacterInput struct {
	httpapi.PathID
	filter.Audience
	filter.Tags
	Limit int `query:"limit" minimum:"0" maximum:"100"`
}

func (h *Handler) GetGalgameCharacter(ctx context.Context, in *getGalgameCharacterInput) (*characterDetailResponse, error) {
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}
	cl := in.Limited()
	detail, cerr := h.galgame.GetCharacter(ctx, in.ID, cl)
	if cerr != nil {
		return nil, catalogEntityError(ctx, cerr, "角色")
	}
	page, werr := h.galgame.CharacterWorks(ctx, in.ID, cl, "", in.Limit, exclude)
	if werr != nil {
		slog.Warn("角色登场作品加载失败", "error", werr, "character", in.ID)
		return &characterDetailResponse{GalgameCharacterDetail: detail, Works: []entityWorkCard{}}, nil
	}
	works, next := h.entityWorkCards(ctx, page)
	return &characterDetailResponse{
		GalgameCharacterDetail: detail, Works: works, NextCursor: next,
	}, nil
}

type getGalgameCharacterWorksInput struct {
	httpapi.PathID
	filter.Audience
	filter.Tags
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit" minimum:"0" maximum:"100"`
}

func (h *Handler) GetGalgameCharacterWorks(ctx context.Context, in *getGalgameCharacterWorksInput) (*entityWorksResponse, error) {
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}
	page, cerr := h.galgame.CharacterWorks(
		ctx, in.ID, in.Limited(), in.Cursor, in.Limit, exclude,
	)
	if cerr != nil {
		return nil, catalogEntityError(ctx, cerr, "角色")
	}
	works, next := h.entityWorkCards(ctx, page)
	return &entityWorksResponse{Works: works, NextCursor: next}, nil
}

type getGalgameStaffInput struct {
	httpapi.PathID
	filter.Audience
	filter.Tags
	Limit int `query:"limit" minimum:"0" maximum:"100"`
}

func (h *Handler) GetGalgameStaff(ctx context.Context, in *getGalgameStaffInput) (*staffDetailResponse, error) {
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}
	cl := in.Limited()
	detail, cerr := h.galgame.GetStaff(ctx, in.ID)
	if cerr != nil {
		return nil, catalogEntityError(ctx, cerr, "制作人员")
	}
	page, werr := h.galgame.StaffWorks(ctx, in.ID, cl, "", in.Limit, exclude)
	if werr != nil {
		slog.Warn("制作人员参与作品加载失败", "error", werr, "name", in.ID)
		return &staffDetailResponse{GalgameStaffDetail: detail, Works: []entityWorkCard{}}, nil
	}
	works, next := h.entityWorkCards(ctx, page)
	return &staffDetailResponse{
		GalgameStaffDetail: detail, Works: works, NextCursor: next,
	}, nil
}

type getGalgameStaffWorksInput struct {
	httpapi.PathID
	filter.Audience
	filter.Tags
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit" minimum:"0" maximum:"100"`
}

func (h *Handler) GetGalgameStaffWorks(ctx context.Context, in *getGalgameStaffWorksInput) (*entityWorksResponse, error) {
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}
	page, cerr := h.galgame.StaffWorks(
		ctx, in.ID, in.Limited(), in.Cursor, in.Limit, exclude,
	)
	if cerr != nil {
		return nil, catalogEntityError(ctx, cerr, "制作人员")
	}
	works, next := h.entityWorkCards(ctx, page)
	return &entityWorksResponse{Works: works, NextCursor: next}, nil
}

func (h *Handler) entityWorkCards(ctx context.Context, page *galgameClient.GalgameEntityWorkPage) ([]entityWorkCard, string) {
	out := make([]entityWorkCard, 0, len(page.Items))
	ids := make([]int, 0, len(page.Items))
	for i := range page.Items {
		ids = append(ids, page.Items[i].Galgame.ID)
	}
	local := h.localPatchMap(ctx, ids)
	for i := range page.Items {
		w := &page.Items[i]
		out = append(out, entityWorkCard{
			GalgameCard: enricher.CardFromBriefAndPatch(&w.Galgame, rowOrNil(local, w.Galgame.ID)),
			RosterRole:  w.RosterRole,
			Spoiler:     w.Spoiler,
			Voices:      w.Voices,
			Roles:       w.Roles,
		})
	}
	return out, page.NextCursor
}

func catalogEntityError(ctx context.Context, err error, subject string) error {
	if _, ok := galgameClient.MovedTarget(err); ok {
		return errors.ErrNotFound(subject + "已被合并")
	}
	return response.Upstream(ctx, err, subject+"不存在")
}

func rowOrNil(rows map[int]patchModel.Patch, id int) *patchModel.Patch {
	if p, ok := rows[id]; ok {
		return &p
	}
	return nil
}
