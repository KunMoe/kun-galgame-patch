package agent

import (
	"bufio"
	"bytes"
	"context"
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

	"github.com/gofiber/fiber/v3"
)

// Relay forwards /api/v1/agent/* to NextMoe's assistant at /v2/agent/* as the
// signed-in user. infra resolves the site from the token's client, so moyu's
// conversations, memories and persona are its own; moyu stores none of them.
type Relay struct {
	baseURL string
	http    *http.Client
	stream  *http.Client
}

func NewRelay(baseURL string) *Relay {
	return &Relay{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 30 * time.Second},
		stream: &http.Client{Transport: &http.Transport{
			ResponseHeaderTimeout: 30 * time.Second,
			DisableCompression:    true,
		}},
	}
}

const (
	responseLimit = 4 << 20
	uploadLimit   = 16 << 20
)

var errDown = errors.New(50331, "AI 助手暂不可用，请稍后再试", http.StatusServiceUnavailable)

var problemMessages = map[string]string{
	"ASSISTANT_DISABLED":        "本站的 AI 助手暂未开放",
	"CLIENT_NOT_BOUND":          "本站的 AI 助手暂未开放",
	"FREE_UNITS_EXHAUSTED":      "今天的免费次数已用完，明天再来吧",
	"INSUFFICIENT_MOEMOEPOINTS": "今天的免费次数已用完，NextMoe 萌萌点也不足",
	"RUN_ACTIVE":                "上一条回复还在生成，请稍候",
	"IDEMPOTENCY_KEY_REUSED":    "这条消息已经发出过了，刷新后再试",
	"BAD_PARENT":                "要接着回复的消息不在这个对话里",
	"NOT_REGENERABLE":           "这条消息不能重新生成",
	"EMPTY_MESSAGE":             "消息不能为空",
	"UNSUPPORTED_ATTACHMENT":    "这种文件不能上传",
	"FILE_TOO_LARGE":            "文件超过本站上限",
	"UNREADABLE_FILE":           "文件读不出来：文本需要是 UTF-8，扫描件文档没有可读的文字",
	"BAD_UPLOAD":                "附件已失效，请重新上传",
	"TOO_MANY_FILES":            "文件太多了，删掉几个再发",
	"INPUT_TOO_LONG":            "内容太长了，删减一些再发吧",
	"RATE_LIMITED":              "操作太频繁，请稍后再试",
	"CATALOG_UNAVAILABLE":       "鲲 Galgame 论坛数据暂时检索不到，请稍后再试",
	"MEMORY_FULL":               "记忆已满，先删掉几条再添加",
	"NOT_FOUND":                 "对话不存在",
	"INVALID_REQUEST":           "请求内容不符合要求",
}

func (r *Relay) upstream(c fiber.Ctx, ctx context.Context, rest string) (*http.Request, *errors.AppError) {
	token := middleware.GetAccessToken(c)
	if token == "" {
		return nil, errors.ErrUnauthorized()
	}
	if r.baseURL == "" {
		return nil, errDown
	}
	if plain, err := url.PathUnescape(rest); err != nil || plain == "" ||
		strings.Contains(plain, "..") || strings.ContainsAny(plain, "?#\\") {
		return nil, errors.ErrNotFound("")
	}
	query, err := url.ParseQuery(string(c.Request().URI().QueryString()))
	if err != nil {
		return nil, errors.ErrBadRequest("")
	}
	// useApi appends these to every request.
	for _, k := range []string{"content_limit", "include_empty", "exclude_tag_trees", "exclude_tag_ids"} {
		query.Del(k)
	}
	target := r.baseURL + "/v2/agent/" + rest
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, c.Method(), target, bytes.NewReader(bytes.Clone(c.Body())))
	if err != nil {
		return nil, errors.ErrBadRequest("")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	// agent trusts this header only from a private peer, which this relay is.
	req.Header.Set("CF-Connecting-IP", c.IP())
	if ct := c.Get(fiber.HeaderContentType); ct != "" && len(c.Body()) > 0 {
		req.Header.Set("Content-Type", ct)
	}
	if key := c.Get("Idempotency-Key"); key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return req, nil
}

