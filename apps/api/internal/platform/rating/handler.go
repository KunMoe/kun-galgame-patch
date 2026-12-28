package rating

import (
	"context"
	stderrors "errors"
	"net/http"
	"slices"
	"unicode/utf8"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"
)

const (
	summaryMaxRunes = 2000
	minutesMax      = 60000
)

var (
	recordStates  = []string{Wish, Doing, Done, DoneOneRoute, DoneMain, DoneAll, OnHold, Dropped}
	recommends    = []string{"strong_no", "no", "neutral", "yes", "strong_yes"}
	spoilerLevels = []string{"none", "portion", "serious"}
)

type Galgames interface {
	GalgameBatch(ctx context.Context, ids []int, contentLimit string) ([]galgameClient.GalgameBrief, error)
}

type Handler struct {
	service *Service
	galgame Galgames
}

func NewHandler(service *Service, galgame Galgames) *Handler {
	return &Handler{service: service, galgame: galgame}
}

type ListQuery struct {
	Page  int `query:"page" default:"1" minimum:"1" maximum:"1000"`
	Limit int `query:"limit" default:"10" minimum:"1" maximum:"50"`
}

type ratingRequest struct {
	Overall      int                      `json:"overall" required:"false"`
	Recommend    string                   `json:"recommend" required:"false"`
	SpoilerLevel string                   `json:"spoiler_level" required:"false"`
	ShortSummary string                   `json:"short_summary" required:"false"`
	AspectScores *catalogv2.RatingAspects `json:"aspect_scores" required:"false"`
}

type recordRequest struct {
	PlayState string         `json:"play_state" required:"false"`
	Minutes   int            `json:"minutes" required:"false"`
	Rating    *ratingRequest `json:"rating" required:"false"`
}

// rating.delete_any is admin-only by baseline: the delete removes the rating
// from every NextMoe site, which IsModerator once offered to every moyu site
// moderator.
func viewerOf(ctx context.Context) Viewer {
	return Viewer{ID: middleware.GetUserID(ctx), Admin: middleware.Can(ctx, perm.RatingDeleteAny)}
}

// visible answers the work page's own question: a reader whose content limit
// hides the work does not see its ratings either.
func (h *Handler) visible(ctx context.Context, workID int64, contentLimit string) bool {
	if h.galgame == nil {
		return true
	}
	briefs, err := h.galgame.GalgameBatch(ctx, []int{int(workID)}, contentLimit)
	return err == nil && len(briefs) > 0
}

type listInput struct {
	httpapi.PathID64
	ListQuery
	filter.Audience
}

func (h *Handler) List(ctx context.Context, in *listInput) (response.Page[Item], error) {
	if !h.visible(ctx, in.ID, in.Limited()) {
		return response.Page[Item]{}, errors.ErrNotFound("游戏不存在")
	}
	items, total, err := h.service.List(ctx, in.ID, viewerOf(ctx), (in.Page-1)*in.Limit, in.Limit)
	if err != nil {
		return response.Page[Item]{}, errors.ErrInternal("")
	}
	return response.PageOf(items, total), nil
}

func (h *Handler) GetRecord(ctx context.Context, in *httpapi.PathID64) (*Record, error) {
	rec, err := h.service.Record(ctx, middleware.GetAccessToken(ctx), in.ID)
	if err != nil {
		return nil, fail(ctx, err)
	}
	return rec, nil
}

type putRecordInput struct {
	httpapi.PathID64
	Body recordRequest
}

func (h *Handler) PutRecord(ctx context.Context, in *putRecordInput) (*Record, error) {
	record, refused := recordInputOf(in.Body)
	if refused != nil {
		return nil, refused
	}
	rec, err := h.service.PutRecord(ctx, middleware.GetAccessToken(ctx), middleware.MustGetUser(ctx).ID, in.ID, record)
	if err != nil {
		return nil, fail(ctx, err)
	}
	return rec, nil
}

type deleteInput struct {
	httpapi.PathID64
}

func (h *Handler) Delete(ctx context.Context, in *deleteInput) (httpapi.Message, error) {
	if err := h.service.Delete(ctx, middleware.GetAccessToken(ctx), viewerOf(ctx), in.ID); err != nil {
		return "", fail(ctx, err)
	}
	return "已删除评分", nil
}

func recordInputOf(req recordRequest) (RecordInput, *errors.AppError) {
	in := RecordInput{PlayState: req.PlayState, Minutes: req.Minutes}
	if in.PlayState != "" && !slices.Contains(recordStates, in.PlayState) {
		return in, errors.ErrValidation("未知的游玩状态")
	}
	if in.Minutes < 0 || in.Minutes > minutesMax {
		return in, errors.ErrValidation("游玩时长超出范围")
	}
	r := req.Rating
	if r == nil {
		return in, nil
	}
	if r.Overall < 1 || r.Overall > 10 {
		return in, errors.ErrValidation("总体评分需在 1 到 10 之间")
	}
	if !slices.Contains(recommends, r.Recommend) {
		return in, errors.ErrValidation("未知的推荐程度")
	}
	if r.SpoilerLevel == "" {
		r.SpoilerLevel = "none"
	}
	if !slices.Contains(spoilerLevels, r.SpoilerLevel) {
		return in, errors.ErrValidation("未知的剧透程度")
	}
	if !utf8.ValidString(r.ShortSummary) || utf8.RuneCountInString(r.ShortSummary) > summaryMaxRunes {
		return in, errors.ErrValidation("短评最多 2000 字")
	}
	if a := r.AspectScores; a != nil {
		for _, v := range []*int{a.Art, a.Story, a.Music, a.Character, a.Route, a.System, a.Voice, a.ReplayValue} {
			if v != nil && (*v < 1 || *v > 10) {
				return in, errors.ErrValidation("分项评分需在 1 到 10 之间")
			}
		}
	}
	in.Rating = &catalogv2.RatingInput{
		Overall: r.Overall, AspectScores: r.AspectScores, Recommend: r.Recommend,
		SpoilerLevel: r.SpoilerLevel, ShortSummary: r.ShortSummary,
	}
	return in, nil
}

func fail(ctx context.Context, err error) error {
	switch {
	case stderrors.Is(err, ErrNotFound):
		return errors.ErrNotFound("评分不存在或已被删除")
	case stderrors.Is(err, ErrNotAuthor):
		return errors.ErrForbidden()
	case stderrors.Is(err, ErrContentRejected):
		return errors.ErrValidation("短评未通过内容审核，请修改后再提交")
	case stderrors.Is(err, catalogv2.ErrNoAccessToken):
		return errors.ErrUnauthorized()
	case catalogv2.ReauthRequired(err):
		return errors.ErrCatalogReauthRequired("鲲 Galgame 论坛数据拒绝了当前登录凭证，请退出登录后重新登录一次")
	}
	if e, ok := upstream.As(err); ok && e.Code == "PERMISSION_REQUIRED" {
		return errors.New(40300,
			"无权限：删除他人的评分需要鲲 Galgame 论坛数据的评分管理权限", http.StatusForbidden)
	}
	if upstream.KindOf(err) == upstream.NotFound {
		return errors.ErrNotFound("鲲 Galgame 论坛数据里没有这个游戏")
	}
	return response.Upstream(ctx, err, "")
}
