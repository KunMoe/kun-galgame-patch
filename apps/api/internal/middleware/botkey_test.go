package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/testutil"
)

func TestBotKey(t *testing.T) {
	ta := testutil.NewTestApp(t)
	httpapi.Post(ta.Bot("secret"), "/bot/x", "", whoami)
	for _, c := range []struct {
		name   string
		header string
		code   int
	}{
		{"missing", "", http.StatusUnauthorized},
		{"wrong", "Bearer other", http.StatusUnauthorized},
		{"ok", "Bearer secret", http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, "/bot/x", nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		if resp := ta.Test(req); resp.StatusCode != c.code {
			t.Errorf("%s: status %d, want %d", c.name, resp.StatusCode, c.code)
		}
	}
}
