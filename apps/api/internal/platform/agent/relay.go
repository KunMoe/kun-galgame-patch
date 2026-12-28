// Package agent puts NextMoe's AI assistant (AI 帮找) on this site.
package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/infrastructure/relay"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

// Relay forwards /api/v1/agent/* to the assistant at /v2/agent/* as the
// signed-in user. infra resolves the site from the token's client, so moyu's
// conversations, memories and persona are its own; moyu stores none of them.
type Relay struct {
	agent  relay.Service
	stream *http.Client

	closing context.Context
	close   context.CancelFunc
}

func NewRelay(origin string) *Relay {
	closing, cancel := context.WithCancel(context.Background())
	return &Relay{
		agent: relay.Service{
			Name: "agent", Origin: origin, Prefix: "/v2/agent/",
			Client: &http.Client{Timeout: 30 * time.Second},
			Down:   errDown,
		},
		stream: &http.Client{Transport: &http.Transport{
			ResponseHeaderTimeout: 30 * time.Second,
			DisableCompression:    true,
		}},
		closing: closing, close: cancel,
	}
}

func (r *Relay) Configured() bool { return r.agent.Origin != "" }

// CloseStreams ends every open stream, so that a shutdown does not wait for an
// answer still being written. The browser resumes it from Last-Event-ID.
func (r *Relay) CloseStreams() { r.close() }

type mux interface {
	Handle(pattern string, h http.Handler)
}

func (r *Relay) Mount(m mux, guard *middleware.Guard) {
	const prefix = httpapi.Prefix + "/agent/"
	m.Handle("GET "+prefix+"runs/{id}/stream", guard.UserHTTP(http.HandlerFunc(r.Stream)))
	m.Handle("GET "+prefix+"uploads/{id}", guard.UserHTTP(http.HandlerFunc(r.Upload)))
	m.Handle(prefix+"{path...}", guard.UserHTTP(http.HandlerFunc(r.Forward)))
}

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

func (r *Relay) Forward(w http.ResponseWriter, in *http.Request) {
	r.agent.Forward(w, in, in.PathValue("path"), problem)
}

// An attachment is the user's own bytes served from this origin, so it is
// sandboxed: an image type the settings center later allows (svg) must not run
// script here.
func (r *Relay) Upload(w http.ResponseWriter, in *http.Request) {
	resp := r.open(w, in, in.Context(), r.agent.Client, "uploads/"+in.PathValue("id"), "*/*")
	if resp == nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	h := w.Header()
	h.Set("Content-Type", resp.Header.Get("Content-Type"))
	h.Set("Cache-Control", resp.Header.Get("Cache-Control"))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// Stream passes a run's events through as they come. The run itself outlives
// this request: a browser that drops the stream picks it up again.
func (r *Relay) Stream(w http.ResponseWriter, in *http.Request) {
	ctx, cancel := context.WithCancel(in.Context())
	defer cancel()
	defer context.AfterFunc(r.closing, cancel)()

	resp := r.open(w, in, ctx, r.stream, "runs/"+in.PathValue("id")+"/stream", "text/event-stream")
	if resp == nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNoContent {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	h.Set("X-Vercel-Ai-Ui-Message-Stream", resp.Header.Get("X-Vercel-Ai-Ui-Message-Stream"))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(flushing{w, http.NewResponseController(w)}, resp.Body)
}

type flushing struct {
	io.Writer
	out *http.ResponseController
}

func (f flushing) Write(b []byte) (int, error) {
	n, err := f.Writer.Write(b)
	if err != nil {
		return n, err
	}
	return n, f.out.Flush()
}

// open is nil once w has been answered: a refusal here, there, or no service.
func (r *Relay) open(w http.ResponseWriter, in *http.Request, ctx context.Context, client *http.Client, path, accept string) *http.Response {
	req, refused := r.agent.Request(ctx, in, path)
	if refused != nil {
		response.Write(w, refused)
		return nil
	}
	req.Header.Set("Accept", accept)
	if last := in.Header.Get("Last-Event-ID"); last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	resp := r.agent.Do(w, client, req)
	if resp == nil {
		return nil
	}
	if resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		r.agent.Refuse(w, resp, problem)
		return nil
	}
	return resp
}

// moyu's session middleware has already refreshed the token, so an agent 401
// is agent's problem, not a dead session: answering 40100/40101 would make
// useApi log a signed-in reader out.
func problem(status int, raw []byte) (int, relay.Answer) {
	var p struct {
		Code string `json:"code"`
	}
	answer := relay.Answer{Code: status * 100, Message: "AI 助手请求失败"}
	if json.Unmarshal(raw, &p) == nil {
		answer.Data = raw
	}
	if status >= 500 || status == http.StatusUnauthorized {
		status, answer.Code, answer.Message = errDown.HTTPStatus, errDown.Code, errDown.Message
	}
	if words, ok := problemMessages[p.Code]; ok {
		answer.Message = words
	}
	return status, answer
}
