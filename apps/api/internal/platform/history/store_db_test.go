package history

import (
	"context"
	"testing"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database/testdb"

	"kun-galgame-patch-api/pkg/catalogv2"
)

const (
	historyUser     = 1499999931
	historyPage     = 1499999931
	historyResource = 1499999931
	historyHidden   = 1499999932
	historyOther    = 1499999933
)

// Runs only against the launcher-provided TEST_DATABASE_DSN, migrated through
// 061, with `go test -count=1 -p 1`.
func historyDB(t *testing.T) *Store {
	t.Helper()
	db := testdb.Open(t)
	clean := func() {
		testdb.Exec(t, db, `DELETE FROM browsing_history_control WHERE user_id = $1`, historyUser)
		testdb.Exec(t, db, `DELETE FROM patch_resource WHERE id BETWEEN $1 AND $2`, historyResource, historyOther)
		testdb.Exec(t, db, `DELETE FROM patch WHERE id = $1`, historyPage)
		testdb.Exec(t, db, `DELETE FROM "user" WHERE id = $1`, historyUser)
	}
	clean()
	t.Cleanup(clean)
	exec := func(q string, args ...any) {
		t.Helper()
		testdb.Exec(t, db, q, args...)
	}
	exec(`INSERT INTO "user" (id, updated) VALUES ($1, now())`, historyUser)
	exec(`INSERT INTO patch (id, vndb_id, user_id, updated) VALUES ($1, 'v-history', $2, now())`, historyPage, historyUser)
	for id, status := range map[int]int{historyResource: 0, historyHidden: 2, historyOther: 0} {
		exec(`INSERT INTO patch_resource (id, storage, user_id, galgame_id, status, updated) VALUES ($1, 's3', $2, $3, $4, now())`,
			id, historyUser, historyPage, status)
	}
	return NewStore(db)
}

func (s *Store) viewCount(t *testing.T, resourceID int) int {
	t.Helper()
	var n []int
	testdb.Read(t, s.pool, &n, `SELECT view_count FROM resource_view_history WHERE user_id = $1 AND resource_id = $2`,
		historyUser, resourceID)
	if len(n) == 0 {
		return 0
	}
	return n[0]
}

func TestRecordResourceCountsRevisitsAMinuteApart(t *testing.T) {
	s, ctx := historyDB(t), context.Background()
	t0 := time.Now()
	for _, at := range []time.Time{t0, t0.Add(30 * time.Second), t0.Add(2 * time.Minute)} {
		if err := s.RecordResource(ctx, historyUser, historyResource, at); err != nil {
			t.Fatalf("RecordResource: %v", err)
		}
	}
	if got := s.viewCount(t, historyResource); got != 2 {
		t.Fatalf("view_count = %d, want 2", got)
	}
	if err := s.RecordResource(ctx, historyUser, historyHidden, t0); err != nil {
		t.Fatalf("RecordResource hidden: %v", err)
	}
	if got := s.viewCount(t, historyHidden); got != 0 {
		t.Fatalf("a moderator-hidden resource was recorded")
	}
}

func TestSwitchOffErasesAndStopsRecording(t *testing.T) {
	s, ctx := historyDB(t), context.Background()
	t0 := time.Now().Add(-time.Hour)
	for i, id := range []int{historyResource, historyOther} {
		if err := s.RecordResource(ctx, historyUser, id, t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ApplyChanges(ctx, []catalogv2.BrowsingHistoryChange{{
		UserID: historyUser, Off: true, ClearedAt: t0.Add(10 * time.Minute), ChangedAt: t0.Add(10 * time.Minute),
	}}); err != nil {
		t.Fatalf("ApplyChanges off: %v", err)
	}
	if err := s.RecordResource(ctx, historyUser, historyResource, t0.Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}
	views, _, err := s.ResourceViews(ctx, historyUser, time.Time{}, "", 10)
	if err != nil || len(views) != 0 {
		t.Fatalf("after off: views = %v, err = %v", views, err)
	}

	cleared := t0.Add(10 * time.Minute)
	if err := s.SetSwitch(ctx, historyUser, catalogv2.BrowsingHistoryPrivacy{BrowsingHistory: "on", ClearedAt: &cleared}, t0.Add(30*time.Minute)); err != nil {
		t.Fatalf("SetSwitch on: %v", err)
	}
	if err := s.RecordResource(ctx, historyUser, historyResource, t0.Add(40*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := s.viewCount(t, historyResource); got != 1 {
		t.Fatalf("back on: view_count = %d, want 1", got)
	}
}

func TestClearAcrossAppsKeepsOnlyLaterViewsAndPagesByKeyset(t *testing.T) {
	s, ctx := historyDB(t), context.Background()
	t0 := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	if err := s.RecordResource(ctx, historyUser, historyResource, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordResource(ctx, historyUser, historyOther, t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	first, next, err := s.ResourceViews(ctx, historyUser, time.Time{}, "", 1)
	if err != nil || len(first) != 1 || first[0].ResourceID != historyOther || next == "" {
		t.Fatalf("first page = %v %q %v", first, next, err)
	}
	second, _, err := s.ResourceViews(ctx, historyUser, time.Time{}, next, 1)
	if err != nil || len(second) != 1 || second[0].ResourceID != historyResource {
		t.Fatalf("second page = %v %v", second, err)
	}

	if err := s.ApplyChanges(ctx, []catalogv2.BrowsingHistoryChange{{
		UserID: historyUser, Off: false, ClearedAt: t0.Add(time.Minute), ChangedAt: t0.Add(time.Minute),
	}}); err != nil {
		t.Fatalf("ApplyChanges clear: %v", err)
	}
	left, _, err := s.ResourceViews(ctx, historyUser, time.Time{}, "", 10)
	if err != nil || len(left) != 1 || left[0].ResourceID != historyOther {
		t.Fatalf("after clear = %v %v", left, err)
	}
}
