package upload

import (
	"context"
	stderrors "errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/artifactclient"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/imageclient"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"
)

type Handler struct {
	svc   *Service
	img   *imageclient.Client
	tiers *TierStore
}

func NewHandler(svc *Service, img *imageclient.Client, tiers *TierStore) *Handler {
	return &Handler{svc: svc, img: img, tiers: tiers}
}

type Quota struct {
	MaxFileSize int64 `json:"max_file_size"`
	DailyLimit  int64 `json:"daily_limit"`
	UsedToday   int64 `json:"used_today"`
}

// Quota is the reader's own tier, in bytes; daily_limit -1 means unlimited.
func (h *Handler) Quota(ctx context.Context, _ *struct{}) (*Quota, error) {
	user := middleware.MustGetUser(ctx)
	tier := h.tiers.For(ctx)
	used, err := h.svc.DailyUsed(ctx, user.ID)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return &Quota{MaxFileSize: tier.MaxFileSize, DailyLimit: tier.DailyLimit, UsedToday: used}, nil
}

type TierSettingView struct {
	Tiers         Tiers `json:"tiers"`
	MaxFileCapGiB int   `json:"max_file_cap_gib" required:"false" readOnly:"true"`
}

func (h *Handler) GetTierSetting(ctx context.Context, _ *struct{}) (*TierSettingView, error) {
	return &TierSettingView{Tiers: h.tiers.Load(ctx), MaxFileCapGiB: MaxFileCapGiB}, nil
}

type setTierSettingInput struct {
	Body TierSettingView
}

func (h *Handler) SetTierSetting(ctx context.Context, in *setTierSettingInput) (*TierSettingView, error) {
	if err := in.Body.Tiers.Validate(); err != nil {
		return nil, errors.ErrBadRequest(err.Error())
	}
	if err := h.tiers.Save(ctx, in.Body.Tiers, middleware.MustGetUser(ctx).ID); err != nil {
		return nil, errors.ErrInternal("")
	}
	return &TierSettingView{Tiers: h.tiers.Load(ctx), MaxFileCapGiB: MaxFileCapGiB}, nil
}

var uploadWording = map[upstream.Kind]string{
	upstream.NotFound: "上传会话不存在或已过期，请重新上传",
	upstream.Conflict: "该上传已结束，无法续传，请重新上传",
	upstream.Rejected: "上传请求无效，请重新上传",
}

func uploadError(ctx context.Context, err error) error {
	var appErr *errors.AppError
	switch {
	case stderrors.As(err, &appErr):
		return appErr
	case stderrors.Is(err, ErrNotUploadOwner):
		return errors.New(40300, err.Error(), http.StatusForbidden)
	case stderrors.Is(err, errArtifactInUse):
		return errors.ErrConflict(err.Error())
	case stderrors.Is(err, artifactclient.ErrTooBig):
		return response.Upstream(ctx, err, "文件大小超过上限")
	case stderrors.Is(err, artifactclient.ErrMIMEDenied):
		return response.Upstream(ctx, err, "不支持的文件类型")
	case stderrors.Is(err, artifactclient.ErrSizeMismatch):
		return response.Upstream(ctx, err, "上传文件大小与声明不符，请重新上传")
	case stderrors.Is(err, artifactclient.ErrQuotaExceeded):
		return errors.ErrTooManyRequests("文件服务今日上传配额已满，请明天再试")
	case stderrors.Is(err, artifactclient.ErrUploadDisabled):
		return errors.New(50300, "上传功能暂未开放", http.StatusServiceUnavailable)
	}
	return response.Upstream(ctx, err, uploadWording[upstream.KindOf(err)])
}

type initInput struct {
	Body InitRequest
}

func (h *Handler) Init(ctx context.Context, in *initInput) (*InitResponse, error) {
	user := middleware.MustGetUser(ctx)

	resp, err := h.svc.Init(ctx, user.ID, h.tiers.For(ctx), in.Body)
	if err != nil {
		return nil, uploadError(ctx, err)
	}
	return resp, nil
}

type completeInput struct {
	Body CompleteRequest
}

func (h *Handler) Complete(ctx context.Context, in *completeInput) (*CompleteResponse, error) {
	user := middleware.MustGetUser(ctx)

	resp, err := h.svc.Complete(ctx, user.ID, h.tiers.For(ctx), in.Body)
	if err != nil {
		return nil, uploadError(ctx, err)
	}
	return resp, nil
}

type resumeInput struct {
	Body ResumeRequest
}

func (h *Handler) Resume(ctx context.Context, in *resumeInput) (*ResumeResponse, error) {
	user := middleware.MustGetUser(ctx)

	resp, err := h.svc.Resume(ctx, user.ID, in.Body)
	if err != nil {
		return nil, uploadError(ctx, err)
	}
	return resp, nil
}

const maxImageBytes = 10 * 1024 * 1024

func imageError(ctx context.Context, err error) error {
	switch {
	case stderrors.Is(err, imageclient.ErrFileTooLarge):
		return response.Upstream(ctx, err, "图片大小超过限制")
	case stderrors.Is(err, imageclient.ErrMIMEDenied):
		return response.Upstream(ctx, err, "不支持的图片格式")
	case stderrors.Is(err, imageclient.ErrDecodeFailed):
		return response.Upstream(ctx, err, "图片无法解析，请换一张图片")
	case stderrors.Is(err, imageclient.ErrModerationRejected):
		return errors.New(60002, "图片未通过内容审核", http.StatusUnprocessableEntity)
	case stderrors.Is(err, imageclient.ErrQuotaExceeded):
		return errors.New(80008, "图片服务今日上传配额已满，请明天再试", http.StatusTooManyRequests)
	case stderrors.Is(err, imageclient.ErrUploadDisabled):
		return errors.New(50300, "图片上传暂未开放", http.StatusServiceUnavailable)
	}
	return response.Upstream(ctx, err, "")
}

// Avatars go through OAuth's /auth/me/avatar; topic is the only preset moyu's
// OAuth client is allowlisted for on this lane.
type imageForm struct {
	Preset string        `form:"preset" enum:"topic" doc:"What the picture is for"`
	File   huma.FormFile `form:"file"`
}

type uploadImageInput struct {
	RawBody huma.MultipartFormFiles[imageForm]
}

func (h *Handler) UploadImageService(ctx context.Context, in *uploadImageInput) (*imageclient.UploadResult, error) {
	form := in.RawBody.Data()
	defer form.File.Close()
	if form.File.Size > maxImageBytes {
		return nil, errors.ErrBadRequest("文件超过 10MB 上限")
	}

	if !h.img.Configured() {
		return nil, response.Upstream(ctx, imageclient.ErrNotConfigured, "")
	}

	userID := middleware.MustGetUser(ctx).ID
	if err := h.svc.ReserveDailyImage(ctx, userID); err != nil {
		if stderrors.Is(err, errDailyImageLimit) {
			return nil, errors.New(80008, err.Error(), http.StatusTooManyRequests)
		}
		return nil, response.Upstream(ctx, err, "")
	}

	result, err := h.img.Upload(ctx, form.File, form.File.Filename, form.File.ContentType, form.Preset)
	if err != nil {
		h.svc.ReleaseDailyImage(ctx, userID)
		return nil, imageError(ctx, err)
	}
	return result, nil
}

type abortInput struct {
	Body AbortRequest
}

func (h *Handler) Abort(ctx context.Context, in *abortInput) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)

	if err := h.svc.Abort(ctx, user.ID, in.Body); err != nil {
		return "", uploadError(ctx, err)
	}
	return "已放弃上传", nil
}
