package browse_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/browse"
)

func TestHikariRetired(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/hikari?vndb_id=v63478", nil)
	req.Header.Set("Origin", "https://touchgal.ink")
	rec := httptest.NewRecorder()
	middleware.HikariCORS().Wrap(http.HandlerFunc(browse.HikariRetired)).ServeHTTP(rec, req)

	if rec.Code != http.StatusGone {
		t.Fatalf("status = %d, want 410; body=%s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://touchgal.ink" {
		t.Errorf("ACAO = %q, want the partner origin so its page can read the message", got)
	}
	var got struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Success || got.Data != nil || !strings.Contains(got.Message, "https://developer.nextmoe.dev") {
		t.Errorf("body = %+v, want the partners' old shape pointing at the developer platform", got)
	}
}
