package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
)

type seenRequest struct {
	method, path, query, auth, ip, idempotency, lastEvent, contentType, body string
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func relayApp(t *testing.T, upstream http.HandlerFunc, token string) (*fiber.App, *seenRequest) {
	t.Helper()
	seen := &seenRequest{}
	base := ""
	if upstream != nil {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			*seen = seenRequest{
				r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"),
				r.Header.Get("CF-Connecting-IP"), r.Header.Get("Idempotency-Key"),
				r.Header.Get("Last-Event-ID"), r.Header.Get("Content-Type"), string(b),
			}
			upstream(w, r)
		}))
		t.Cleanup(srv.Close)
		base = srv.URL + "/"
	}
	r := NewRelay(base)
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		if token != "" {
			c.Locals("oauth_access_token", token)
		}
		return c.Next()
	})
	app.Get("/api/v1/agent/runs/:id/stream", r.Stream)
	app.Get("/api/v1/agent/uploads/:id", r.Upload)
	for _, m := range []string{fiber.MethodGet, fiber.MethodPost, fiber.MethodPut, fiber.MethodPatch, fiber.MethodDelete} {
		app.Add([]string{m}, "/api/v1/agent/*", r.Forward)
	}
	return app, seen
}

func do(t *testing.T, app *fiber.App, method, path, body string) (*http.Response, envelope) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var env envelope
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &env)
	return resp, env
}

func TestRelayCarriesTokenIPAndIdempotencyKey(t *testing.T) {
	app, seen := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"run_id":"r1","user_message_id":"3","assistant_message_id":"4"}`))
	}, "user-token")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/conversations/42/messages", strings.NewReader(`{"parts":[{"type":"text","text":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "k-1")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var env envelope
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode != http.StatusAccepted || env.Code != 0 || !strings.Contains(string(env.Data), `"run_id":"r1"`) {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	if seen.path != "/v2/agent/conversations/42/messages" || seen.auth != "Bearer user-token" || seen.idempotency != "k-1" || seen.ip == "" {
		t.Fatalf("upstream saw %+v", seen)
	}
	if seen.body != `{"parts":[{"type":"text","text":"hi"}]}` || seen.contentType != "application/json" {
		t.Fatalf("upstream saw %+v", seen)
	}
}

// A 204 cannot carry the envelope: the browser drops the body and useApi reads
// undefined.
func TestRelayAnswersNoContentWithAnEnvelope(t *testing.T) {
	app, seen := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, "user-token")
	resp, env := do(t, app, http.MethodPut, "/api/v1/agent/messages/119/feedback", `{"rating":"up"}`)
	if resp.StatusCode != http.StatusOK || env.Code != 0 {
		t.Fatalf("status %d env %+v", resp.StatusCode, env)
	}
	if seen.method != http.MethodPut || seen.path != "/v2/agent/messages/119/feedback" || seen.body != `{"rating":"up"}` {
		t.Fatalf("upstream saw %+v", seen)
	}
}

func TestRelayPassesMultipartThrough(t *testing.T) {
	app, seen := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"u1","kind":"image"}`))
	}, "user-token")
	body := "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.png\"\r\nContent-Type: image/png\r\n\r\nPNG\r\n--b--\r\n"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/uploads", strings.NewReader(body))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated || seen.path != "/v2/agent/uploads" || seen.body != body || seen.contentType != "multipart/form-data; boundary=b" {
		t.Fatalf("status %d, upstream saw %+v", resp.StatusCode, seen)
	}
}

func TestRelayDropsTheQueryUseApiAppends(t *testing.T) {
	app, seen := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":null}`))
	}, "user-token")
	resp, env := do(t, app, http.MethodGet, "/api/v1/agent/conversations?limit=30&q=%E5%82%AC%E6%B3%AA&content_limit=sfw&include_empty=true&exclude_tag_ids=3", "")
	if resp.StatusCode != http.StatusOK || env.Code != 0 {
		t.Fatalf("status %d env %+v", resp.StatusCode, env)
	}
	if seen.query != "limit=30&q=%E5%82%AC%E6%B3%AA" {
		t.Fatalf("query = %q", seen.query)
	}
}

