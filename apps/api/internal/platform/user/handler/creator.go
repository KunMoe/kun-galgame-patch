package handler

import (
	"context"
	stderrors "errors"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/user/service"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
)

func creatorErr(ctx context.Context, err error) error {
	var appErr *errors.AppError
	if stderrors.As(err, &appErr) {
		return appErr
	}
	return response.Upstream(ctx, err, "")
}

type creatorStatus struct {
	Eligibility *service.CreatorEligibility    `json:"eligibility"`
	Application *userclient.CreatorApplication `json:"application"`
}

func (h *UserHandler) CreatorStatus(ctx context.Context, _ *struct{}) (*creatorStatus, error) {
	userID := middleware.GetUserID(ctx)
	token := middleware.GetAccessToken(ctx)
	if userID == 0 || token == "" {
		return nil, errors.ErrUnauthorized()
	}
	elig, app, err := h.service.CreatorStatus(ctx, userID, token)
	if err != nil {
		return nil, creatorErr(ctx, err)
	}
	return &creatorStatus{Eligibility: elig, Application: app}, nil
}

type creatorApplyInput struct {
	Body *creatorApplication
}

type creatorApplication struct {
	Message string `json:"message" required:"false"`
}

func (h *UserHandler) CreatorApply(ctx context.Context, in *creatorApplyInput) (*userclient.CreatorApplication, error) {
	userID := middleware.GetUserID(ctx)
	token := middleware.GetAccessToken(ctx)
	if userID == 0 || token == "" {
		return nil, errors.ErrUnauthorized()
	}
	message := ""
	if in.Body != nil {
		message = in.Body.Message
	}
	app, err := h.service.ApplyCreator(ctx, userID, token, message)
	if err != nil {
		return nil, creatorErr(ctx, err)
	}
	return app, nil
}
