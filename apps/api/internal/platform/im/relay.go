package im

import (
	"encoding/json"
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/relay"
	"kun-galgame-patch-api/pkg/errors"
)

// Relay forwards /api/v1/im/* to chat's /v2/chat/* as the signed-in user. moyu
// keeps no copy of any message.
type Relay struct{ chat relay.Service }

func NewRelay(origin string) *Relay {
	return &Relay{relay.Service{
		Name: "chat", Origin: origin, Prefix: "/v2/chat/",
		Client: &http.Client{Timeout: 30 * time.Second},
		Down:   errors.ErrChatUnavailable(),
	}}
}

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
	r.chat.Forward(w, in, in.PathValue("path"), problem)
}

func problem(status int, raw []byte) (int, relay.Answer) {
	return status, translateProblem(status, raw)
}

func translateProblem(status int, raw []byte) relay.Answer {
	var p struct {
		Code string `json:"code"`
	}
	if !json.Valid(raw) || json.Unmarshal(raw, &p) != nil {
		if status >= 500 {
			down := errors.ErrChatUnavailable()
			return relay.Answer{Code: down.Code, Message: down.Message}
		}
		return relay.Answer{Code: status * 100, Message: "私信请求失败"}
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
	return relay.Answer{Code: mapped.Code, Message: mapped.Message, Data: raw}
}
