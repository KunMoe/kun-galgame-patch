package catalogsync

import (
	"context"
	"fmt"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/upstream"
	"kun-galgame-patch-api/pkg/utils"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	lifecycleUser   = 1499999911
	deletedPage     = 1499999911
	livePage        = 1499999912
	mergedPage      = 1499999913
	revokedOld      = 1499999914
	revokedSurvivor = 1499999915
	notAPage        = 1499999916
	neverRecorded   = 1499999917
)

// Runs only against the launcher-provided TEST_DATABASE_DSN, migrated through
// 051, with `go test -count=1 -p 1`.
func lifecycleDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.Open(t)
	clean := func() {
		testdb.Exec(t, db, `DELETE FROM patch_redirect WHERE old_id BETWEEN $1 AND $2`, deletedPage, neverRecorded)
		testdb.Exec(t, db, `DELETE FROM patch WHERE id BETWEEN $1 AND $2`, deletedPage, neverRecorded)
		testdb.Exec(t, db, `DELETE FROM "user" WHERE id = $1`, lifecycleUser)
	}
	clean()
	t.Cleanup(clean)
	testdb.Exec(t, db, `INSERT INTO "user" (id, updated) VALUES ($1, now())`, lifecycleUser)
	for _, id := range []int{deletedPage, livePage, mergedPage, revokedSurvivor} {
		testdb.Exec(t, db, `INSERT INTO patch (id, vndb_id, user_id, updated) VALUES ($1, $2, $3, now())`,
			id, fmt.Sprintf("v-lifecycle-%d", id), lifecycleUser)
	}
	return db
}

type deletionAnswers map[int64]error

func (a deletionAnswers) WorkDeletion(_ context.Context, id int64) (*catalogv2.Deletion, error) {
	if err, ok := a[id]; ok {
		return nil, err
	}
	if id == deletedPage {
		return &catalogv2.Deletion{Reason: "not_a_work", DeletedAt: "2026-10-23T08:00:00Z"}, nil
	}
	return nil, nil
}

func deletionStamp(t *testing.T, db *pgxpool.Pool, id int) (*time.Time, *string) {
	t.Helper()
	var row struct {
		CatalogDeletedAt     *time.Time
		CatalogDeletedReason *string
	}
	testdb.Read(t, db, &row, `SELECT catalog_deleted_at, catalog_deleted_reason FROM patch WHERE id = $1`, id)
	return row.CatalogDeletedAt, row.CatalogDeletedReason
}

