package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/catalogv2/catalogv2test"
)

const (
	uploader = 1499999980
	popular  = 1499999981
	recent   = 1499999982
	adult    = 1499999983
	empty    = 1499999984
	deleted  = 1499999985
)

// The catalog answers every work it is asked for except the adult one to an sfw
// reader, and finds "樱" in the two sfw works, recent first.
func catalogFor(t *testing.T) *galgameClient.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/v2/catalog/works" {
			catalogv2test.Problem(w, r, "NOT_FOUND", "no such path", nil)
			return
		}
		ids := strings.Split(q.Get("ids"), ",")
		if q.Get("q") != "" {
			ids = []string{strconv.Itoa(recent), strconv.Itoa(popular)}
		}
		items := []map[string]any{}
		for _, id := range ids {
			if id == "" || id == strconv.Itoa(adult) && q.Get("content_limit") == "sfw" {
				continue
			}
			items = append(items, map[string]any{"object": "work", "id": id, "display_name": "作品" + id[len(id)-1:]})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "items": items, "total": len(items)})
	}))
	t.Cleanup(srv.Close)
	return galgameClient.NewWithKey(srv.URL, "nm_test_key")
}

func storeFixture(t *testing.T) *DBStore {
	t.Helper()
	db := testdb.Open(t)
	clean := func() {
		testdb.Exec(t, db, `DELETE FROM patch_resource WHERE user_id = $1`, uploader)
		testdb.Exec(t, db, `DELETE FROM patch WHERE id BETWEEN $1 AND $2`, popular, deleted)
		testdb.Exec(t, db, `DELETE FROM "user" WHERE id = $1`, uploader)
	}
	clean()
	t.Cleanup(clean)
	testdb.Exec(t, db, `INSERT INTO "user" (id, updated) VALUES ($1, now())`, uploader)
	page := `INSERT INTO patch (id, vndb_id, user_id, updated, download, resource_update_time, resource_count, type, language, platform, content_limit, catalog_deleted_at)
		VALUES ($1, $2, $3, now(), $4, $5::timestamptz, $6, $7::jsonb, '["zh-Hans"]', $8::jsonb, $9, $10::timestamptz)`
	testdb.Exec(t, db, page, popular, "v-tools-1", uploader, 900, "2026-01-01", 1, `["manual"]`, `["windows"]`, "sfw", nil)
	testdb.Exec(t, db, page, recent, "v-tools-2", uploader, 10, "2026-06-01", 2, `["ai", "save"]`, `["windows", "android"]`, nil, nil)
	testdb.Exec(t, db, page, adult, "v-tools-3", uploader, 500, "2026-05-01", 1, `["ai"]`, `["windows"]`, "nsfw", nil)
	testdb.Exec(t, db, page, empty, "v-tools-4", uploader, 0, "2026-07-01", 0, `[]`, `[]`, "sfw", nil)
	testdb.Exec(t, db, page, deleted, "v-tools-5", uploader, 999, "2026-08-01", 1, `["ai"]`, `["windows"]`, "sfw", "2026-08-02")
	resource := `INSERT INTO patch_resource (storage, name, model_name, localization_group_name, user_id, galgame_id, type, language, platform, download, status, update_time, updated)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, '["zh-Hans"]', '["windows"]', $8, $9, $10::timestamptz, now())`
	testdb.Exec(t, db, resource, "user", "人工汉化", "", "某汉化组", uploader, popular, `["manual"]`, 900, 0, "2026-01-01")
	testdb.Exec(t, db, resource, "user", "AI 汉化", "Sakura-14B", "", uploader, recent, `["ai"]`, 10, 0, "2026-06-01")
	testdb.Exec(t, db, resource, "user", "已隐藏", "Sakura-14B", "", uploader, recent, `["ai"]`, 77, 2, "2026-06-02")
	testdb.Exec(t, db, resource, "user", "成人", "Sakura-14B", "", uploader, adult, `["ai"]`, 500, 0, "2026-05-01")
	testdb.Exec(t, db, resource, "user", "已删除作品的", "Sakura-14B", "", uploader, deleted, `["ai"]`, 999, 0, "2026-08-01")
	return &DBStore{Patches: patchRepo.New(db), Catalog: catalogFor(t)}
}

