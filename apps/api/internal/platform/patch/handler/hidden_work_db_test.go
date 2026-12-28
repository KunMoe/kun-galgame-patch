package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	"kun-galgame-patch-api/internal/platform/browse"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	messageRepo "kun-galgame-patch-api/internal/platform/message/repository"
	"kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/internal/platform/patch/service"
	"kun-galgame-patch-api/internal/testutil"
	"kun-galgame-patch-api/pkg/catalogv2/catalogv2test"
)

const (
	hiddenUser   = 1499999931
	adultWork    = 1499999931
	unpostedWork = 1499999932
	outageWork   = 1499999933
	missedWork   = 1499999934
)

func TestAPageSaysWhyItCannotBeShown(t *testing.T) {
	db := testdb.Open(t)
	clean := func() {
		testdb.Exec(t, db, `DELETE FROM patch_resource WHERE id BETWEEN $1 AND $2`, adultWork, missedWork)
		testdb.Exec(t, db, `DELETE FROM patch WHERE id BETWEEN $1 AND $2`, adultWork, missedWork)
		testdb.Exec(t, db, `DELETE FROM "user" WHERE id = $1`, hiddenUser)
	}
	clean()
	t.Cleanup(clean)
	testdb.Exec(t, db, `INSERT INTO "user" (id, updated) VALUES ($1, now())`, hiddenUser)
	for _, id := range []int{adultWork, outageWork} {
		testdb.Exec(t, db, `INSERT INTO patch (id, vndb_id, user_id, updated) VALUES ($1, $2, $3, now())`,
			id, fmt.Sprintf("v-hidden-%d", id), hiddenUser)
		testdb.Exec(t, db, `INSERT INTO patch_resource (id, storage, user_id, galgame_id, updated) VALUES ($1, 'user', $2, $1, now())`,
			id, hiddenUser)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		work := func(id int) string {
			return fmt.Sprintf(`{"object":"work","id":"%d","display_name":"x","content_limit":"nsfw"}`, id)
		}
		asked := r.URL.Query().Get("ids") + r.URL.Path
		about := func(id int) bool { return strings.Contains(asked, strconv.Itoa(id)) }
		switch {
		case about(outageWork):
			w.WriteHeader(http.StatusBadGateway)
		case r.URL.Path == "/v2/catalog/works" && about(missedWork):
			_, _ = fmt.Fprint(w, `{"object":"list","items":[]}`)
		case r.URL.Path == "/v2/catalog/works":
			id := adultWork
			if about(unpostedWork) {
				id = unpostedWork
			}
			_, _ = fmt.Fprintf(w, `{"object":"list","items":[%s]}`, work(id))
		case about(adultWork):
			_, _ = fmt.Fprint(w, work(adultWork))
		case about(unpostedWork):
			_, _ = fmt.Fprint(w, work(unpostedWork))
		default:
			catalogv2test.Problem(w, r, "NOT_FOUND", "No work with this id.", nil)
		}
	}))
	t.Cleanup(srv.Close)

	patches := repository.New(db)
	gal := galgameClient.NewWithKey(srv.URL, appKey)
	app := testutil.NewTestApp(t)
	New(service.New(patches, nil, messageRepo.New(db), nil, gal, nil, nil, nil, nil), gal, nil, nil, nil).Register(app.Router)
	browse.NewHandler(db, patches, gal, nil, nil, nil, nil).Register(app.Router)

	for _, tc := range []struct {
		name, path   string
		status, code int
		data         any
	}{
		{"an adult work names itself", "/patch/1499999931", 404, 40410, map[string]any{"galgame_id": float64(adultWork)}},
		{"so does its detail", "/patch/1499999931/detail", 404, 40410, map[string]any{"galgame_id": float64(adultWork)}},
		{"so do its resources", "/patch/1499999931/resource", 404, 40410, map[string]any{"galgame_id": float64(adultWork)}},
		{"a resource names its game, not itself", "/resource/1499999931", 404, 40410, map[string]any{"galgame_id": float64(adultWork)}},
		{"a work with no page here", "/patch/1499999932", 404, 40410, map[string]any{"galgame_id": float64(unpostedWork)}},
		{"an outage is not a missing page", "/patch/1499999933", 503, 50320, nil},
		{"nor a missing detail", "/patch/1499999933/detail", 503, 50320, nil},
		{"nor a missing resource", "/resource/1499999933", 503, 50320, nil},
		{"a work nobody has", "/patch/1499999934", 404, 40400, nil},
		{"a resource nobody has", "/resource/1499999934", 404, 40400, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := app.Test(httptest.NewRequest(http.MethodGet, tc.path, nil))
			got := testutil.ParseResponse(t, resp)
			if resp.StatusCode != tc.status || got.Code != tc.code || fmt.Sprint(got.Data) != fmt.Sprint(tc.data) {
				t.Errorf("answered %d %+v, want %d %d %v", resp.StatusCode, got, tc.status, tc.code, tc.data)
			}
		})
	}

	t.Run("a reader who opened adult works is shown it", func(t *testing.T) {
		for _, path := range []string{"/patch/1499999931", "/resource/1499999931"} {
			resp := app.Test(httptest.NewRequest(http.MethodGet, path+"?content_limit=all", nil))
			if got := testutil.ParseResponse(t, resp); got.Code != 0 {
				t.Errorf("%s answered %+v", path, got)
			}
		}
	})
}