func TestDeletedWorkIsHiddenUntilRestored(t *testing.T) {
	db := lifecycleDB(t)
	ctx := context.Background()
	merged := &upstream.Error{Service: "catalog", Kind: upstream.NotFound, Status: 404, Code: catalogv2.CodeEntityMerged,
		Cause: &catalogv2.Problem{Code: catalogv2.CodeEntityMerged, CurrentID: "7"}}

	gone := []int64{deletedPage, mergedPage, notAPage}
	n, err := markDeletedPages(ctx, db, deletionAnswers{mergedPage: merged}, gone)
	if err != nil || n != 1 {
		t.Fatalf("markDeletedPages = (%d, %v), want only the deleted work stamped", n, err)
	}
	at, reason := deletionStamp(t, db, deletedPage)
	if at == nil || !at.Equal(time.Date(2026, 10, 23, 8, 0, 0, 0, time.UTC)) || reason == nil || *reason != "not_a_work" {
		t.Fatalf("stamp = (%v, %v), want catalog's deleted_at and reason", at, reason)
	}
	if at, _ := deletionStamp(t, db, mergedPage); at != nil {
		t.Error("a merged work was stamped deleted; the merge cron moves that page instead")
	}

	t.Run("the replayed tail asks catalog nothing more", func(t *testing.T) {
		refuse := deletionAnswers{deletedPage: upstream.Transport("catalog", "GET", context.Canceled)}
		if n, err := markDeletedPages(ctx, db, refuse, gone[:1]); err != nil || n != 0 {
			t.Fatalf("replay = (%d, %v), want the stamped page skipped without a probe", n, err)
		}
	})

	t.Run("lists leave the page out under every gate", func(t *testing.T) {
		for _, cl := range []string{utils.ContentLimitSFW, utils.ContentLimitNSFW, utils.ContentLimitAll, ""} {
			var w database.Where
			patchRepo.WhereListable(&w, cl)
			w.And(`id BETWEEN ? AND ?`, deletedPage, livePage)
			ids, err := database.Column[int](t.Context(), db, `SELECT id FROM patch`+w.SQL(), w.Args()...)
			if err != nil {
				t.Fatal(err)
			}
			if len(ids) != 1 || ids[0] != livePage {
				t.Errorf("content_limit %q listed %v, want only %d", cl, ids, livePage)
			}
		}
	})

	t.Run("a probe that fails stops the tick", func(t *testing.T) {
		down := deletionAnswers{livePage: &upstream.Error{Service: "catalog", Kind: upstream.Unavailable, Status: 503}}
		if _, err := markDeletedPages(ctx, db, down, []int64{livePage}); err == nil {
			t.Fatal("an unavailable catalog was read as a live work; the cursor would move past the deletion")
		}
	})

	n, err = clearRestoredPages(t.Context(), db, []int64{deletedPage, livePage})
	if err != nil || n != 1 {
		t.Fatalf("clearRestoredPages = (%d, %v), want the restored page cleared", n, err)
	}
	if at, reason := deletionStamp(t, db, deletedPage); at != nil || reason != nil {
		t.Fatalf("stamp after restore = (%v, %v), want none", at, reason)
	}
}

func TestRevokedMergeDropsTheRedirect(t *testing.T) {
	db := lifecycleDB(t)
	testdb.Exec(t, db, `INSERT INTO patch_redirect (old_id, new_id, scope) VALUES ($1, $2, 'merge'), ($3, $4, 'legacy')`,
		revokedOld, revokedSurvivor, revokedOld, revokedSurvivor)

	items := []catalogv2.Redirect{
		{OldID: revokedOld, CurrentID: revokedOld, Revoked: true},
		{OldID: neverRecorded, CurrentID: neverRecorded, Revoked: true},
	}

	var dry MergeSyncReport
	if err := applyRedirects(t.Context(), db, items, false, &dry, nil); err != nil {
		t.Fatal(err)
	}
	if dry.Revoked != 1 || dry.Skipped != 1 {
		t.Fatalf("dry run = %+v, want one revoke and one row this site never recorded", dry)
	}
	if ledger, _ := mergeLedger(t.Context(), db, []int{revokedOld}); ledger[revokedOld] != revokedSurvivor {
		t.Fatal("a dry run deleted the redirect")
	}

	var report MergeSyncReport
	if err := applyRedirects(t.Context(), db, items, true, &report, nil); err != nil {
		t.Fatal(err)
	}
	if report.Revoked != 1 || report.Applied() != 1 {
		t.Fatalf("report = %+v", report)
	}
	if ledger, _ := mergeLedger(t.Context(), db, []int{revokedOld}); len(ledger) != 0 {
		t.Fatalf("merge ledger = %v, want /galgame/%d to stop redirecting", ledger, revokedOld)
	}
	var legacy int64
	testdb.Read(t, db, &legacy, `SELECT count(*) FROM patch_redirect WHERE scope = 'legacy' AND old_id = $1`, revokedOld)
	if legacy != 1 {
		t.Error("the revoke took the legacy row too; /patch/<n> is a different namespace")
	}

	var replay MergeSyncReport
	if err := applyRedirects(t.Context(), db, items[:1], true, &replay, nil); err != nil || replay.Applied() != 0 {
		t.Fatalf("replayed tail = (%+v, %v), want nothing left to do", replay, err)
	}
}

