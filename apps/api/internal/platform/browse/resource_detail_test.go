package browse

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/testutil"
)

func TestResourceDetailRejectsANonNumericIDBeforeTheDB(t *testing.T) {
	for _, id := range []string{"NaN", "undefined", "1%20OR%201=1", "0", "-3"} {
		t.Run(id, func(t *testing.T) {
			// db is nil on purpose: the guard has to answer before anything
			// touches the database, so a regression shows up as a panic, not a 404.
			h := NewHandler(nil, nil, nil, nil, nil, nil, nil)
			app := testutil.NewTestApp(t)
			h.Register(app.Router)

			req, _ := http.NewRequest(http.MethodGet, "http://localhost/resource/"+id, nil)
			resp := app.Test(req)
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)

			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body=%s)", resp.StatusCode, body)
			}
			if !strings.Contains(string(body), "id: ") {
				t.Errorf("body = %s, want it to name the bad id", body)
			}
		})
	}
}
