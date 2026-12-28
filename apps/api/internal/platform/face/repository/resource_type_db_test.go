package repository

import (
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
)

func TestResourcesNarrowByType(t *testing.T) {
	db := feedDB(t)
	repo := New(db, patchRepo.New(db))
	testdb.Exec(t, db, `INSERT INTO patch_resource (id, storage, user_id, galgame_id, type, updated)
		VALUES ($1, 'user', $2, $3, '["save"]', now()), ($4, 'user', $5, $6, '["manual", "fix"]', now())`,
		feedRes, feedUser, feedPatch, feedRes2, feedUser, feedPatch)

	for _, tc := range []struct {
		types []string
		want  []int
	}{
		{nil, []int{feedRes, feedRes2}},
		{[]string{"save"}, []int{feedRes}},
		{[]string{"fix", "crack"}, []int{feedRes2}},
		{[]string{"crack"}, nil},
	} {
		rows, err := repo.ListResources(t.Context(), feedPatch, tc.types, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, r := range rows {
			got = append(got, r.ID)
		}
		n, err := repo.CountResources(t.Context(), feedPatch, tc.types)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(tc.want) || int(n) != len(tc.want) {
			t.Errorf("type %v listed %v (count %d), want %v", tc.types, got, n, tc.want)
			continue
		}
		for _, id := range tc.want {
			found := false
			for _, g := range got {
				found = found || g == id
			}
			if !found {
				t.Errorf("type %v listed %v, want %v", tc.types, got, tc.want)
			}
		}
	}
}
