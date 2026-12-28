package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"
)

// OAuth's house codes on the preference faces (infra preference_handler.go
// preferenceGate). 18001 is "this access token does not carry the `preferences`
// scope": the grant is frozen at /oauth/authorize, so a session minted before
// moyu asked for the scope can never gain it by refreshing. 18002 and 18003
// refuse the namespace, which moyu names itself.
const (
	oauthScopeRequiredCode    = 18001
	oauthNamespaceInvalidCode = 18002
	oauthNamespaceDeniedCode  = 18003
)

type preferencesRequest struct {
	Doc json.RawMessage `json:"doc"`
	// The version the client read, echoed back as If-Match. `0` is a real value
	// — it claims the first write of a namespace nobody has written yet — so a
	// pointer is what distinguishes it from "send no If-Match at all".
	Version *int64 `json:"version" required:"false"`
}

type nsfwDisplayInput struct {
	Body json.RawMessage `doc:"What OAuth's PUT /auth/me/nsfw takes"`
}

func (h *AuthHandler) UpdateNsfwDisplay(ctx context.Context, in *nsfwDisplayInput) (*relayed, error) {
	token := middleware.GetAccessToken(ctx)
	if token == "" {
		return nil, errors.ErrUnauthorized()
	}

	status, raw, err := h.service.ProxyUserToOAuth(ctx, http.MethodPut, "/auth/me/nsfw", token, in.Body, "application/json")
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	if upstreamEnvelope(raw).Code == oauthScopeRequiredCode {
		return nil, errors.ErrPreferencesReauthRequired("")
	}
	return relayOAuth(ctx, "PUT /auth/me/nsfw", status, raw)
}

func (h *AuthHandler) GetPreferences(ctx context.Context, _ *struct{}) (*relayed, error) {
	return h.proxyPreferences(ctx, http.MethodGet, nil, nil)
}

type preferencesInput struct {
	Body preferencesRequest
}

func (h *AuthHandler) UpdatePreferences(ctx context.Context, in *preferencesInput) (*relayed, error) {
	headers := map[string]string{}
	if v := in.Body.Version; v != nil {
		headers["If-Match"] = strconv.Quote(strconv.FormatInt(*v, 10))
	}
	body, err := json.Marshal(map[string]any{"doc": in.Body.Doc})
	if err != nil {
		return nil, errors.ErrBadRequest("偏好内容无法序列化")
	}
	return h.proxyPreferences(ctx, http.MethodPut, body, headers)
}

func (h *AuthHandler) proxyPreferences(ctx context.Context, method string, body []byte, headers map[string]string) (*relayed, error) {
	token, path, appErr := h.preferencesTarget(ctx)
	if appErr != nil {
		return nil, appErr
	}
	status, raw, err := h.service.ProxyUserToOAuthWithHeaders(ctx, method, path, token, body, "application/json", headers)
	if err != nil {
		slog.Warn("OAuth preferences proxy failed", "method", method, "error", err)
		return nil, errors.ErrPreferencesUnavailable("")
	}
	if upstreamEnvelope(raw).Code == oauthScopeRequiredCode {
		return nil, errors.ErrPreferencesUnavailable("")
	}
	return relayOAuth(ctx, method+" /auth/me/preferences", status, raw)
}

// The namespace is resolved here and never accepted from the client: it is
// moyu's own OAuth client_id, and upstream 403s on any other name anyway.
func (h *AuthHandler) preferencesTarget(ctx context.Context) (token, path string, appErr *errors.AppError) {
	token = middleware.GetAccessToken(ctx)
	if token == "" {
		return "", "", errors.ErrUnauthorized()
	}
	namespace := h.service.PreferencesNamespace()
	if namespace == "" {
		slog.Warn("preferences namespace unavailable: KUN_OAUTH_CLIENT_ID is empty")
		return "", "", errors.ErrPreferencesUnavailable("")
	}
	return token, "/auth/me/preferences/" + namespace, nil
}

type oauthEnvelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func upstreamEnvelope(raw []byte) oauthEnvelope {
	var env oauthEnvelope
	_ = json.Unmarshal(raw, &env)
	return env
}

// relayOAuth hands the browser OAuth's own answer when it is about what the
// reader sent — 18006 on a version clash, 18007 on a bad value, 10014 for a
// banned account — because each is a different thing for the page to say. The
// rest are moyu's to answer: a 401 refuses a token moyu has just judged live, a
// 404 is an origin moyu is pointed at, and 18002/18003 refuse the namespace
// moyu names. Relayed verbatim, a 401 reached the page as OAuth's own code.
func relayOAuth(ctx context.Context, op string, status int, raw []byte) (*relayed, error) {
	env := upstreamEnvelope(raw)
	var kind upstream.Kind
	switch {
	case status >= http.StatusInternalServerError:
		kind = upstream.Unavailable
	case status == http.StatusTooManyRequests:
		kind = upstream.RateLimited
	case status == http.StatusUnauthorized, status == http.StatusNotFound,
		env.Code == oauthNamespaceInvalidCode, env.Code == oauthNamespaceDeniedCode:
		kind = upstream.Internal
	default:
		return &relayed{Status: status, CacheControl: "no-store", Body: raw}, nil
	}
	return nil, response.Upstream(ctx, &upstream.Error{
		Service: "oauth", Op: op, Kind: kind, Status: status,
		Code: strconv.Itoa(env.Code), Detail: env.Message,
	}, "")
}

// relayed is OAuth's own answer, envelope and status included.
type relayed struct {
	Status       int
	CacheControl string `header:"Cache-Control"`
	Body         oauthAnswer
}

type oauthAnswer json.RawMessage

func (a oauthAnswer) MarshalJSON() ([]byte, error) { return a, nil }

func (oauthAnswer) Schema(r huma.Registry) *huma.Schema {
	return r.Schema(reflect.TypeFor[response.Envelope[json.RawMessage]](), true, "OAuthAnswer")
}
