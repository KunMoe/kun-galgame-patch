package im

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

// Relay forwards /api/v1/im/* to chat's /v2/chat/* as the signed-in user. moyu
// keeps no copy of any message.
type Relay struct {
	baseURL string
	http    *http.Client
}

func NewRelay(baseURL string) *Relay {
	return &Relay{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}

const (
	requestLimit  = 10 << 20
	responseLimit = 8 << 20
)

var problemMessages = map[string]string{
	"CHAT_BLOCKED":            "你们之间有拉黑关系，无法发送私信",
	"CHAT_NOT_ACCEPTING":      "对方暂不接受你的私信",
	"CHAT_REQUEST_LIMIT":      "对方接受私信请求前，你只能发最多 3 条不带链接和图片的文字消息",
	"CHAT_EDIT_WINDOW_CLOSED": "这条消息已超过可编辑的时间",
	"CHAT_NOT_PERMITTED":      "你不能对这条消息这样做",
	"NOT_FOUND":               "会话或消息不存在",
	"QUOTA_EXCEEDED":          "今天的图片额度已用完",
	"PAYLOAD_TOO_LARGE":       "图片太大了",
	"VALIDATION_FAILED":       "内容不符合要求",
	"RATE_LIMITED":            "操作太频繁，请稍后再试",
}

// Forward is a plain handler on a wildcard path: what it relays is chat's
// contract, published by chat.
func (r *Relay) Forward(w http.ResponseWriter, in *http.Request) {
	status, retryAfter, answer := r.relay(in)
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = response.Encode(w, answer)
}

type relayed = response.Envelope[json.RawMessage]

func refused(err *errors.AppError) (int, string, relayed) {
	return err.HTTPStatus, "", relayed{Code: err.Code, Message: err.Message}
}

func (r *Relay) relay(in *http.Request) (status int, retryAfter string, answer relayed) {
	token := middleware.GetAccessToken(in.Context())
	if token == "" {
		return refused(errors.ErrUnauthorized())
	}
	if r.baseURL == "" {
		return refused(errors.ErrChatUnavailable())
	}
	// chat's process also serves internal routes such as /trust/callback.
	rest := in.PathValue("path")
	if rest == "" || strings.Contains(rest, "..") || strings.ContainsAny(rest, "?#\\") {
		return refused(errors.ErrNotFound(""))
	}
	query, err := url.ParseQuery(in.URL.RawQuery)
	if err != nil {
		return refused(errors.ErrBadRequest(""))
	}
	// useApi appends both to every request.
	query.Del("content_limit")
	query.Del("include_empty")
	target := r.baseURL + (&url.URL{Path: "/v2/chat/" + rest}).EscapedPath()
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, in.Body, requestLimit))
	if err != nil {
		return refused(errors.New(41300, "请求体过大", http.StatusRequestEntityTooLarge))
	}

	req, err := http.NewRequestWithContext(in.Context(), in.Method, target, bytes.NewReader(body))
	if err != nil {
		return refused(errors.ErrBadRequest(""))
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if ct := in.Header.Get("Content-Type"); ct != "" && len(body) > 0 {
		req.Header.Set("Content-Type", ct)
	}
	if key := in.Header.Get("Idempotency-Key"); key != "" {
		req.Header.Set("Idempotency-Key", key)
	}

	resp, err := r.http.Do(req)
	if err != nil {
		slog.Warn("chat relay failed", "path", rest, "error", err)
		return refused(errors.ErrChatUnavailable())
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit))
	if err != nil {
		return refused(errors.ErrChatUnavailable())
	}

	if resp.StatusCode >= 300 {
		return resp.StatusCode, resp.Header.Get("Retry-After"), translateProblem(resp.StatusCode, raw)
	}
	answer = relayed{Message: "OK"}
	if json.Valid(raw) {
		answer.Data = raw
	}
	// A 204 cannot carry the envelope: the browser drops the body and the page
	// reads undefined, which is how letmoe's 接受 button broke.
	if resp.StatusCode == http.StatusNoContent {
		return http.StatusOK, "", answer
	}
	return resp.StatusCode, "", answer
}

func translateProblem(status int, raw []byte) relayed {
	var p struct {
		Code string `json:"code"`
	}
	if !json.Valid(raw) || json.Unmarshal(raw, &p) != nil {
		if status >= 500 {
			down := errors.ErrChatUnavailable()
			return relayed{Code: down.Code, Message: down.Message}
		}
		return relayed{Code: status * 100, Message: "私信请求失败"}
	}
	var mapped *errors.AppError
	switch {
	case p.Code == "SCOPE_REQUIRED":
		mapped = errors.ErrChatScopeMissing()
	case status == http.StatusUnauthorized:
		mapped = errors.ErrAuthExpired()
	case status >= 500:
		mapped = errors.ErrChatUnavailable()
	default:
		msg, ok := problemMessages[p.Code]
		if !ok {
			msg = "私信请求失败"
		}
		mapped = errors.New(status*100, msg, status)
	}
	return relayed{Code: mapped.Code, Message: mapped.Message, Data: raw}
}
