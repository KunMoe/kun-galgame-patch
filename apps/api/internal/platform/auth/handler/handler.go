package handler

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/auth/dto"
	authModel "kun-galgame-patch-api/internal/platform/auth/model"
	"kun-galgame-patch-api/internal/platform/auth/service"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/moemoepoint"
	"kun-galgame-patch-api/pkg/reqinfo"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"
	"kun-galgame-patch-api/pkg/userclient"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

type AuthHandler struct {
	service *service.AuthService
	rdb     *redis.Client
	users   *userclient.Client
	points  *moemoepoint.Awarder
}

func New(svc *service.AuthService, rdb *redis.Client, users *userclient.Client, points *moemoepoint.Awarder) *AuthHandler {
	return &AuthHandler{service: svc, rdb: rdb, users: users, points: points}
}

type callbackInput struct {
	Body dto.OAuthCallbackRequest
}

// session is an answer that also sets or clears the session cookie.
type session[T any] struct {
	SetCookie string `header:"Set-Cookie"`
	Body      response.Envelope[T]
}

func (h *AuthHandler) OAuthCallback(ctx context.Context, in *callbackInput) (*session[*dto.MeResponse], error) {
	tokenResp, err := h.service.ExchangeCode(ctx, in.Body.Code, in.Body.CodeVerifier)
	if err != nil {
		if upstream.KindOf(err) == upstream.Rejected {
			slog.Warn("OAuth refused the authorization code", "error", err)
		}
		return nil, response.Upstream(ctx, err, "登录凭据已失效，请重新登录")
	}

	// The code is spent from here on, so nothing below can be retried with it:
	// the reader has to start the sign-in again, and the token it bought is
	// revoked rather than left live upstream.
	abandon := func(step string, err error) {
		slog.Error("sign-in abandoned after the code exchange; its token is revoked",
			"step", step, "error", err)
		go h.service.RevokeOAuthToken(tokenResp.RefreshToken)
	}

	userInfo, err := h.service.GetUserInfo(ctx, tokenResp.AccessToken)
	if stderrors.Is(err, service.ErrUserBanned) {
		slog.Warn("OAuth login blocked: account banned (10014)")
		go h.service.RevokeOAuthToken(tokenResp.RefreshToken)
		return nil, errors.ErrAccountBanned("")
	}
	if err != nil {
		abandon("userinfo", err)
		return nil, response.Upstream(ctx, err, "")
	}
	if userInfo.ID == 0 {
		abandon("userinfo", stderrors.New("userinfo carried no id"))
		return nil, errors.ErrInternal("登录失败，请重新登录")
	}

	localUser, err := h.service.FindOrCreateUserByID(ctx, userInfo.ID)
	if err != nil {
		abandon("local user row", err)
		return nil, errors.ErrInternal("登录失败，请重新登录")
	}

	go h.service.RecordLogin(userInfo.ID, reqinfo.From(ctx).IP)

	cookie, err := middleware.CreateSession(ctx, h.rdb, &middleware.SessionData{
		UserInfo: middleware.UserInfo{
			ID:  userInfo.ID,
			Sub: userInfo.Sub,
		},
		OAuthAccessToken:  tokenResp.AccessToken,
		OAuthRefreshToken: tokenResp.RefreshToken,
		OAuthExpiresAt:    time.Now().Unix() + tokenResp.ExpiresIn,
	})
	if err != nil {
		abandon("session", err)
		return nil, errors.ErrInternal("登录失败，请重新登录")
	}

	me := h.composeMe(ctx, localUser, userInfo.Sub, userInfo.Roles, userInfo.SiteRoles,
		contentStance{adultConfirmed: userInfo.AdultConfirmed, nsfwDisplay: userInfo.NsfwDisplay})
	return &session[*dto.MeResponse]{SetCookie: cookie.String(), Body: response.OK(&me)}, nil
}

type logoutInput struct {
	SessionID string `cookie:"moyu_session"`
}

func (h *AuthHandler) Logout(ctx context.Context, in *logoutInput) (*session[httpapi.Message], error) {
	if in.SessionID != "" {
		if data, err := h.rdb.Get(ctx, middleware.SessionPrefix+in.SessionID).Result(); err == nil {
			var ended middleware.SessionData
			if err := json.Unmarshal([]byte(data), &ended); err == nil && ended.OAuthRefreshToken != "" {
				go h.service.RevokeOAuthToken(ended.OAuthRefreshToken)
			}
		}
	}
	return &session[httpapi.Message]{
		SetCookie: middleware.DestroySession(ctx, h.rdb, in.SessionID).String(),
		Body:      response.Envelope[httpapi.Message]{Message: "Logged out"},
	}, nil
}

type ecosystem struct {
	Apps []service.EcosystemApp `json:"apps"`
}

func (h *AuthHandler) Ecosystem(ctx context.Context, _ *struct{}) (*ecosystem, error) {
	return &ecosystem{Apps: h.service.ListEcosystem(ctx)}, nil
}

