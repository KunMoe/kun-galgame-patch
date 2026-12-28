package rating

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

type LibraryHandler struct {
	library *Library
}

func NewLibraryHandler(library *Library) *LibraryHandler {
	return &LibraryHandler{library: library}
}

type LibraryFilter struct {
	State  string `query:"state" enum:"wish,doing,done,on_hold,dropped"`
	Cursor string `query:"cursor" maxLength:"512"`
}

type privacyBody struct {
	PlayRecords string `json:"play_records" enum:"public,private"`
}

func privacyOf(private bool) *privacyBody {
	if private {
		return &privacyBody{PlayRecords: "private"}
	}
	return &privacyBody{PlayRecords: "public"}
}

type readLibraryInput struct {
	httpapi.PathID
	LibraryFilter
	filter.Audience
}

func (h *LibraryHandler) Get(ctx context.Context, in *readLibraryInput) (*LibraryPage, error) {
	page, err := h.library.Page(ctx, LibraryQuery{
		UserID:       in.ID,
		ViewerID:     middleware.GetUserID(ctx),
		AccessToken:  middleware.GetAccessToken(ctx),
		State:        in.State,
		Cursor:       in.Cursor,
		ContentLimit: in.Limited(),
	})
	if err != nil {
		return nil, libraryFail(ctx, err)
	}
	return page, nil
}

func (h *LibraryHandler) GetPrivacy(ctx context.Context, _ *struct{}) (*privacyBody, error) {
	private, err := h.library.Private(ctx, middleware.GetAccessToken(ctx))
	if err != nil {
		return nil, libraryFail(ctx, err)
	}
	return privacyOf(private), nil
}

type setPrivacyInput struct {
	Body privacyBody
}

func (h *LibraryHandler) SetPrivacy(ctx context.Context, in *setPrivacyInput) (*privacyBody, error) {
	private, err := h.library.SetPrivate(ctx, middleware.GetAccessToken(ctx), in.Body.PlayRecords == "private")
	if err != nil {
		return nil, libraryFail(ctx, err)
	}
	return privacyOf(private), nil
}

func libraryFail(ctx context.Context, err error) error {
	switch {
	case stderrors.Is(err, catalogv2.ErrNoAccessToken):
		return errors.ErrUnauthorized()
	case catalogv2.ReauthRequired(err):
		return errors.ErrCatalogReauthRequired("鲲 Galgame 论坛数据拒绝了当前登录凭证，请退出登录后重新登录一次")
	}
	return response.Upstream(ctx, err, "")
}
