package normalize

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

type ClaimRequest struct {
	Limit       int   `json:"limit" required:"false" minimum:"0" maximum:"20"`
	ResourceIDs []int `json:"resource_ids" required:"false" nullable:"true" maxItems:"20"`
}

type claimed struct {
	Items []Job `json:"items"`
}

type claimInput struct {
	Body ClaimRequest
}

func (h *Handler) Claim(ctx context.Context, in *claimInput) (*claimed, error) {
	if in.Body.Limit == 0 {
		in.Body.Limit = 1
	}
	jobs, err := h.svc.Claim(ctx, min(in.Body.Limit, MaxClaim), in.Body.ResourceIDs)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return &claimed{Items: jobs}, nil
}

type completeInput struct {
	httpapi.PathID
	Body CompleteRequest
}

func (h *Handler) Complete(ctx context.Context, in *completeInput) (*model.PatchResourceNormalize, error) {
	if in.Body.ArchiveComment != nil {
		if err := CheckComment(*in.Body.ArchiveComment); err != nil {
			return nil, apperrors.ErrBadRequest(err.Error())
		}
	}
	out, err := h.svc.Complete(ctx, in.ID, h.botUserID, in.Body)
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, ErrResourceNotFound):
		return nil, apperrors.ErrNotFound(err.Error())
	case errors.Is(err, ErrSourceChanged), errors.Is(err, ErrAlreadyDone):
		return nil, apperrors.ErrConflict(err.Error())
	case errors.Is(err, ErrArtifactUnusable):
		return nil, apperrors.ErrValidation(err.Error())
	case errors.Is(err, upload.ErrNotUploadOwner):
		return nil, apperrors.ErrValidation("artifact_uuid is not an upload the bot started in the last 7 days")
	default:
		return nil, response.Upstream(ctx, err, "")
	}
}

type recorded struct {
	ResourceID         int    `json:"resource_id"`
	SourceArtifactUUID string `json:"source_artifact_uuid"`
}

type failInput struct {
	httpapi.PathID
	Body FailRequest
}

func (h *Handler) Fail(ctx context.Context, in *failInput) (*recorded, error) {
	err := h.svc.Fail(ctx, in.ID, in.Body)
	switch {
	case err == nil:
		return &recorded{ResourceID: in.ID, SourceArtifactUUID: in.Body.SourceArtifactUUID}, nil
	case errors.Is(err, ErrAlreadyDone):
		return nil, apperrors.ErrConflict(err.Error())
	case errors.Is(err, ErrNoJob):
		return nil, apperrors.ErrNotFound(err.Error())
	default:
		return nil, apperrors.ErrInternal("")
	}
}

type CommentListQuery struct {
	Limit int    `query:"limit" minimum:"1" maximum:"50"`
	After string `query:"after" format:"uuid"`
}

type commentSources struct {
	Items []CommentSource `json:"items"`
	Next  string          `json:"next"`
}

func (h *Handler) CommentSources(ctx context.Context, in *CommentListQuery) (*commentSources, error) {
	if in.Limit == 0 {
		in.Limit = MaxCommentList
	}
	items, next, err := h.svc.CommentSources(ctx, in.Limit, in.After)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return &commentSources{Items: items, Next: next}, nil
}

type recordCommentInput struct {
	httpapi.PathID
	Body CommentRequest
}

func (h *Handler) RecordComment(ctx context.Context, in *recordCommentInput) (*recorded, error) {
	if err := CheckComment(in.Body.ArchiveComment); err != nil {
		return nil, apperrors.ErrBadRequest(err.Error())
	}
	err := h.svc.RecordComment(ctx, in.ID, in.Body)
	switch {
	case err == nil:
		return &recorded{ResourceID: in.ID, SourceArtifactUUID: in.Body.SourceArtifactUUID}, nil
	case errors.Is(err, ErrNoJob):
		return nil, apperrors.ErrNotFound("no normalize job for source_artifact_uuid on this resource")
	default:
		return nil, apperrors.ErrInternal("")
	}
}