func (r *Relay) Forward(c fiber.Ctx) error {
	req, appErr := r.upstream(c, c.Context(), c.Params("*"))
	if appErr != nil {
		return response.Error(c, appErr)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := r.http.Do(req)
	if err != nil {
		slog.Warn("agent relay failed", "path", req.URL.Path, "error", err)
		return response.Error(c, errDown)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit))
	if err != nil {
		return response.Error(c, errDown)
	}
	if resp.StatusCode < 300 {
		env := response.Response{Code: 0, Message: "OK"}
		if json.Valid(raw) {
			env.Data = json.RawMessage(raw)
		}
		status := resp.StatusCode
		if status == http.StatusNoContent {
			status = http.StatusOK
		}
		return c.Status(status).JSON(env)
	}
	return problem(c, resp, raw)
}

// An attachment is the user's own bytes served from this origin, so it is
// sandboxed: an image type the settings center later allows (svg) must not run
// script here.
func (r *Relay) Upload(c fiber.Ctx) error {
	req, appErr := r.upstream(c, c.Context(), "uploads/"+url.PathEscape(c.Params("id")))
	if appErr != nil {
		return response.Error(c, appErr)
	}
	resp, err := r.http.Do(req)
	if err != nil {
		slog.Warn("agent upload relay failed", "id", c.Params("id"), "error", err)
		return response.Error(c, errDown)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, uploadLimit))
	if err != nil {
		return response.Error(c, errDown)
	}
	if resp.StatusCode >= 300 {
		return problem(c, resp, raw)
	}
	c.Set(fiber.HeaderContentType, resp.Header.Get("Content-Type"))
	c.Set(fiber.HeaderCacheControl, resp.Header.Get("Cache-Control"))
	c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
	c.Set(fiber.HeaderContentSecurityPolicy, "sandbox; default-src 'none'; img-src 'self'")
	return c.Status(resp.StatusCode).Send(raw)
}

// The run outlives this request: the upstream read has its own context and
// ends only when the browser goes away or the run finishes, and the browser
// picks a dropped stream back up through Last-Event-ID.
func (r *Relay) Stream(c fiber.Ctx) error {
	ctx, cancel := context.WithCancel(context.Background())
	req, appErr := r.upstream(c, ctx, "runs/"+url.PathEscape(c.Params("id"))+"/stream")
	if appErr != nil {
		cancel()
		return response.Error(c, appErr)
	}
	req.Header.Set("Accept", "text/event-stream")
	if last := c.Get("Last-Event-ID"); last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	resp, err := r.stream.Do(req)
	if err != nil {
		cancel()
		slog.Warn("agent stream relay failed", "run", c.Params("id"), "error", err)
		return response.Error(c, errDown)
	}
	if resp.StatusCode == http.StatusNoContent {
		resp.Body.Close()
		cancel()
		return c.SendStatus(http.StatusNoContent)
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseLimit))
		resp.Body.Close()
		cancel()
		return problem(c, resp, raw)
	}
	c.Set(fiber.HeaderContentType, "text/event-stream")
	c.Set(fiber.HeaderCacheControl, "no-cache, no-transform")
	c.Set("X-Accel-Buffering", "no")
	c.Set("X-Vercel-Ai-Ui-Message-Stream", resp.Header.Get("X-Vercel-Ai-Ui-Message-Stream"))
	return c.SendStreamWriter(func(w *bufio.Writer) {
		defer cancel()
		defer resp.Body.Close()
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
				if werr := w.Flush(); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	})
}

// moyu's session middleware has already refreshed the token, so an agent 401
// is agent's problem, not a dead session: answering 40100/40101 would make
// useApi log a signed-in reader out.
func problem(c fiber.Ctx, resp *http.Response, raw []byte) error {
	if ra := resp.Header.Get("Retry-After"); ra != "" {
		c.Set("Retry-After", ra)
	}
	var p struct {
		Code string `json:"code"`
	}
	var data any
	if json.Valid(raw) {
		data = json.RawMessage(raw)
		_ = json.Unmarshal(raw, &p)
	}
	status, code, msg := resp.StatusCode, resp.StatusCode*100, "AI 助手请求失败"
	if status >= 500 || status == http.StatusUnauthorized {
		status, code, msg = errDown.HTTPStatus, errDown.Code, errDown.Message
	}
	if m, ok := problemMessages[p.Code]; ok {
		msg = m
	}
	return c.Status(status).JSON(response.Response{Code: code, Message: msg, Data: data})
}