// 053: the stamp reaches letmoe's change feed and both community pushes in the
// same transaction, not at the next daily reconcile.
func TestDeletionStampReachesTheFeeds(t *testing.T) {
	db := lifecycleDB(t)
	var public, disabled int
	testdb.Read(t, db, &public, `INSERT INTO patch_resource (storage, user_id, galgame_id, updated) VALUES ('user', $1, $2, now()) RETURNING id`,
		lifecycleUser, deletedPage)
	testdb.Read(t, db, &disabled, `INSERT INTO patch_resource (storage, user_id, galgame_id, status, updated) VALUES ('user', $1, $2, 1, now()) RETURNING id`,
		lifecycleUser, deletedPage)
	t.Cleanup(func() {
		testdb.Exec(t, db, `DELETE FROM patch_resource_change WHERE resource_id IN ($1, $2)`, public, disabled)
		testdb.Exec(t, db, `DELETE FROM activity_push_queue WHERE key = $1`, fmt.Sprintf("patch_resource:%d", public))
		testdb.Exec(t, db, `DELETE FROM anchor_presentation_queue WHERE anchor_id IN ($1, $2)`, fmt.Sprint(deletedPage), fmt.Sprint(public))
	})
	kinds := func() []string {
		var out []string
		testdb.Read(t, db, &out, `SELECT kind FROM patch_resource_change WHERE resource_id IN ($1, $2) ORDER BY seq`, public, disabled)
		return out
	}
	testdb.Exec(t, db, `DELETE FROM patch_resource_change WHERE resource_id IN ($1, $2)`, public, disabled)
	testdb.Exec(t, db, `DELETE FROM activity_push_queue WHERE key = $1`, fmt.Sprintf("patch_resource:%d", public))
	testdb.Exec(t, db, `DELETE FROM anchor_presentation_queue WHERE anchor_id = $1`, fmt.Sprint(deletedPage))

	if _, err := markDeletedPages(context.Background(), db, deletionAnswers{}, []int64{deletedPage}); err != nil {
		t.Fatal(err)
	}
	if got := kinds(); len(got) != 1 || got[0] != "hidden" {
		t.Fatalf("feed after the stamp = %v, want one hidden for the public resource only", got)
	}
	var queued, presented int64
	testdb.Read(t, db, &queued, `SELECT count(*) FROM activity_push_queue WHERE key = $1`, fmt.Sprintf("patch_resource:%d", public))
	testdb.Read(t, db, &presented, `SELECT count(*) FROM anchor_presentation_queue WHERE anchor_kind = 1 AND anchor_id = $1`, fmt.Sprint(deletedPage))
	if queued != 1 || presented != 1 {
		t.Errorf("activity queued %d, page presentation queued %d, want both", queued, presented)
	}

	if _, err := clearRestoredPages(t.Context(), db, []int64{deletedPage}); err != nil {
		t.Fatal(err)
	}
	if got := kinds(); len(got) != 2 || got[1] != "restored" {
		t.Fatalf("feed after the restore = %v, want restored to follow", got)
	}
}

func TestLiveWorkPredicates(t *testing.T) {
	db := lifecycleDB(t)
	testdb.Exec(t, db, `UPDATE patch SET catalog_deleted_at = now() WHERE id = $1`, deletedPage)
	var res []int
	for _, page := range []int{deletedPage, livePage} {
		var id int
		testdb.Read(t, db, &id, `INSERT INTO patch_resource (storage, user_id, galgame_id, updated) VALUES ('user', $1, $2, now()) RETURNING id`,
			lifecycleUser, page)
		res = append(res, id)
	}
	var pages, resources []int
	testdb.Read(t, db, &pages, `SELECT id FROM patch WHERE id IN ($1, $2) AND `+patchRepo.LivePage, deletedPage, livePage)
	testdb.Read(t, db, &resources, `SELECT id FROM patch_resource WHERE id = ANY($1) AND `+patchRepo.LiveResource, res)
	if len(pages) != 1 || pages[0] != livePage || len(resources) != 1 || resources[0] != res[1] {
		t.Fatalf("pages %v resources %v, want only the live work's", pages, resources)
	}
}

