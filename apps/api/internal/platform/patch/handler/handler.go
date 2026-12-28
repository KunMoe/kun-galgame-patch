package handler

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/internal/platform/patch/dto"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/service"
	"kun-galgame-patch-api/internal/platform/storelink"
	"kun-galgame-patch-api/internal/platform/usercache"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"
	"kun-galgame-patch-api/pkg/userclient"

	"github.com/jackc/pgx/v5"
)

var vndbIDRegex = regexp.MustCompile(`^v\d+$`)

type PatchHandler struct {
	service    *service.PatchService
	galgame    *galgameClient.Client
	mine       *usercache.Cache
	users      *userclient.Client
	storeLinks *storelink.Resolver
}

func New(
	svc *service.PatchService,
	galgame *galgameClient.Client,
	mine *usercache.Cache,
	users *userclient.Client,
	storeLinks *storelink.Resolver,
) *PatchHandler {
	return &PatchHandler{service: svc, galgame: galgame, mine: mine, users: users, storeLinks: storeLinks}
}

func catalogUserToken(ctx context.Context) (string, *errors.AppError) {
	token := middleware.GetAccessToken(ctx)
	if token == "" {
		return "", errors.ErrUnauthorized()
	}
	return token, nil
}

func catalogErr(ctx context.Context, err error, readerMsg string) error {
	switch {
	case stderrors.Is(err, service.ErrNoCatalogWork):
		return errors.ErrValidation(
			"这个游戏还没有收录进鲲 Galgame 论坛数据，暂时无法收藏或加入收藏夹")
	case stderrors.Is(err, service.ErrFolderNotYours):
		return errors.ErrNotFound("收藏夹不存在或已被删除，请刷新后重试")
	case stderrors.Is(err, pgx.ErrNoRows):
		return errors.ErrNotFound("patch not found")
	case stderrors.Is(err, catalogv2.ErrNoAccessToken):
		return errors.ErrUnauthorized()
	case catalogv2.ReauthRequired(err):
		return catalogReauth(err)
	}
	return response.Upstream(ctx, err, readerMsg)
}

// pressKey is the Idempotency-Key for one press of a create button: the page
// mints submit_key per press and keeps it across that press's retries. Without
// one nothing is sent, which only costs the retry safety.
func pressKey(userID int, op, submitKey string) string {
	if submitKey == "" {
		return ""
	}
	return upstream.IdempotencyKey(strconv.Itoa(userID), op, submitKey)
}

func catalogReauth(err error) *errors.AppError {
	if e, _ := upstream.As(err); e != nil && e.Code == catalogv2.CodeInvalidCredential {
		return errors.ErrCatalogReauthRequired("鲲 Galgame 论坛数据拒绝了当前登录凭证，请退出登录后重新登录一次")
	}
	return errors.ErrCatalogReauthRequired("")
}

func (h *PatchHandler) gatePatchByContentLimit(ctx context.Context, patchID int, contentLimit string) bool {
	if h.galgame == nil {
		return true
	}
	briefs, err := h.galgame.GalgameBatch(ctx, []int{patchID}, contentLimit)
	if err != nil {
		return false
	}
	return len(briefs) > 0
}

func (h *PatchHandler) ensureCanPublishGalgame(ctx context.Context) *errors.AppError {
	if h.service.IsCreatorOnlyEnabled(ctx) && !middleware.Can(ctx, perm.GalgamePublishRestricted) {
		return errors.New(40300, "本站当前仅允许创作者 / 版主 / 管理员发布 Galgame", http.StatusForbidden)
	}
	return nil
}

type pageID struct {
	ID int `json:"id"`
}

type createPatchInput struct {
	Body dto.PatchCreateRequest
}

func (h *PatchHandler) CreatePatch(ctx context.Context, in *createPatchInput) (*pageID, error) {
	if appErr := h.ensureCanPublishGalgame(ctx); appErr != nil {
		return nil, appErr
	}
	user := middleware.MustGetUser(ctx)

	id, err := h.service.CreatePatchByGalgameID(ctx, user.ID, in.Body.GalgameID)
	if err != nil {
		if stderrors.Is(err, service.ErrGalgameMissing) {
			return nil, errors.ErrGalgameNotFound("")
		}
		return nil, errors.ErrBadRequest(err.Error())
	}
	return &pageID{ID: id}, nil
}

type headerCard struct {
	enricher.GalgameCard
	// The DLsite purchase entry. Absent whenever the work has no buyable workno
	// or the feature is unconfigured, and the button is not rendered at all.
	DlsitePurchaseURL  string `json:"dlsite_purchase_url,omitempty"`
	DlsiteCouponURL    string `json:"dlsite_coupon_url,omitempty"`
	DlsiteCampaignName string `json:"dlsite_campaign_name,omitempty"`
}

func (h *PatchHandler) withPurchaseLinks(card *enricher.GalgameCard) *headerCard {
	header := &headerCard{GalgameCard: *card}
	if card.Galgame == nil {
		return header
	}
	links := h.storeLinks.Resolve(card.Galgame.DlsiteWorkno)
	header.DlsitePurchaseURL = links.PurchaseURL
	header.DlsiteCouponURL = links.CouponURL
	header.DlsiteCampaignName = links.CampaignName
	return header
}

type pageInput struct {
	httpapi.PathID
	filter.Audience
}

type pageAnswer = httpapi.MovedOr[*headerCard]

