package browse

import (
	"slices"
	"testing"
)

func TestRankUsersCountsWhatThePagesShow(t *testing.T) {
	db, _ := recordingDB(t)
	for _, sql := range []string{
		`DELETE FROM patch_resource WHERE user_id BETWEEN 990001 AND 990003`,
		`DELETE FROM patch WHERE user_id BETWEEN 990001 AND 990003`,
		`DELETE FROM "user" WHERE id BETWEEN 990001 AND 990003`,
		`INSERT INTO "user" (id, moemoepoint, updated) VALUES (990001, 5, now()), (990002, 900000, now()), (990003, 7, now())`,
		`INSERT INTO patch (id, vndb_id, user_id, catalog_deleted_at, updated) VALUES
			(990011, 'rank-1', 990001, NULL, now()), (990012, 'rank-2', 990001, NULL, now()), (990013, 'rank-3', 990003, now(), now())`,
		`INSERT INTO patch_resource (galgame_id, user_id, storage, updated) VALUES
			(990011, 990003, 'user', now()), (990012, 990003, 'user', now()), (990013, 990003, 'user', now())`,
	} {
		if _, err := db.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	ids := []int{990001, 990002, 990003}
	rows, err := rankUsers(t.Context(), db, `resource_count DESC, patch_count DESC, u.id`, ids, 10)
	want := []userRank{{990003, 7, 0, 2}, {990001, 5, 2, 0}, {990002, 900000, 0, 0}}
	if err != nil || !slices.Equal(rows, want) {
		t.Errorf("named users: %v %v, want %v", rows, err, want)
	}
	rows, err = rankUsers(t.Context(), db, `u.moemoepoint DESC, u.id DESC`, nil, 1)
	if err != nil || len(rows) != 1 || rows[0] != want[2] {
		t.Errorf("everybody: %v %v, want %v first", rows, err, want[2])
	}
}
