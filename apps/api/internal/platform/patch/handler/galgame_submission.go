package handler

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/usercache"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

const (
	claimsScope     = "claims"
	wizardClaimsTTL = time.Minute
)

type submitted struct {
	ID         int64  `json:"id"`
	ClaimState string `json:"claim_state"`
}

type submitGalgameInput struct {
	Body SubmissionForm
}

func (h *PatchHandler) SubmitGalgame(ctx context.Context, in *submitGalgameInput) (*submitted, error) {
	if appErr := h.ensureCanPublishGalgame(ctx); appErr != nil {
		return nil, appErr
	}
	v2 := h.catalogV2()
	if v2 == nil || !v2.Configured() {
		return nil, errors.ErrInternal("鲲 Galgame 论坛数据客户端未配置")
	}
	fields, fErr := in.Body.SubmissionFields()
	if fErr != nil {
		return nil, errors.ErrBadRequest(fErr.Error())
	}
	token, tErr := catalogUserToken(ctx)
	if tErr != nil {
		return nil, tErr
	}
	userID := middleware.MustGetUser(ctx).ID
	out, err := v2.MintClaim(ctx, token, pressKey(userID, "catalog.mint", in.Body.SubmitKey), fields)
	h.mine.Forget(ctx, userID, claimsScope)
	if err != nil {
		if p, ok := catalogv2.ProblemOf(err); ok && p.Code == catalogv2.CodeDuplicateSuspects {
			return nil, errors.ErrConflict(duplicateSuspectsMessage(p.Suspects))
		}
		return nil, catalogErr(ctx, err, "鲲 Galgame 论坛数据没有接受这份投稿，请检查后重试")
	}
	return &submitted{ID: out.WorkID(), ClaimState: out.State}, nil
}

func duplicateSuspectsMessage(suspects []catalogv2.Suspect) string {
	names := make([]string, 0, 3)
	for _, s := range suspects {
		if s.DisplayName != "" && len(names) < 3 {
			names = append(names, "《"+s.DisplayName+"》")
		}
	}
	if len(names) == 0 {
		return "鲲 Galgame 论坛数据里已有同名作品，请先搜索确认是否重复"
	}
	return "鲲 Galgame 论坛数据里已有同名作品：" + strings.Join(names, "、") + "，请先搜索确认是否重复"
}

func (h *PatchHandler) ClaimGalgame(ctx context.Context, in *httpapi.PathID) (*pageID, error) {
	if appErr := h.ensureCanPublishGalgame(ctx); appErr != nil {
		return nil, appErr
	}
	token, tErr := catalogUserToken(ctx)
	if tErr != nil {
		return nil, tErr
	}
	userID := middleware.MustGetUser(ctx).ID
	err := h.patchClaim(ctx, token, int64(in.ID), catalogv2.ClaimStateLive)
	h.mine.Forget(ctx, userID, claimsScope)
	if err != nil {
		return nil, catalogErr(ctx, err, "无法认领该游戏，请刷新后重试")
	}

	vndbID := ""
	if briefs, bErr := h.galgame.GalgameBatch(ctx, []int{in.ID}, ""); bErr == nil {
		for i := range briefs {
			if briefs[i].ID == in.ID {
				vndbID = briefs[i].VndbID
				break
			}
		}
	}

	// The claim is live in catalog by now, and a retry of this request answers
	// 409 there, so a failed local row is logged rather than handed back as a
	// 500 the reader cannot recover from. The page id is the work id either way.
	patchID, regErr := h.service.RegisterClaimedGalgame(ctx, userID, in.ID, vndbID)
	if regErr != nil {
		slog.Warn("claim: catalog claim is live but the local patch row failed",
			"gid", in.ID, "user_id", userID, "error", regErr)
		patchID = in.ID
	}

	return &pageID{ID: patchID}, nil
}

func (h *PatchHandler) WithdrawGalgameSubmission(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	token, tErr := catalogUserToken(ctx)
	if tErr != nil {
		return "", tErr
	}
	err := h.withdrawClaim(ctx, token, int64(in.ID))
	h.mine.Forget(ctx, middleware.MustGetUser(ctx).ID, claimsScope)
	if err != nil {
		return "", catalogErr(ctx, err, "无法撤回该投稿，请刷新后重试")
	}
	return "OK", nil
}

var claimStates = []string{
	catalogv2.ClaimStateNone, catalogv2.ClaimStateLive, catalogv2.ClaimStateDraft,
	catalogv2.ClaimStatePending, catalogv2.ClaimStateDeclined, catalogv2.ClaimStateHidden,
}

type mySubmissions struct {
	Items      []mySubmission `json:"items"`
	NextCursor string         `json:"next_cursor"`
	Total      int64          `json:"total"`
}

type listMyGalgamesInput struct {
	ClaimState string `query:"claim_state" doc:"Comma-separated states; pending and declined when absent"`
	Cursor     string `query:"cursor"`
	Limit      int    `query:"limit" default:"20" minimum:"1" maximum:"50"`
}