func (h *AuthHandler) Me(ctx context.Context, _ *struct{}) (*dto.MeResponse, error) {
	user := middleware.MustGetUser(ctx)
	local, err := h.service.LocalUser(ctx, user.ID)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil, errors.ErrNotFound("user not found")
	}
	if err != nil {
		return nil, fmt.Errorf("read local user row %d: %w", user.ID, err)
	}
	me := h.composeMe(ctx, local, user.Sub, middleware.GetRoles(ctx), middleware.GetSiteRoles(ctx), h.readContentStance(ctx))
	return &me, nil
}

type contentStance struct {
	adultConfirmed bool
	nsfwDisplay    string
}

// The stance is re-read from OAuth on every /auth/me rather than cached in the
// session, because the only place a reader can attest their age is the account
// centre — a session-cached stance would make them log out and back in to see
// the setting they just changed there.
func (h *AuthHandler) readContentStance(ctx context.Context) contentStance {
	token := middleware.GetAccessToken(ctx)
	if token == "" {
		return contentStance{}
	}
	info, err := h.service.GetUserInfo(ctx, token)
	if err != nil {
		logDegraded(ctx, "OAuth userinfo lookup failed; leaving the content stance unreported", err,
			"userID", middleware.GetUserID(ctx))
		return contentStance{}
	}
	return contentStance{adultConfirmed: info.AdultConfirmed, nsfwDisplay: info.NsfwDisplay}
}

type updateMeInput struct {
	Body json.RawMessage `doc:"The profile fields OAuth's PATCH /auth/me takes"`
}

func (h *AuthHandler) UpdateMe(ctx context.Context, in *updateMeInput) (*relayed, error) {
	return h.proxyProfile(ctx, http.MethodPatch, "/auth/me", in.Body, "application/json")
}

type uploadAvatarInput struct {
	ContentType string `header:"Content-Type" hidden:"true"`
	RawBody     []byte `contentType:"multipart/form-data"`
}

func (h *AuthHandler) UploadAvatar(ctx context.Context, in *uploadAvatarInput) (*relayed, error) {
	return h.proxyProfile(ctx, http.MethodPost, "/auth/me/avatar", in.RawBody, in.ContentType)
}

func (h *AuthHandler) proxyProfile(ctx context.Context, method, path string, body []byte, contentType string) (*relayed, error) {
	token := middleware.GetAccessToken(ctx)
	if token == "" {
		return nil, errors.ErrUnauthorized()
	}
	defer h.users.Invalidate(uint(middleware.GetUserID(ctx)))
	status, raw, err := h.service.ProxyUserToOAuth(ctx, method, path, token, body, contentType)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	return relayOAuth(ctx, method+" "+path, status, raw)
}

func (h *AuthHandler) composeMe(ctx context.Context, local *authModel.User, sub string, roles, siteRoles []string, stance contentStance) dto.MeResponse {
	if roles == nil {
		roles = []string{}
	}
	if siteRoles == nil {
		siteRoles = []string{}
	}
	resp := dto.MeResponse{
		ID:              local.ID,
		Sub:             sub,
		Roles:           roles,
		SiteRoles:       siteRoles,
		Moemoepoint:     local.Moemoepoint,
		DailyCheckIn:    local.DailyCheckIn,
		DailyImageCount: local.DailyImageCount,
		DailyUploadSize: local.DailyUploadSize,
		AdultConfirmed:  stance.adultConfirmed,
		NsfwDisplay:     stance.nsfwDisplay,
	}

	// The local column only moves on moyu's own awards, so the forum's and
	// the shop's never reached it.
	if balance, err := h.points.Balance(ctx, local.ID); err == nil {
		resp.Moemoepoint = balance
	} else {
		logDegraded(ctx, "moemoepoint balance unavailable; /auth/me shows the cached one", err,
			"userID", local.ID)
	}

	h.users.Invalidate(uint(local.ID))

	brief, err := h.users.User(ctx, uint(local.ID))
	if err != nil {
		logDegraded(ctx, "OAuth /users/batch lookup failed in composeMe; returning empty display fields",
			err, "userID", local.ID)
		return resp
	}
	if brief != nil {
		resp.Name = brief.Name
		resp.Avatar = brief.Avatar
		resp.AvatarImageHash = brief.AvatarImageHash
		resp.Cosmetics = brief.Cosmetics
		resp.Bio = brief.Bio
		if len(brief.Roles) > 0 {
			resp.Roles = brief.Roles
		}
		if len(brief.SiteRoles) > 0 {
			resp.SiteRoles = brief.SiteRoles
		}
	}
	return resp
}

func logDegraded(ctx context.Context, msg string, err error, attrs ...any) {
	level := slog.LevelError
	if k := upstream.KindOf(err); k == upstream.Unavailable || k == upstream.RateLimited {
		level = slog.LevelWarn
	}
	slog.Log(ctx, level, msg, append(attrs, "error", err)...)
}