func TestStoreGalgames(t *testing.T) {
	s := storeFixture(t)
	mine := []int{popular, recent, adult, empty, deleted}
	for _, tc := range []struct {
		name   string
		filter Filter
		want   []int
		total  int64
	}{
		{"newest patch first", Filter{IDs: mine, Sort: "updated", ContentLimit: "all"}, []int{recent, adult, popular}, 3},
		{"most downloaded first", Filter{IDs: mine, Sort: "downloads", ContentLimit: "all"}, []int{popular, adult, recent}, 3},
		{"a hiding reader", Filter{IDs: mine, Sort: "updated", ContentLimit: "sfw"}, []int{recent, popular}, 2},
		{"every narrowing holds at once", Filter{IDs: mine, Type: "ai", Platform: "android", Sort: "updated", ContentLimit: "all"}, []int{recent}, 1},
		{"a batch keeps its own order", Filter{IDs: []int{popular, 7, recent}, ContentLimit: "all"}, []int{popular, recent}, 2},
		{"a page cut short still counts them all", Filter{IDs: mine, Sort: "updated", ContentLimit: "all", Limit: 1}, []int{recent}, 3},
		{"a name keeps the catalog's order", Filter{Query: "樱", ContentLimit: "all"}, []int{recent, popular}, 2},
		{"a name within a batch", Filter{Query: "樱", IDs: []int{popular, adult}, ContentLimit: "all"}, []int{popular}, 1},
		{"a name outside the batch", Filter{Query: "樱", IDs: []int{adult}, ContentLimit: "all"}, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.filter.Limit == 0 {
				tc.filter.Limit = defaultLimit
			}
			got, total, err := s.Galgames(t.Context(), tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			var ids []int
			for _, g := range got {
				ids = append(ids, g.ID)
			}
			if !slices.Equal(ids, tc.want) || total != tc.total {
				t.Errorf("got %v of %d, want %v of %d", ids, total, tc.want, tc.total)
			}
		})
	}
}

func TestStoreGalgame(t *testing.T) {
	s := storeFixture(t)
	g, resources, err := s.Galgame(t.Context(), recent, "sfw")
	if err != nil || g == nil || g.Title != "作品2" || g.Downloads != 10 {
		t.Fatalf("galgame = %+v (%v)", g, err)
	}
	if len(resources) != 1 || resources[0].Name != "AI 汉化" || resources[0].Galgame != "作品2" {
		t.Errorf("resources = %+v, want the public one alone", resources)
	}
	for name, id := range map[string]int{"hidden from an sfw reader": adult, "deleted by the catalog": deleted, "not here": 7} {
		if g, _, err := s.Galgame(t.Context(), id, "sfw"); err != nil || g != nil {
			t.Errorf("%s: %+v (%v), want nothing", name, g, err)
		}
	}
}

func TestStoreResources(t *testing.T) {
	s := storeFixture(t)
	mine := []int{popular, recent, adult, empty, deleted}
	for _, tc := range []struct {
		name   string
		filter Filter
		want   []string
		total  int64
	}{
		{"public ones, newest first", Filter{IDs: mine, Sort: "updated", ContentLimit: "all"}, []string{"AI 汉化", "成人", "人工汉化"}, 3},
		{"a hiding reader", Filter{IDs: mine, Sort: "downloads", ContentLimit: "sfw"}, []string{"人工汉化", "AI 汉化"}, 2},
		{"by model, group or the work's name", Filter{IDs: mine, Query: "某汉化组", Type: "manual", Sort: "updated", ContentLimit: "all"}, []string{"人工汉化"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.filter.Limit = defaultLimit
			got, total, err := s.Resources(t.Context(), tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, r := range got {
				names = append(names, r.Name)
			}
			if !slices.Equal(names, tc.want) || total != tc.total {
				t.Errorf("got %v of %d, want %v of %d", names, total, tc.want, tc.total)
			}
		})
	}
}
