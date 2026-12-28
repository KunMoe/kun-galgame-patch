package envconfig

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
)

type Handler struct {
	store *Store
	users *userclient.Client
}

func NewHandler(store *Store, users *userclient.Client) *Handler {
	return &Handler{store: store, users: users}
}

type VariableName struct {
	Variable string `path:"variable" pattern:"^[A-Z][A-Z0-9_]{0,127}$"`
}

func errStoreOff() *errors.AppError {
	return errors.New(50300, "moyu-api 启动时没有 "+config.KEKEnv+", 配置中心未开启", http.StatusServiceUnavailable)
}

func (h *Handler) Get(ctx context.Context, _ *struct{}) (*Config, error) {
	snap, err := h.store.Snapshot(ctx)
	if err != nil {
		slog.Error("read config store", "error", err)
		return nil, errors.ErrInternal("")
	}
	return &snap, nil
}

type putRequest struct {
	Value      string `json:"value" minLength:"1" maxLength:"4096"`
	ChangeNote string `json:"change_note" required:"false" maxLength:"200"`
}

type putInput struct {
	Body putRequest
	VariableName
}

func (h *Handler) Put(ctx context.Context, in *putInput) (*Variable, error) {
	name := in.Variable
	if !config.Storable(name) {
		return nil, errors.ErrBadRequest("启动接线与拓扑变量留在 compose 文件里, 不能存入配置中心")
	}
	if !h.store.Enabled() {
		return nil, errStoreOff()
	}
	uid := middleware.MustGetUser(ctx).ID
	if _, err := h.store.Set(ctx, name, in.Body.Value, in.Body.ChangeNote, ActionSet, &uid); err != nil {
		slog.Error("write config store", "variable", name, "error", err)
		return nil, errors.ErrInternal("")
	}
	v, err := h.store.Variable(ctx, name)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return &v, nil
}

type deleteInput struct {
	VariableName
	Note string `query:"note" maxLength:"200"`
}

func (h *Handler) Delete(ctx context.Context, in *deleteInput) (httpapi.Message, error) {
	name := in.Variable
	if !h.store.Enabled() {
		return "", errStoreOff()
	}
	uid := middleware.MustGetUser(ctx).ID
	deleted, err := h.store.Delete(ctx, name, in.Note, &uid)
	if err != nil {
		slog.Error("delete from config store", "variable", name, "error", err)
		return "", errors.ErrInternal("")
	}
	if !deleted {
		return "", errors.ErrNotFound("配置中心没有这个变量的存储值")
	}
	return "已删除存储值", nil
}

type changesRequest struct {
	Page  int `query:"page" required:"true" minimum:"1" maximum:"1000000"`
	Limit int `query:"limit" required:"true" minimum:"1" maximum:"100"`
}

type Change struct {
	ID          int64                 `json:"id"`
	Variable    string                `json:"variable"`
	ChangeKind  string                `json:"change_kind"`
	ShownBefore string                `json:"shown_before"`
	ShownAfter  string                `json:"shown_after"`
	ChangeNote  string                `json:"change_note"`
	ChangedBy   *patchModel.PatchUser `json:"changed_by"`
	CreatedAt   time.Time             `json:"created_at"`
}

func (h *Handler) Changes(ctx context.Context, in *changesRequest) (response.Page[Change], error) {
	rows, total, err := h.store.Changes(ctx, (in.Page-1)*in.Limit, in.Limit)
	if err != nil {
		slog.Error("list config store changes", "error", err)
		return response.Page[Change]{}, errors.ErrInternal("")
	}
	ids := make([]int, 0, len(rows))
	for _, r := range rows {
		if r.UserID != nil {
			ids = append(ids, *r.UserID)
		}
	}
	briefs := userclient.BriefMapByInt(ctx, h.users, ids)
	items := make([]Change, 0, len(rows))
	for _, r := range rows {
		change := Change{
			ID: r.ID, Variable: r.Key, ChangeKind: r.Action, ShownBefore: r.OldShown,
			ShownAfter: r.NewShown, ChangeNote: r.Note, CreatedAt: r.Created,
		}
		if r.UserID != nil {
			change.ChangedBy = patchModel.NewPatchUser(briefs[*r.UserID])
			if change.ChangedBy == nil {
				change.ChangedBy = &patchModel.PatchUser{ID: *r.UserID}
			}
		}
		items = append(items, change)
	}
	return response.PageOf(items, total), nil
}
