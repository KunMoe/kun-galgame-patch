package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/reqinfo"
)

func TestClientIPComesFromCloudflareThroughAPrivateProxy(t *testing.T) {
	for _, tc := range []struct{ peer, header, want string }{
		{"10.0.1.7", "203.0.113.9", "203.0.113.9"},
		{"10.0.1.7", "2001:db8::1", "2001:db8::1"},
		{"10.0.1.7", "", "10.0.1.7"},
		{"10.0.1.7", "not-an-ip", "10.0.1.7"},
		{"198.51.100.4", "203.0.113.9", "198.51.100.4"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = tc.peer + ":4000"
		if tc.header != "" {
			req.Header.Set("CF-Connecting-IP", tc.header)
		}
		var got string
		Request(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = reqinfo.From(r.Context()).IP
		})).ServeHTTP(httptest.NewRecorder(), req)
		if got != tc.want {
			t.Errorf("peer %s, CF-Connecting-IP %q: IP = %q, want %q", tc.peer, tc.header, got, tc.want)
		}
	}
}

func TestOnlyAReadEndsWithItsCaller(t *testing.T) {
	for method, ends := range map[string]bool{
		http.MethodGet: true, http.MethodHead: true,
		http.MethodPost: false, http.MethodPut: false, http.MethodPatch: false, http.MethodDelete: false,
	} {
		ctx, hangUp := context.WithCancel(t.Context())
		req := httptest.NewRequestWithContext(ctx, method, "/", nil)
		Request(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			hangUp()
			if ended := r.Context().Err() != nil; ended != ends {
				t.Errorf("%s: ended with its caller = %v, want %v", method, ended, ends)
			}
		})).ServeHTTP(httptest.NewRecorder(), req)
	}
}

func TestRecoverAnswersOnceAtMost(t *testing.T) {
	refuse := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		status  int
	}{
		"before the answer":  {func(http.ResponseWriter, *http.Request) { panic("boom") }, 500},
		"halfway through it": {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")); panic("boom") }, 200},
	} {
		rec := httptest.NewRecorder()
		Recover(refuse)(tc.handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", name, rec.Code, tc.status)
		}
	}
}

func TestSiteCORS(t *testing.T) {
	h := SiteCORS(config.CORSConfig{AllowOrigins: "https://www.moyu.moe, https://moyu.moe"}).Wrap(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, tc := range []struct {
		method, origin, allowed string
		status                  int
	}{
		{http.MethodGet, "https://moyu.moe", "https://moyu.moe", http.StatusTeapot},
		{http.MethodGet, "https://evil.example", "", http.StatusTeapot},
		{http.MethodOptions, "https://moyu.moe", "https://moyu.moe", http.StatusNoContent},
		{http.MethodOptions, "https://evil.example", "", http.StatusNoContent},
	} {
		req := httptest.NewRequest(tc.method, "/", nil)
		req.Header.Set("Origin", tc.origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.allowed || rec.Code != tc.status {
			t.Errorf("%s from %s: %d allowing %q, want %d allowing %q", tc.method, tc.origin, rec.Code, got, tc.status, tc.allowed)
		}
		if preflight := rec.Header().Get("Access-Control-Allow-Methods") != ""; preflight != (tc.method == http.MethodOptions && tc.allowed != "") {
			t.Errorf("%s from %s: Access-Control-Allow-Methods sent = %v", tc.method, tc.origin, preflight)
		}
	}
}
