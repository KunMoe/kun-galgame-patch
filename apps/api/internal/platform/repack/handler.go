package repack

import (
	"context"
	"errors"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/upload"
	apperrors "kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

type Handler struct {
	svc       *Service
	botUserID int
}

func NewHandler(svc *Service, botUserID int) *Handler {
	return &Handler{svc: svc, botUserID: botUserID}
}

type attachInput struct {
	httpapi.PathID
	Body AttachRequest
}

func (h *Handler) Attach(ctx context.Context, in *attachInput) (*model.PatchResourceRepack, error) {
	out, err := h.svc.Attach(ctx, in.ID, h.botUserID, in.Body)
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, ErrResourceNotFound):
		return nil, apperrors.ErrNotFound(err.Error())
	case errors.Is(err, ErrSourceChanged):
		return nil, apperrors.ErrConflict(err.Error())
	case errors.Is(err, ErrArtifactUnusable):
		return nil, apperrors.ErrValidation(err.Error())
	case errors.Is(err, upload.ErrNotUploadOwner):
		return nil, apperrors.ErrValidation("artifact_uuid is not an upload the bot started in the last 7 days")
	default:
		return nil, response.Upstream(ctx, err, "")
	}
}

type withdrawn struct {
	ResourceID int  `json:"resource_id"`
	Deleted    bool `json:"deleted"`
}

func (h *Handler) Withdraw(ctx context.Context, in *httpapi.PathID) (*withdrawn, error) {
	deleted, err := h.svc.Withdraw(ctx, in.ID)
	if err != nil {
		return nil, apperrors.ErrInternal("")
	}
	return &withdrawn{ResourceID: in.ID, Deleted: deleted}, nil
}
