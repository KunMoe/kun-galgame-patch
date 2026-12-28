package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/agent"
	faceHandler "kun-galgame-patch-api/internal/platform/face/handler"
	"kun-galgame-patch-api/internal/platform/im"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/perm"

	"github.com/danielgtaylor/huma/v2"
)

// bare is the whole router over handlers with nothing behind them, which is
// enough for every request that must be answered before one is reached.
func bare() http.Handler {
	return newHandler(config.CORSConfig{AllowOrigins: "https://www.moyu.moe"}, middleware.NewGuard(nil, config.OAuthConfig{}),
		domains{bot: &botLane{key: "secret"}}, faceHandler.New(nil), im.NewRelay(""), agent.NewRelay(""), &middleware.Traffic{})
}

func TestRefusals(t *testing.T) {
	h := bare()
	for _, tc := range []struct {
		name, method, path string
		status             int
		code               any
	}{
		{"unrouted path", "GET", "/api/v1/getGameList", 404, float64(40400)},
		{"wrong method", "POST", "/api/v1/search", 405, float64(40500)},
		{"face keeps problem+json", "GET", "/v2/moyu/nope", 404, "NOT_FOUND"},
		{"face wrong method", "POST", "/v2/moyu/patches", 405, "METHOD_NOT_ALLOWED"},
		{"the catalog's lists were never this site's", "GET", "/api/v1/tag", 404, float64(40400)},
		{"nor its search", "GET", "/api/v1/engine", 404, float64(40400)},
		{"a session route without a session", "GET", "/api/v1/message", 401, float64(40100)},
		{"the relay without a session", "GET", "/api/v1/im/state", 401, float64(40100)},
		{"the assistant without a session", "GET", "/api/v1/agent/quota", 401, float64(40100)},
		{"its stream without a session", "GET", "/api/v1/agent/runs/r1/stream", 401, float64(40100)},
		{"the bot lane without its key", "POST", "/api/v1/bot/upload/init", 401, float64(40100)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			var body struct {
				Code any `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != tc.status || body.Code != tc.code {
				t.Fatalf("got %d %s, want %d with code %v", rec.Code, rec.Body, tc.status, tc.code)
			}
			problem := strings.HasPrefix(tc.path, "/v2/")
			if ct := rec.Header().Get("Content-Type"); (ct == "application/problem+json") != problem {
				t.Errorf("Content-Type = %q", ct)
			}
		})
	}
}

func TestFaceFileRouteNeedsTheFilesScope(t *testing.T) {
	h := bare()
	for _, tc := range []struct {
		name, scopes string
		status       int
		code         string
	}{
		{"no scopes header", "", 403, "SCOPE_REQUIRED"},
		{"other scopes only", "catalog:read", 403, "SCOPE_REQUIRED"},
		{"a longer scope with the same prefix", "catalog:read moyu:filesystem", 403, "SCOPE_REQUIRED"},
		// A malformed id is refused before the service is reached, so a 400
		// here proves the scope check let the request through.
		{"granted", "catalog:read moyu:files", 400, "INVALID_PARAMETER"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/v2/moyu/resources/abc/file", nil)
			if tc.scopes != "" {
				req.Header.Set("X-NextMoe-Scopes", tc.scopes)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var p struct{ Code string }
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != tc.status || p.Code != tc.code {
				t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body, tc.status, tc.code)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
				t.Errorf("Cache-Control = %q, want private, no-store", cc)
			}
		})
	}
}

func operations(doc *huma.OpenAPI) map[string]*huma.Operation {
	ops := map[string]*huma.Operation{}
	for path, item := range doc.Paths {
		for method, op := range map[string]*huma.Operation{
			"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete,
		} {
			if op != nil {
				ops[method+" "+path] = op
			}
		}
	}
	return ops
}

func TestEveryAdminOperationNamesItsPermission(t *testing.T) {
	admin := 0
	for route, op := range operations(OpenAPI()) {
		if !strings.Contains(route, " /admin/") {
			continue
		}
		admin++
		named := false
		for _, p := range perm.Keys() {
			named = named || strings.Contains(op.Description, "`"+string(p)+"`")
		}
		if !named || len(op.Security) == 0 {
			t.Errorf("%s is behind the admin floor only; name the permission it needs", route)
		}
	}
	if admin == 0 {
		t.Fatal("no admin operation found")
	}
}

func TestTheCommittedDocumentIsCurrent(t *testing.T) {
	want, err := OpenAPI().YAML()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../openapi/site.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("apps/api/openapi/site.yaml is stale; run `make generate`")
	}
}
