package response

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"

	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/reqinfo"
	"kun-galgame-patch-api/pkg/upstream"
)

var serviceLabel = map[string]string{
	"catalog":   "鲲 Galgame 论坛数据服务",
	"community": "评论服务",
	"oauth":     "登录服务",
	"image":     "图片服务",
	"artifact":  "文件服务",
	"trust":     "举报服务",
	"store":     "商店服务",
}

var unavailableCode = map[string]int{
	"catalog":   50320,
	"community": 50321,
}

// Upstream is the answer to a failed call to a NextMoe service. msg is the wording for
// the kinds the reader can act on (NotFound, Conflict, Rejected); an empty msg
// takes a generic one. The upstream's detail is an English diagnostic, so it
// only reaches the log, together with its request id.
func Upstream(ctx context.Context, err error, msg string) *errors.AppError {
	if stderrors.Is(ctx.Err(), context.Canceled) {
		return errors.ErrReaderLeft()
	}
	e, _ := upstream.As(err)
	switch upstream.KindOf(err) {
	case upstream.NotFound:
		return errors.ErrNotFound(or(msg, "内容不存在或已被删除"))
	case upstream.Conflict:
		return errors.ErrConflict(or(msg, "内容已被修改，请刷新后重试"))
	case upstream.Rejected:
		status := http.StatusBadRequest
		if e != nil && (e.Status == http.StatusForbidden || e.Status == http.StatusUnprocessableEntity) {
			status = e.Status
		}
		return errors.New(status*100, or(msg, "请求未被接受"), status)
	case upstream.RateLimited:
		limited := errors.ErrTooManyRequests("操作过于频繁，请稍后再试")
		if e != nil {
			limited.RetryAfter = e.RetryAfter
		}
		return limited
	case upstream.Unavailable:
		logUpstream(ctx, slog.LevelWarn, err, e)
		service := ""
		if e != nil {
			service = e.Service
		}
		code, ok := unavailableCode[service]
		if !ok {
			code = 50300
		}
		return errors.New(code, or(serviceLabel[service], "依赖服务")+"暂不可用，请稍后再试", http.StatusServiceUnavailable)
	default:
		logUpstream(ctx, slog.LevelError, err, e)
		return errors.ErrInternal("服务出错了，请稍后再试")
	}
}

func logUpstream(ctx context.Context, level slog.Level, err error, e *upstream.Error) {
	req := reqinfo.From(ctx)
	attrs := []any{"method", req.Method, "path", req.Path, "error", err}
	if e != nil {
		attrs = append(attrs, "service", e.Service, "op", e.Op, "status", e.Status,
			"code", e.Code, "request_id", e.RequestID)
	}
	slog.Log(ctx, level, "upstream call failed", attrs...)
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
