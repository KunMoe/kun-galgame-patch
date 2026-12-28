package permission

import (
	"context"
	stderrors "errors"
	"log/slog"
	"strings"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/response"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func caller(ctx context.Context) Caller {
	return Caller{ID: middleware.GetUserID(ctx), Roles: middleware.EffectiveRoles(ctx)}
}

func fail(ctx context.Context, op string, err error) error {
	var ve *ValidationError
	switch {
	case stderrors.As(err, &ve):
		return errors.ErrValidation(ve.Error())
	case stderrors.Is(err, ErrUserNotFound):
		return errors.ErrNotFound("用户不存在")
	case stderrors.Is(err, ErrStale):
		return errors.ErrConflict("权限已被其他管理员修改，请刷新后重新调整")
	}
	slog.Error("permission: "+op+" failed", "error", err)
	return errors.ErrInternal("")
}

type granted struct {
	Permissions []perm.Permission `json:"permissions"`
}

func (h *Handler) Mine(ctx context.Context, _ *struct{}) (*granted, error) {
	return &granted{Permissions: middleware.Permissions(ctx)}, nil
}

func (h *Handler) GetMatrix(ctx context.Context, _ *struct{}) (Matrix, error) {
	m, err := h.svc.Matrix(ctx, caller(ctx))
	if err != nil {
		return Matrix{}, fail(ctx, "matrix", err)
	}
	return m, nil
}

type updateRolesRequest struct {
	Version int          `json:"version" required:"false" minimum:"0"`
	Reason  string       `json:"reason" required:"false" maxLength:"200"`
	Changes []RoleChange `json:"changes" minItems:"1" maxItems:"4"`
}

type updateRolesInput struct {
	Body updateRolesRequest
}

func (h *Handler) UpdateRoles(ctx context.Context, in *updateRolesInput) (Matrix, error) {
	m, err := h.svc.ApplyRoles(ctx, caller(ctx), in.Body.Version, strings.TrimSpace(in.Body.Reason), in.Body.Changes)
	if err != nil {
		return Matrix{}, fail(ctx, "apply roles", err)
	}
	return m, nil
}

func (h *Handler) GetUser(ctx context.Context, in *httpapi.PathID) (UserView, error) {
	v, err := h.svc.User(ctx, caller(ctx), in.ID)
	if err != nil {
		return UserView{}, fail(ctx, "get user", err)
	}
	return v, nil
}

type replaceUserRequest struct {
	Version   int             `json:"version" required:"false" minimum:"0"`
	Reason    string          `json:"reason" required:"false" maxLength:"200"`
	Overrides []perm.Override `json:"overrides" required:"false" nullable:"true" maxItems:"64"`
}

type replaceUserInput struct {
	httpapi.PathID
	Body replaceUserRequest
}

func (h *Handler) ReplaceUser(ctx context.Context, in *replaceUserInput) (UserView, error) {
	v, err := h.svc.ReplaceUser(ctx, caller(ctx), in.ID, in.Body.Version, strings.TrimSpace(in.Body.Reason), in.Body.Overrides)
	if err != nil {
		return UserView{}, fail(ctx, "replace user", err)
	}
	return v, nil
}

func (h *Handler) GetOverridden(ctx context.Context, _ *struct{}) ([]OverriddenUser, error) {
	items, err := h.svc.Overridden(ctx)
	if err != nil {
		return nil, fail(ctx, "overridden", err)
	}
	return items, nil
}

type getChangesInput struct {
	Page   int    `query:"page" required:"true" minimum:"1" maximum:"1000000"`
	Limit  int    `query:"limit" required:"true" minimum:"1" maximum:"50"`
	Role   string `query:"role" maxLength:"16"`
	UserID int    `query:"user_id" minimum:"0"`
}

func (h *Handler) GetChanges(ctx context.Context, in *getChangesInput) (response.Page[ChangeView], error) {
	items, total, err := h.svc.Changes(ctx, ChangeFilter{Role: in.Role, UserID: in.UserID}, in.Page, in.Limit)
	if err != nil {
		return response.Page[ChangeView]{}, fail(ctx, "changes", err)
	}
	return response.PageOf(items, total), nil
}