func (h *PatchHandler) GetPatch(ctx context.Context, in *pageInput) (pageAnswer, error) {
	patch, err := h.service.GetPatch(ctx, in.ID)
	if stderrors.Is(err, pgx.ErrNoRows) {
		if card := enricher.GalgameOnlyCard(ctx, h.galgame, h.users, in.ID, in.Limited()); card != nil {
			return pageAnswer{Value: h.withPurchaseLinks(card)}, nil
		}
	}
	if err != nil {
		return h.patchGone(ctx, in.ID)
	}
	if reason, at, deleted := stampedDeletion(patch); deleted {
		return pageAnswer{}, workDeleted(reason, at)
	}

	enriched := enricher.EnrichPatch(ctx, h.galgame, h.users, patch, in.Limited())
	if enriched == nil {
		return h.patchGone(ctx, in.ID)
	}
	return pageAnswer{Value: h.withPurchaseLinks(enriched)}, nil
}

type getPatchDetailInput struct {
	httpapi.PathID
	filter.Audience
	GallerySexual []int `query:"gallery_sexual" doc:"The adult screenshot levels the reader opted into"`
}

func (h *PatchHandler) GetPatchDetail(ctx context.Context, in *getPatchDetailInput) (*enricher.PatchDetailCard, error) {
	cl := in.Limited()
	gallerySexual := in.GallerySexual
	patch, err := h.service.GetPatch(ctx, in.ID)
	if err != nil {
		if stderrors.Is(err, pgx.ErrNoRows) {
			if detail := enricher.GalgameOnlyDetail(ctx, h.galgame, h.users, in.ID, cl, gallerySexual); detail != nil {
				return detail, nil
			}
		}
		return nil, errors.ErrNotFound("patch not found")
	}
	enriched := enricher.EnrichPatchDetail(ctx, h.galgame, h.users, patch, cl, gallerySexual)
	if enriched == nil {
		return nil, errors.ErrNotFound("patch not found")
	}
	return enriched, nil
}

type updatePatchInput struct {
	httpapi.PathID
	Body dto.PatchUpdateRequest
}

func (h *PatchHandler) UpdatePatch(ctx context.Context, in *updatePatchInput) (httpapi.Message, error) {
	if !vndbIDRegex.MatchString(in.Body.VndbID) {
		return "", errors.ErrBadRequest("vndb_id 格式不合法")
	}

	user := middleware.MustGetUser(ctx)
	if err := h.service.UpdatePatch(ctx, in.ID, user.ID, middleware.Can(ctx, perm.PatchEditAny), in.Body.VndbID); err != nil {
		if _, ok := upstream.As(err); ok {
			return "", response.Upstream(ctx, err, "")
		}
		return "", errors.ErrBadRequest(err.Error())
	}
	return "Patch updated", nil
}

func (h *PatchHandler) DeletePatch(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.service.DeletePatch(ctx, in.ID, user.ID, middleware.Can(ctx, perm.PatchDeleteAny)); err != nil {
		return "", errors.ErrBadRequest(err.Error())
	}

	return "Patch deleted", nil
}

func (h *PatchHandler) IncrementView(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	h.service.IncrementView(ctx, in.ID)
	return "OK", nil
}

func (h *PatchHandler) ToggleFavorite(ctx context.Context, in *httpapi.PathID) (*favoriteState, error) {
	user := middleware.MustGetUser(ctx)
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	favorited, err := h.service.ToggleFavoriteInCatalog(ctx, token, in.ID, user.ID)
	if err != nil {
		return nil, catalogErr(ctx, err, "收藏失败，请刷新后重试")
	}

	return &favoriteState{Favorited: favorited}, nil
}

// GetFavorite is the heart on a game page, asked once the page is in the
// browser rather than inside GET /patch/:id: that read runs on every
// navigation, server-side included, and whatever it asks with the reader's
// token spends their catalog allowance on the forum too.
func (h *PatchHandler) GetFavorite(ctx context.Context, in *httpapi.PathID) (*favoriteState, error) {
	user := middleware.MustGetUser(ctx)
	favorited, fErr := h.service.IsFavoritedInCatalog(ctx, user.ID, middleware.GetAccessToken(ctx), in.ID)
	if fErr != nil {
		slog.Warn("patch favorite: shelf unreadable, heart drawn empty",
			"patch_id", in.ID, "user_id", user.ID, "error", fErr)
	}
	return &favoriteState{Favorited: favorited}, nil
}

type getContributorsInput struct {
	httpapi.PathID
	filter.Audience
}

func (h *PatchHandler) GetContributors(ctx context.Context, in *getContributorsInput) ([]model.PatchUser, error) {
	if !h.gatePatchByContentLimit(ctx, in.ID, in.Limited()) {
		return nil, errors.ErrNotFound("patch not found")
	}

	ids, err := h.service.GetContributorIDs(ctx, in.ID)
	if err != nil {
		return nil, errors.ErrInternal("")
	}

	briefs := userclient.BriefMapByInt(ctx, h.users, ids)
	out := make([]model.PatchUser, 0, len(ids))
	for _, userID := range ids {
		if b := briefs[userID]; b != nil {
			out = append(out, *model.NewPatchUser(b))
		}
	}
	return out, nil
}

type getRandomPatchInput struct {
	filter.Audience
	filter.Empties
}

func (h *PatchHandler) GetRandomPatch(ctx context.Context, in *getRandomPatchInput) (*pageID, error) {
	id, err := h.service.GetRandomPatchID(ctx, in.Limited(), in.IncludeEmpty)
	if err != nil {
		if stderrors.Is(err, pgx.ErrNoRows) {
			return nil, errors.ErrNotFound("no patch available")
		}
		return nil, errors.ErrInternal("")
	}
	return &pageID{ID: id}, nil
}

func (h *PatchHandler) catalogV2() *catalogv2.Client {
	if h.galgame == nil {
		return nil
	}
	return h.galgame.V2()
}
