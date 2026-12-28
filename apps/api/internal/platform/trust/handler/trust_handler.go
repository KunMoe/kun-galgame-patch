package handler

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"log/slog"
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/trust"
	"kun-galgame-patch-api/internal/platform/trust/dto"
	"kun-galgame-patch-api/internal/platform/trust/service"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/trustclient"
	"kun-galgame-patch-api/pkg/upstream"
)

type Enforcer interface {
	Apply(ctx context.Context, cb dto.TrustCallback) error
}

type TrustHandler struct {
	trustService   *service.TrustService
	enforce        Enforcer
	callbackSecret string
}

func NewTrustHandler(
	trustService *service.TrustService,
	enforcer Enforcer,
	callbackSecret string,
) *TrustHandler {
	return &TrustHandler{
		trustService:   trustService,
		enforce:        enforcer,
		callbackSecret: callbackSecret,
	}
}

var errTrustDisabled = errors.New(50300, "举报服务暂未启用", http.StatusServiceUnavailable)

func (h *TrustHandler) GetReasons(ctx context.Context, _ *struct{}) ([]trust.ReportReason, error) {
	reasons, err := h.trustService.Reasons(ctx)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return reasons, nil
}

type submitReportInput struct {
	Body dto.SubmitReportRequest
}

func (h *TrustHandler) SubmitReport(ctx context.Context, in *submitReportInput) (*dto.SubmitReportResponse, error) {
	user := middleware.MustGetUser(ctx)

	res, err := h.trustService.SubmitReport(ctx, user.ID, &in.Body)
	switch {
	case err == nil:
		return res, nil
	case stderrors.Is(err, trustclient.ErrNotConfigured):
		return nil, errTrustDisabled
	case upstream.KindOf(err) == upstream.RateLimited:
		return nil, errors.ErrTooManyRequests("举报过于频繁，请稍后再试")
	}
	return nil, response.Upstream(ctx, err, "举报原因或内容链接无效，请刷新后重试")
}

type callbackInput struct {
	Timestamp string `header:"X-Trust-Timestamp"`
	Signature string `header:"X-Trust-Signature"`
	RawBody   []byte
	Body      dto.TrustCallback
}

type callbackAccepted struct {
	OK bool `json:"ok"`
}

func (h *TrustHandler) Callback(ctx context.Context, in *callbackInput) (*callbackAccepted, error) {
	if !trustclient.VerifyCallbackSignature(h.callbackSecret, in.Timestamp, in.Signature, in.RawBody, time.Now()) {
		return nil, errors.ErrUnauthorized()
	}

	cb := in.Body
	if err := h.enforce.Apply(ctx, cb); err != nil {
		slog.Error("trust disposition not applied; infra will redeliver it",
			"disposition_id", cb.DispositionID, "subject_kind", cb.SubjectKind,
			"subject_id", cb.SubjectID, "action", cb.Action, "error", err)
		return nil, errors.ErrInternal("处置执行失败")
	}
	return &callbackAccepted{OK: true}, nil
}

func adminFailure(ctx context.Context, err error) error {
	if stderrors.Is(err, trustclient.ErrNotConfigured) {
		return errors.New(50300, "审核服务暂未启用", http.StatusServiceUnavailable)
	}
	msg := ""
	switch upstream.KindOf(err) {
	case upstream.NotFound:
		msg = "未找到该审核条目"
	case upstream.Conflict:
		msg = "该条目状态已变化，请刷新后重试"
	case upstream.Rejected:
		msg = "处置参数无效"
		if e, _ := upstream.As(err); e != nil && e.Status == http.StatusForbidden {
			msg = "没有审核队列的权限"
		}
	}
	return response.Upstream(ctx, err, msg)
}

func (h *TrustHandler) ListReviewItems(ctx context.Context, in *dto.ListReviewItemsRequest) (json.RawMessage, error) {
	data, err := h.trustService.ListReviewItems(ctx, middleware.GetAccessToken(ctx), in)
	if err != nil {
		return nil, adminFailure(ctx, err)
	}
	return data, nil
}

type getReviewItemInput struct {
	httpapi.PathID64
}

func (h *TrustHandler) GetReviewItem(ctx context.Context, in *getReviewItemInput) (json.RawMessage, error) {
	data, err := h.trustService.GetReviewItem(ctx, middleware.GetAccessToken(ctx), in.ID)
	if err != nil {
		return nil, adminFailure(ctx, err)
	}
	return data, nil
}

type claimReviewItemInput struct {
	httpapi.PathID64
}

func (h *TrustHandler) ClaimReviewItem(ctx context.Context, in *claimReviewItemInput) (json.RawMessage, error) {
	data, err := h.trustService.ClaimReviewItem(ctx, middleware.GetAccessToken(ctx), in.ID)
	if err != nil {
		return nil, adminFailure(ctx, err)
	}
	return data, nil
}

type decideReviewItemInput struct {
	httpapi.PathID64
	Body json.RawMessage `doc:"The decision, in the trust service's own vocabulary"`
}

func (h *TrustHandler) DecideReviewItem(ctx context.Context, in *decideReviewItemInput) (json.RawMessage, error) {
	data, err := h.trustService.DecideReviewItem(ctx, middleware.GetAccessToken(ctx), in.ID, in.Body)
	if err != nil {
		return nil, adminFailure(ctx, err)
	}
	return data, nil
}