func (h *PatchHandler) ListMyGalgames(ctx context.Context, in *listMyGalgamesInput) (*mySubmissions, error) {
	v2 := h.catalogV2()
	if v2 == nil || !v2.Configured() {
		return nil, errors.ErrInternal("鲲 Galgame 论坛数据客户端未配置")
	}

	states := mySubmissionStates
	if raw := strings.TrimSpace(in.ClaimState); raw != "" {
		states = nil
		for _, s := range strings.Split(raw, ",") {
			if s = strings.TrimSpace(s); s == "" {
				continue
			}
			if !slices.Contains(claimStates, s) {
				return nil, errors.ErrBadRequest("未知的投稿状态")
			}
			states = append(states, s)
		}
	}
	token, tErr := catalogUserToken(ctx)
	if tErr != nil {
		return nil, tErr
	}
	page, err := v2.MyClaims(ctx, token, catalogv2.MyClaimsQuery{
		ClaimStates: states, Site: catalogv2.SiteKungal,
		Cursor: in.Cursor, Limit: in.Limit,
	})
	if err != nil {
		return nil, catalogErr(ctx, err, "")
	}
	items := make([]mySubmission, 0, len(page.Items))
	for i := range page.Items {
		items = append(items, submissionRow(&page.Items[i]))
	}
	return &mySubmissions{Items: items, NextCursor: page.Next(), Total: page.Count()}, nil
}

var mySubmissionStates = []string{
	catalogv2.ClaimStatePending,
	catalogv2.ClaimStateDeclined,
}

type mySubmission struct {
	WorkID       int64   `json:"work_id"`
	DisplayName  string  `json:"display_name"`
	ClaimState   string  `json:"claim_state"`
	LastReason   *string `json:"last_reason"`
	FirstActedAt string  `json:"first_acted_at"`
}

func submissionRow(r *catalogv2.ClaimRecord) mySubmission {
	row := mySubmission{
		WorkID: r.WorkID(), DisplayName: r.DisplayName, ClaimState: r.State,
		LastReason: r.LastReason(),
	}
	if r.FirstActedAt != nil {
		row.FirstActedAt = *r.FirstActedAt
	}
	return row
}

type wizardPendingHit struct {
	ID          int    `json:"id"`
	DisplayName string `json:"display_name"`
	ClaimState  string `json:"claim_state"`
	Reason      string `json:"reason,omitempty"`
}

type publishHits struct {
	Items   []galgameClient.GalgameHit `json:"items"`
	Pending []wizardPendingHit         `json:"pending"`
	Total   int64                      `json:"total"`
}

type searchGalgameForPublishInput struct {
	Query string `query:"q"`
	Limit int    `query:"limit" default:"10" minimum:"1" maximum:"24"`
}

func (h *PatchHandler) SearchGalgameForPublish(ctx context.Context, in *searchGalgameForPublishInput) (*publishHits, error) {
	items, total, err := h.galgame.SearchPublishItems(ctx, in.Query, in.Limit)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	pending := make([]wizardPendingHit, 0)
	if v2 := h.catalogV2(); v2 != nil && v2.Configured() {
		pending = append(pending, h.ownPendingSubmissions(ctx, in.Query)...)
	}
	return &publishHits{Items: items, Pending: pending, Total: total}, nil
}

func (h *PatchHandler) ownPendingSubmissions(ctx context.Context, q string) []wizardPendingHit {
	token := middleware.GetAccessToken(ctx)
	uid := middleware.GetUserID(ctx)
	if token == "" || uid <= 0 {
		return nil
	}
	slot := h.mine.Slot(ctx, uid, claimsScope, "wizard")
	rows, err := usercache.Fetch(ctx, slot, wizardClaimsTTL, func(ctx context.Context) ([]mySubmission, error) {
		page, err := h.catalogV2().MyClaims(ctx, token, catalogv2.MyClaimsQuery{
			ClaimStates: mySubmissionStates, Site: catalogv2.SiteKungal, Limit: 50,
		})
		if err != nil {
			return nil, err
		}
		rows := make([]mySubmission, 0, len(page.Items))
		for i := range page.Items {
			rows = append(rows, submissionRow(&page.Items[i]))
		}
		return rows, nil
	})
	if err != nil {
		slog.Warn("读取本人投稿列表失败，向导仅显示公开结果", "error", err)
		return nil
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	out := make([]wizardPendingHit, 0, len(rows))
	for _, it := range rows {
		if needle != "" && !strings.Contains(strings.ToLower(it.DisplayName), needle) {
			continue
		}
		hit := wizardPendingHit{
			ID: int(it.WorkID), DisplayName: it.DisplayName, ClaimState: it.ClaimState,
		}
		if it.LastReason != nil {
			hit.Reason = *it.LastReason
		}
		out = append(out, hit)
	}
	return out
}
