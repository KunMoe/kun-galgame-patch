package repository

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	"kun-galgame-patch-api/internal/platform/patch/model"

	"github.com/jackc/pgx/v5/pgxpool"
)

const listedID = 1499999951

// listed writes one page per rating and visibility, each with a resource of the
// same id, and returns the pool.
func listed(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.Open(t)
	clean := func() {
		testdb.Exec(t, db, `DELETE FROM patch_resource WHERE id BETWEEN $1 AND $1 + 9`, listedID)
		testdb.Exec(t, db, `DELETE FROM patch WHERE id BETWEEN $1 AND $1 + 9`, listedID)
		testdb.Exec(t, db, `DELETE FROM "user" WHERE id = $1`, listedID)
	}
	clean()
	t.Cleanup(clean)
	testdb.Exec(t, db, `INSERT INTO "user" (id, updated) VALUES ($1, now())`, listedID)
	for i, page := range []struct {
		limit              any
		published, deleted bool
		status             int
	}{
		{"sfw", true, false, 0},
		{"nsfw", true, false, 0},
		{nil, true, false, 0},
		{"sfw", true, true, 0},
		{"sfw", false, false, 0},
		{"sfw", true, false, 1},
	} {
		testdb.Exec(t, db, `INSERT INTO patch (id, vndb_id, user_id, updated, content_limit, published, catalog_deleted_at)
			VALUES ($1, $2, $3, now(), $4, $5, CASE WHEN $6 THEN now() END)`,
			listedID+i, fmt.Sprintf("v-listed-%d", i), listedID, page.limit, page.published, page.deleted)
		testdb.Exec(t, db, `INSERT INTO patch_resource (id, storage, user_id, galgame_id, status, name, note, model_name, download, updated)
			VALUES ($1, 'user', $2, $1, $3, '汉化补丁', 'Translated by HAND', 'kun-model', $4, now())`,
			listedID+i, listedID, page.status, i)
	}
	return db
}

func ours(ids []int) []int {
	return slices.DeleteFunc(ids, func(id int) bool { return id < listedID || id > listedID+9 })
}

func TestSitemapNamesOnlyWhatAnyoneMayRead(t *testing.T) {
	pages, resources, err := New(listed(t)).Sitemap(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids := func(entries []model.SitemapEntry) []int {
		out := make([]int, len(entries))
		for i, e := range entries {
			out[i] = e.ID
		}
		return ours(out)
	}
	if got, want := ids(pages), []int{listedID + 5, listedID}; !slices.Equal(got, want) {
		t.Errorf("pages = %v, want %v", got, want)
	}
	// A resource's page is served whether or not its game's page is published.
	if got, want := ids(resources), []int{listedID + 4, listedID}; !slices.Equal(got, want) {
		t.Errorf("resources = %v, want %v", got, want)
	}
}

func search(keyword string, games []int) database.Where {
	var w database.Where
	w.And(`patch_resource.status = 0`)
	w.And(ResourceText+` ILIKE ? OR patch_resource.galgame_id = ANY(?::int[])`, "%"+keyword+"%", games)
	w.And(`patch_resource.user_id = ?`, listedID)
	return w
}

func TestSearchResourcesCountsWhatItPages(t *testing.T) {
	repo := New(listed(t))
	const byDownload Order = `patch_resource.download DESC, patch_resource.id DESC`
	for name, tc := range map[string]struct {
		keyword       string
		games         []int
		offset, limit int
		want          []int
		total         int64
	}{
		"a name":                       {"汉化补", nil, 0, 3, []int{listedID + 4, listedID + 3, listedID + 2}, 5},
		"a note, in any case":          {"by hand", nil, 0, 1, []int{listedID + 4}, 5},
		"a later page":                 {"kun-model", nil, 3, 3, []int{listedID + 1, listedID}, 5},
		"past the end":                 {"kun-model", nil, 30, 3, nil, 5},
		"a game":                       {"nothing says this", []int{listedID + 1}, 0, 3, []int{listedID + 1}, 1},
		"nothing":                      {"nothing says this", nil, 0, 3, nil, 0},
		"not across two columns' ends": {"补丁Translated", nil, 0, 3, nil, 0},
	} {
		rows, total, err := repo.SearchResources(t.Context(), search(tc.keyword, tc.games), byDownload, tc.offset, tc.limit)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []int
		for _, r := range rows {
			got = append(got, r.ID)
		}
		if !slices.Equal(got, tc.want) || total != tc.total {
			t.Errorf("%s: %v of %d, want %v of %d", name, got, total, tc.want, tc.total)
		}
	}
}

// The index only serves the expression it was built on, and pg_trgm only finds
// trigrams in Chinese when the database's locale calls it letters.
func TestASearchIsAnsweredByItsIndexes(t *testing.T) {
	db := listed(t)
	tx, err := db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	testdb.Exec(t, tx, `INSERT INTO patch_resource (id, storage, user_id, galgame_id, name, note, updated)
		SELECT $1 + 100 + n, 'user', $1, $1, '机翻补丁 ' || n, repeat(md5(n::text) || ' ', 9), now()
		FROM generate_series(1, 3000) n`, listedID)
	testdb.Exec(t, tx, `SELECT gin_clean_pending_list('idx_patch_resource_search')`)
	testdb.Exec(t, tx, `ANALYZE patch_resource`)
	var w database.Where
	w.And(`patch_resource.status = 0`)
	w.And(ResourceText+` ILIKE ? OR patch_resource.galgame_id = ANY(?::int[])`, "%汉化补丁%", []int{1})
	plan, err := database.Column[string](t.Context(), tx, `EXPLAIN SELECT count(*)`+fromResources+w.SQL(), w.Args()...)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(plan, "\n")
	for _, index := range []string{"idx_patch_resource_search", "idx_patch_resource_galgame_status"} {
		if !strings.Contains(text, index) {
			t.Errorf("%s is not used:\n%s", index, text)
		}
	}
	if n := testdb.Get[int](t, db, `SELECT cardinality(show_trgm('汉化补丁'))`); n < 4 {
		t.Errorf("汉化补丁 has %d trigrams", n)
	}
}
