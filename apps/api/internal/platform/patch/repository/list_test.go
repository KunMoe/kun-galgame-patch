package repository

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	"kun-galgame-patch-api/internal/platform/patch/repository/sqlcgen"
)

func TestWhereListable(t *testing.T) {
	conditions := func(contentLimit string) (string, []any) {
		var w database.Where
		WhereListable(&w, contentLimit)
		return w.SQL(), w.Args()
	}
	t.Run("an unmirrored row passes every gate", func(t *testing.T) {
		for _, cl := range []string{"sfw", "nsfw"} {
			sql, args := conditions(cl)
			if !strings.Contains(sql, "patch.content_limit IS NULL OR patch.content_limit = $1") || !slices.Equal(args, []any{cl}) {
				t.Errorf("content_limit=%s produced %q %v", cl, sql, args)
			}
		}
	})
	t.Run("all and the empty gate add no predicate", func(t *testing.T) {
		for _, cl := range []string{"all", ""} {
			if sql, _ := conditions(cl); strings.Contains(sql, "content_limit") {
				t.Errorf("content_limit=%q produced %q, want no predicate", cl, sql)
			}
		}
	})
}

// One tag tree already excludes 48,620 works; the predicate has to survive a
// real round trip past the 65,535 bind parameters an IN list would need.
func TestWhereNotInOnPostgres(t *testing.T) {
	db := testdb.Open(t)
	excluded := make([]int, 0, 70_000)
	for id := 2; len(excluded) < cap(excluded); id += 2 {
		excluded = append(excluded, id)
	}
	var w database.Where
	WhereNotIn(&w, "patch.id", excluded)
	kept, err := database.Column[int](context.Background(), db,
		`SELECT id FROM (SELECT generate_series(1, 10) AS id) AS patch`+w.SQL()+` ORDER BY id`, w.Args()...)
	if err != nil || !slices.Equal(kept, []int{1, 3, 5, 7, 9}) {
		t.Fatalf("kept %v, %v; want the odd ids", kept, err)
	}

	var none database.Where
	WhereNotIn(&none, "patch.id", nil)
	if none.SQL() != "" {
		t.Errorf("no exclusion produced %q", none.SQL())
	}
}

// The composed lists name their columns by hand, and a column missing from the
// name list would read as its zero value.
func TestListColumnsCoverTheTables(t *testing.T) {
	db := testdb.Open(t)
	for table, tc := range map[string]struct {
		columns string
		row     reflect.Type
	}{
		"patch":          {patchColumns, reflect.TypeFor[sqlcgen.Patch]()},
		"patch_resource": {resourceColumns, reflect.TypeFor[sqlcgen.PatchResource]()},
	} {
		want, err := database.Column[string](context.Background(), db, `SELECT column_name::text FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 ORDER BY 1`, table)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for column := range strings.SplitSeq(tc.columns, ",") {
			got = append(got, strings.TrimPrefix(strings.TrimSpace(column), table+"."))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) || tc.row.NumField() != len(want) {
			t.Errorf("%s lists %v, the table has %v", table, got, want)
		}
	}
}