func TestRelayTranslatesProblems(t *testing.T) {
	cases := []struct {
		status, wantStatus int
		problem            string
		code               int
		message            string
	}{
		{http.StatusPaymentRequired, 402, "FREE_UNITS_EXHAUSTED", 40200, "今天的免费次数已用完，明天再来吧"},
		{http.StatusConflict, 409, "RUN_ACTIVE", 40900, "上一条回复还在生成，请稍候"},
		{http.StatusRequestEntityTooLarge, 413, "FILE_TOO_LARGE", 41300, "文件超过本站上限"},
		{http.StatusForbidden, 403, "ASSISTANT_DISABLED", 40300, "本站的 AI 助手暂未开放"},
		{http.StatusBadGateway, 503, "CATALOG_UNAVAILABLE", 50331, "鲲 Galgame 论坛数据暂时检索不到，请稍后再试"},
		{http.StatusServiceUnavailable, 503, "", 50331, "AI 助手暂不可用，请稍后再试"},
		{http.StatusUnauthorized, 503, "INVALID_TOKEN", 50331, "AI 助手暂不可用，请稍后再试"},
		{http.StatusTeapot, 418, "SOMETHING_NEW", 41800, "AI 助手请求失败"},
	}
	for _, tc := range cases {
		app, _ := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"title":"x","status":0,"detail":"y","code":"` + tc.problem + `"}`))
		}, "user-token")
		resp, env := do(t, app, http.MethodGet, "/api/v1/agent/quota", "")
		if resp.StatusCode != tc.wantStatus || env.Code != tc.code || env.Message != tc.message {
			t.Fatalf("%d %s: status %d env %+v", tc.status, tc.problem, resp.StatusCode, env)
		}
		if !strings.Contains(string(env.Data), `"code":"`+tc.problem+`"`) {
			t.Fatalf("%s: problem dropped: %s", tc.problem, env.Data)
		}
	}
}

func TestUploadServesBytesSandboxed(t *testing.T) {
	app, seen := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = w.Write([]byte("RIFFwebp"))
	}, "user-token")
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/v1/agent/uploads/u1?content_limit=sfw", nil))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(raw) != "RIFFwebp" || resp.Header.Get("Content-Type") != "image/webp" {
		t.Fatalf("status %d type %q body %q", resp.StatusCode, resp.Header.Get("Content-Type"), raw)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers %v", resp.Header)
	}
	if seen.path != "/v2/agent/uploads/u1" || seen.query != "" || seen.auth != "Bearer user-token" {
		t.Fatalf("upstream saw %+v", seen)
	}
}

func TestStreamPassesFramesThrough(t *testing.T) {
	const frames = "id: 5\ndata: {\"type\":\"text-delta\",\"id\":\"t\",\"delta\":\"喵\"}\n\ndata: [DONE]\n\n"
	app, seen := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Vercel-Ai-Ui-Message-Stream", "v1")
		_, _ = w.Write([]byte(frames))
	}, "user-token")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/runs/r1/stream", nil)
	req.Header.Set("Last-Event-ID", "4")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(raw) != frames {
		t.Fatalf("status %d body %q", resp.StatusCode, raw)
	}
	if resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("X-Accel-Buffering") != "no" || resp.Header.Get("X-Vercel-Ai-Ui-Message-Stream") != "v1" {
		t.Fatalf("headers %v", resp.Header)
	}
	if seen.path != "/v2/agent/runs/r1/stream" || seen.lastEvent != "4" || seen.auth != "Bearer user-token" {
		t.Fatalf("upstream saw %+v", seen)
	}
}

func TestStreamKeepsNoContentAndProblems(t *testing.T) {
	done, _ := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, "user-token")
	resp, err := done.Test(httptest.NewRequest(http.MethodGet, "/api/v1/agent/runs/r1/stream", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("finished run: status %d", resp.StatusCode)
	}

	missing, _ := relayApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status":404,"code":"NOT_FOUND"}`))
	}, "user-token")
	if resp, env := do(t, missing, http.MethodGet, "/api/v1/agent/runs/r9/stream", ""); resp.StatusCode != http.StatusNotFound || env.Code != 40400 {
		t.Fatalf("missing run: status %d env %+v", resp.StatusCode, env)
	}
}

func TestRelayRefusesBeforeCallingUpstream(t *testing.T) {
	called := false
	app, _ := relayApp(t, func(w http.ResponseWriter, r *http.Request) { called = true }, "")
	for _, path := range []string{"/api/v1/agent/quota", "/api/v1/agent/runs/r1/stream", "/api/v1/agent/uploads/u1"} {
		if resp, env := do(t, app, http.MethodGet, path, ""); resp.StatusCode != http.StatusUnauthorized || env.Code != 40100 {
			t.Fatalf("%s signed out: status %d env %+v", path, resp.StatusCode, env)
		}
	}
	if resp, env := do(t, app, http.MethodDelete, "/api/v1/agent/conversations/1", ""); resp.StatusCode != http.StatusUnauthorized || env.Code != 40100 {
		t.Fatalf("delete signed out: status %d env %+v", resp.StatusCode, env)
	}
	if called {
		t.Fatal("upstream was called for a signed-out request")
	}

	signedIn, _ := relayApp(t, func(w http.ResponseWriter, r *http.Request) { called = true }, "user-token")
	for _, path := range []string{"/api/v1/agent/..%2Fadmin", "/api/v1/agent/a%3Fb"} {
		if resp, _ := do(t, signedIn, http.MethodGet, path, ""); resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
	}
	if called {
		t.Fatal("upstream was called for a traversal")
	}

	off, _ := relayApp(t, nil, "user-token")
	if resp, env := do(t, off, http.MethodGet, "/api/v1/agent/persona", ""); resp.StatusCode != http.StatusServiceUnavailable || env.Code != 50331 {
		t.Fatalf("unconfigured: status %d env %+v", resp.StatusCode, env)
	}
}