func TestDisplayVerdictReachesThePage(t *testing.T) {
	db := lifecycleDB(t)
	work := func(id int, limit string) string {
		return fmt.Sprintf(`{"object":"work","id":"%d","medium":"galgame","display_name":"W","localized":{},`+
			`"olang":"ja","content_rating":"all_ages","content_limit":"%s","claim":null}`, id, limit)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"object":"list","items":[%s,%s]}`, work(livePage, "nsfw"), work(deletedPage, "sfw"))
	}))
	t.Cleanup(srv.Close)
	galgame := galgameClient.NewWithKey(srv.URL, "nmk_test_key")
	testdb.Exec(t, db, `UPDATE patch SET content_limit = 'sfw' WHERE id = $1`, livePage)

	ids := []int64{livePage, deletedPage}
	n, err := applyDisplayVerdicts(context.Background(), db, galgame, ids)
	if err != nil || n != 2 {
		t.Fatalf("applyDisplayVerdicts = (%d, %v), want both pages written", n, err)
	}
	got := map[int]*string{}
	for _, id := range []int{livePage, deletedPage} {
		var cl *string
		testdb.Read(t, db, &cl, `SELECT content_limit FROM patch WHERE id = $1`, id)
		got[id] = cl
	}
	if got[livePage] == nil || *got[livePage] != "nsfw" || got[deletedPage] == nil || *got[deletedPage] != "sfw" {
		t.Fatalf("content_limit = live %v, deleted %v, want nsfw and sfw", got[livePage], got[deletedPage])
	}

	if n, err := applyDisplayVerdicts(context.Background(), db, galgame, ids); err != nil || n != 0 {
		t.Fatalf("replayed tail = (%d, %v), want nothing left to write", n, err)
	}
}

func TestUnmirroredPageIsFilledOnceCaughtUp(t *testing.T) {
	db := lifecycleDB(t)
	testdb.Exec(t, db, `UPDATE patch SET catalog_deleted_at = now() WHERE id = $1`, deletedPage)
	verdicts := map[string]string{fmt.Sprint(livePage): "nsfw", fmt.Sprint(mergedPage): "sfw", fmt.Sprint(deletedPage): "sfw"}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v2/catalog/changes" {
			_, _ = w.Write([]byte(`{"object":"list","items":[],"next_cursor":null}`))
			return
		}
		var items []string
		for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
			asked = append(asked, id)
			if cl, ok := verdicts[id]; ok {
				items = append(items, fmt.Sprintf(`{"object":"work","id":"%s","medium":"galgame","display_name":"W",`+
					`"localized":{},"olang":"ja","content_rating":"all_ages","content_limit":"%s","claim":null}`, id, cl))
			}
		}
		_, _ = fmt.Fprintf(w, `{"object":"list","items":[%s]}`, strings.Join(items, ","))
	}))
	t.Cleanup(srv.Close)
	galgame := galgameClient.NewWithKey(srv.URL, "nmk_test_key")

	n, caughtUp, err := RunCatalogMirrorSync(context.Background(), db, galgame.V2(), galgame)
	if err != nil || !caughtUp || n < 2 {
		t.Fatalf("RunCatalogMirrorSync = (%d, %v, %v), want both hydrated pages filled", n, caughtUp, err)
	}
	for id, want := range map[int]string{livePage: "nsfw", mergedPage: "sfw"} {
		var cl *string
		testdb.Read(t, db, &cl, `SELECT content_limit FROM patch WHERE id = $1`, id)
		if cl == nil || *cl != want {
			t.Errorf("page %d content_limit = %v, want %s", id, cl, want)
		}
	}
	if slices.Contains(asked, fmt.Sprint(deletedPage)) {
		t.Error("a page catalog deleted was hydrated; the deletion stamp already hides it")
	}
}
