package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/testutil"
	apperrors "kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type named struct {
	httpapi.PathID
	Body struct {
		Name  string   `json:"name" minLength:"1"`
		Notes []string `json:"notes" required:"false"`
	}
}

func fetch(t *testing.T, ta *testutil.TestApp, method, path, body string) (int, string) {
	t.Helper()
	resp := ta.Request(t, method, path, body, "")
	return resp.StatusCode, strings.TrimSpace(testutil.ReadBody(t, resp))
}

func TestEveryAnswerIsTheEnvelope(t *testing.T) {
	ta := testutil.NewTestApp(t)
	httpapi.Put(ta.Router, "/thing/{id}", "", func(_ context.Context, in *named) (*[]string, error) {
		switch in.Body.Name {
		case "worded":
			return nil, apperrors.ErrNotFound("没有")
		case "upstream":
			return nil, &upstream.Error{Service: "catalog", Kind: upstream.Unavailable}
		case "bug":
			return nil, errors.New("pq: secret table name")
		}
		return &in.Body.Notes, nil
	})
	httpapi.Delete(ta.Router, "/thing/{id}", "", func(context.Context, *httpapi.PathID) (httpapi.Message, error) {
		return "Deleted", nil
	})

	for _, tc := range []struct {
		name, method, path, body string
		status                   int
		want                     string
	}{
		{"a nil list is an empty one", "PUT", "/thing/1", `{"name":"x"}`, 200, `{"code":0,"message":"OK","data":[]}`},
		{"unknown fields are ignored", "PUT", "/thing/1", `{"name":"x","extra":1,"notes":["n"]}`, 200, `{"code":0,"message":"OK","data":["n"]}`},
		{"a write says so", "DELETE", "/thing/1", ``, 200, `{"code":0,"message":"Deleted","data":null}`},
		{"a refusal is worded by the handler", "PUT", "/thing/1", `{"name":"worded"}`, 404, `{"code":40400,"message":"没有","data":null}`},
		{"an outage names the service", "PUT", "/thing/1", `{"name":"upstream"}`, 503, `{"code":50320,"message":"鲲 Galgame 论坛数据服务暂不可用，请稍后再试","data":null}`},
		{"a bug keeps its detail to the log", "PUT", "/thing/1", `{"name":"bug"}`, 500, `{"code":50000,"message":"Internal server error","data":null}`},
		{"a bad id", "PUT", "/thing/0", `{"name":"x"}`, 400, `{"code":40000,"message":"id: expected number \u003e= 1","data":null}`},
		{"a missing field", "PUT", "/thing/1", `{}`, 400, `{"code":40000,"message":"expected required property name to be present","data":null}`},
		{"no body", "PUT", "/thing/1", ``, 400, `{"code":40000,"message":"request body is required","data":null}`},
		{"no such path", "GET", "/nothing", ``, 404, `{"code":40400,"message":"Not Found","data":null}`},
		{"no such method", "PATCH", "/thing/1", ``, 405, `{"code":40500,"message":"Method Not Allowed","data":null}`},
		{"a trailing slash is the same path", "DELETE", "/thing/1/", ``, 200, `{"code":0,"message":"Deleted","data":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := fetch(t, ta, tc.method, tc.path, tc.body)
			if status != tc.status || body != tc.want {
				t.Errorf("got %d %s\nwant %d %s", status, body, tc.status, tc.want)
			}
		})
	}
}

func TestSiblingLiteralsAndWildcardsAllRoute(t *testing.T) {
	ta := testutil.NewTestApp(t)
	for _, path := range []string{"/patch/{id}/comment", "/patch/comment/{id}", "/patch/resource/{id}/comment", "/patch/{id}/resource", "/patch/{id}"} {
		httpapi.Get(ta.Router, path, "", func(context.Context, *httpapi.PathID) (httpapi.Message, error) { return httpapi.Message(path), nil })
	}
	for path, want := range map[string]string{
		"/patch/7":                  "/patch/{id}",
		"/patch/7/comment":          "/patch/{id}/comment",
		"/patch/comment/7":          "/patch/comment/{id}",
		"/patch/resource/7/comment": "/patch/resource/{id}/comment",
		"/patch/7/resource":         "/patch/{id}/resource",
	} {
		resp := ta.Request(t, http.MethodGet, path, "", "")
		if got := testutil.ParseResponse(t, resp).Message; got != want {
			t.Errorf("%s reached %q, want %q", path, got, want)
		}
	}
}

func TestMovedOrAnswersEitherShape(t *testing.T) {
	type page struct {
		Works []int `json:"works"`
	}
	ta := testutil.NewTestApp(t)
	httpapi.Get(ta.Router, "/entry/{id}", "", func(_ context.Context, in *httpapi.PathID) (httpapi.MovedOr[*page], error) {
		if in.ID == 1 {
			return httpapi.MovedOr[*page]{MovedTo: 9}, nil
		}
		return httpapi.MovedOr[*page]{Value: &page{}}, nil
	})
	for path, want := range map[string]string{
		"/entry/1": `{"code":0,"message":"OK","data":{"moved_to":9}}`,
		"/entry/2": `{"code":0,"message":"OK","data":{"works":[]}}`,
	} {
		if _, body := fetch(t, ta, http.MethodGet, path, ""); body != want {
			t.Errorf("%s = %s, want %s", path, body, want)
		}
	}
}

type paging struct {
	Page int `query:"page"`
}

type unreadable struct{ paging }

func TestAnInputHumaWouldNotReadIsRefusedAtStartup(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("an unexported embedded struct registered; its parameters would be ignored in silence")
		}
	}()
	httpapi.Get(testutil.NewTestApp(t).Router, "/x", "", func(context.Context, *unreadable) (httpapi.Message, error) { return "", nil })
}

func TestAReaderWhoLeftIsNotAFault(t *testing.T) {
	ta := testutil.NewTestApp(t)
	outcomes := map[string]error{
		"/upstream": &upstream.Error{Service: "catalog", Kind: upstream.Unavailable, Cause: context.Canceled},
		"/worded":   apperrors.ErrInternal(""),
		"/bug":      fmt.Errorf("list works: %w", context.Canceled),
	}
	for path, err := range outcomes {
		httpapi.Get(ta.Router, path, "", func(ctx context.Context, _ *struct{}) (httpapi.Message, error) {
			if e, ok := errors.AsType[*upstream.Error](err); ok {
				return "", response.Upstream(ctx, e, "")
			}
			return "", err
		})
	}
	for path := range outcomes {
		gone, leave := context.WithCancel(t.Context())
		leave()
		if got := ta.Test(httptest.NewRequestWithContext(gone, http.MethodGet, path, nil)).StatusCode; got != apperrors.StatusReaderLeft {
			t.Errorf("%s answered a departed reader %d", path, got)
		}
		if got := ta.Test(httptest.NewRequest(http.MethodGet, path, nil)).StatusCode; got < http.StatusInternalServerError {
			t.Errorf("%s answered a waiting reader %d", path, got)
		}
	}
}

func TestRefusedShowsOnlyWhatTheServiceWorded(t *testing.T) {
	fault := &pgconn.PgError{Code: "22001", Message: "value too long for type character varying(17)"}
	outage := &upstream.Error{Service: "catalog", Kind: upstream.Unavailable}
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"the service's words":      {errors.New("只能编辑自己的资源"), http.StatusBadRequest},
		"a row that is not there":  {fmt.Errorf("load: %w", pgx.ErrNoRows), http.StatusNotFound},
		"an answer already worded": {apperrors.ErrForbidden(), http.StatusForbidden},
	} {
		refused, ok := errors.AsType[*apperrors.AppError](httpapi.Refused(tc.err, apperrors.ErrBadRequest))
		if !ok || refused.HTTPStatus != tc.want {
			t.Errorf("%s: %v, want a %d", name, refused, tc.want)
		}
	}
	for name, err := range map[string]error{"a database error": fmt.Errorf("加入失败: %w", fault), "an outage": outage, "a departed reader": context.Canceled} {
		if got := httpapi.Refused(err, apperrors.ErrBadRequest); !errors.Is(got, err) {
			t.Errorf("%s reached the reader as %v", name, got)
		}
	}
}

func TestTextTheDatabaseRefusesIsTheCallersFault(t *testing.T) {
	ta := testutil.NewTestApp(t)
	for path, code := range map[string]string{"/nul": "22021", "/jsonb-nul": "22P05", "/too-long": "22001"} {
		httpapi.Get(ta.Router, path, "", func(context.Context, *struct{}) (httpapi.Message, error) {
			return "", fmt.Errorf("search: %w", &pgconn.PgError{Code: code})
		})
	}
	for path, want := range map[string]int{"/nul": http.StatusBadRequest, "/jsonb-nul": http.StatusBadRequest, "/too-long": http.StatusInternalServerError} {
		if got := ta.Test(httptest.NewRequest(http.MethodGet, path, nil)).StatusCode; got != want {
			t.Errorf("%s answered %d, want %d", path, got, want)
		}
	}
}
