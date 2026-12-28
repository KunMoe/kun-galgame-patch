package errors

import (
	"net/http"
	"strconv"
	"time"
)

// AppError is a rejection on the wire: the same envelope a success travels in,
// with a non-zero code. huma writes it as it stands.
type AppError struct {
	Code       int           `json:"code" doc:"The site's error code"`
	Message    string        `json:"message" doc:"Shown to the reader as is"`
	Data       any           `json:"data" doc:"Null, except on a deleted or a hidden work"`
	HTTPStatus int           `json:"-"`
	RetryAfter time.Duration `json:"-"`
}

func (e *AppError) Error() string {
	return e.Message
}

func (e *AppError) GetStatus() int { return e.HTTPStatus }

func (e *AppError) GetHeaders() http.Header {
	h := http.Header{}
	if e.RetryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(int(e.RetryAfter.Seconds())))
	}
	return h
}

// ContentType keeps huma from labelling the envelope application/problem+json.
func (e *AppError) ContentType(string) string { return "application/json" }

// WithData is for a rejection that explains itself: a deleted work's page carries
// why and when catalog deleted it.
func (e *AppError) WithData(data any) *AppError {
	e.Data = data
	return e
}

func New(code int, message string, httpStatus int) *AppError {
	return &AppError{Code: code, Message: message, HTTPStatus: httpStatus}
}

func ErrUnauthorized() *AppError {
	return New(40100, "Please log in first", http.StatusUnauthorized)
}

func ErrAuthExpired() *AppError {
	return New(40101, "Session expired, please log in again", http.StatusUnauthorized)
}

func ErrForbidden() *AppError {
	return New(40300, "Insufficient permissions", http.StatusForbidden)
}

func ErrBadRequest(msg string) *AppError {
	if msg == "" {
		msg = "Invalid request parameters"
	}
	return New(40000, msg, http.StatusBadRequest)
}

func ErrNotFound(msg string) *AppError {
	if msg == "" {
		msg = "Resource not found"
	}
	return New(40400, msg, http.StatusNotFound)
}

func ErrValidation(msg string) *AppError {
	return New(42200, msg, http.StatusUnprocessableEntity)
}

// StatusReaderLeft is the answer to a reader who went away before there was one.
// Nobody receives it; it keeps their leaving out of the 5xx count.
const StatusReaderLeft = 499

func ErrReaderLeft() *AppError {
	return New(49900, "Client closed the request", StatusReaderLeft)
}

func ErrInternal(msg string) *AppError {
	if msg == "" {
		msg = "Internal server error"
	}
	return New(50000, msg, http.StatusInternalServerError)
}

func ErrGalgameNotFound(msg string) *AppError {
	if msg == "" {
		msg = "鲲 Galgame 论坛数据中没有这个游戏，请先提交新作"
	}
	return New(44001, msg, http.StatusBadRequest)
}

func ErrWorkDeleted() *AppError {
	return New(41001, "这部作品已被删除", http.StatusGone)
}

type hiddenWork struct {
	GalgameID int `json:"galgame_id"`
}

// ErrWorkHidden names the work, because what a reader confirms is a work and a
// resource's page does not carry its id.
func ErrWorkHidden(galgameID int) *AppError {
	return New(40410, "该内容含有成人向内容，已按您的内容设置隐藏", http.StatusNotFound).WithData(hiddenWork{galgameID})
}

func ErrAccountBanned(msg string) *AppError {
	if msg == "" {
		msg = "账号已被封禁，无法登录"
	}
	return New(10014, msg, http.StatusForbidden)
}

func ErrCatalogReauthRequired(msg string) *AppError {
	if msg == "" {
		msg = "登录凭证尚未包含鲲 Galgame 论坛数据的投稿权限，请退出登录后重新登录一次即可继续"
	}
	return New(40399, msg, http.StatusForbidden)
}

// Same 40399 the catalog scope gap uses, so the client's existing "log out and
// back in" handler covers this too — only the wording names the other scope.
func ErrPreferencesReauthRequired(msg string) *AppError {
	if msg == "" {
		msg = "登录凭证尚未包含内容偏好权限，请退出登录后重新登录一次即可继续"
	}
	return New(40399, msg, http.StatusForbidden)
}

// Deliberately NOT 40399: the cloud preference store is a convenience the site
// works without, so a session that cannot reach it degrades to the local cookie
// in silence instead of nagging the reader on every settings change.
func ErrPreferencesUnavailable(msg string) *AppError {
	if msg == "" {
		msg = "偏好云端同步暂不可用，当前设置仅保存在本机"
	}
	return New(40398, msg, http.StatusForbidden)
}

func ErrCatalogUnavailable(msg string) *AppError {
	if msg == "" {
		msg = "鲲 Galgame 论坛数据服务暂不可用，请稍后再试"
	}
	return New(50320, msg, http.StatusServiceUnavailable)
}

func ErrCommunityUnavailable(msg string) *AppError {
	if msg == "" {
		msg = "评论服务暂不可用，请稍后再试"
	}
	return New(50321, msg, http.StatusServiceUnavailable)
}

// Not 40399: the chat client starts on every page, and 40399's long toast would
// greet a pre-scope session on each one. The 私信 page asks for the re-login.
func ErrChatScopeMissing() *AppError {
	return New(40313, "本次登录未授予私信权限，请重新登录后再试", http.StatusForbidden)
}

func ErrChatUnavailable() *AppError {
	return New(50322, "私信服务暂不可用，请稍后再试", http.StatusServiceUnavailable)
}

func ErrPrivateChatMoved() *AppError {
	return New(41000, "私信已迁移到新版私信，请在「私信」页面继续聊天", http.StatusGone)
}

func ErrConflict(msg string) *AppError {
	return New(40900, msg, http.StatusConflict)
}

func ErrTooManyRequests(msg string) *AppError {
	if msg == "" {
		msg = "Too many requests, please try again later"
	}
	return New(42900, msg, http.StatusTooManyRequests)
}
