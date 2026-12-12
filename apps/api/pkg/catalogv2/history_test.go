package catalogv2

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestBrowsingHistoryPrivacyReadsTheClearMark(t *testing.T) {
	var got capture
	c := ratingServer(t, 200, `{"object":"privacy","play_records":"public","browsing_history":"on",
		"browsing_history_sharing":"per_app","browsing_history_cleared_at":"2026-11-26T08:00:00.123456789Z","updated_at":null}`, &got)

	p, err := c.BrowsingHistoryPrivacy(context.Background(), "user_tok")
	if err != nil {
		t.Fatalf("BrowsingHistoryPrivacy: %v", err)
	}
	if got.path != "/v2/me/privacy" || got.auth != "Bearer user_tok" {
		t.Fatalf("request = %s (%s)", got.path, got.auth)
	}
	want := time.Date(2026, 11, 26, 8, 0, 0, 123456789, time.UTC)
	if p.Off() || p.ClearedAt == nil || !p.ClearedAt.Equal(want) {
		t.Fatalf("privacy = %+v", p)
	}
}

func TestSetBrowsingHistorySendsOnlyThatSwitch(t *testing.T) {
	var got capture
	c := ratingServer(t, 200, `{"object":"privacy","play_records":"private","browsing_history":"off",
		"browsing_history_cleared_at":"2026-11-27T01:02:03Z"}`, &got)

	p, err := c.SetBrowsingHistory(context.Background(), "user_tok", false)
	if err != nil {
		t.Fatalf("SetBrowsingHistory: %v", err)
	}
	if got.method != http.MethodPatch || got.path != "/v2/me/privacy" || len(got.body) != 1 ||
		string(got.body["browsing_history"]) != `"off"` {
		t.Fatalf("request = %s %s %v", got.method, got.path, got.body)
	}
	if !p.Off() || p.ClearedAt == nil {
		t.Fatalf("privacy = %+v", p)
	}
}

func TestMyWorkViewsAsksForThisAppsEntriesUnderTheReadersLimit(t *testing.T) {
	var got capture
	c := ratingServer(t, 200, `{"object":"list","items":[
		{"object":"work_view","work_id":"58","first_viewed_at":"2026-11-01T00:00:00Z","last_viewed_at":"2026-11-20T00:00:00Z","view_count":3},
		{"object":"work_view","work_id":"oops","last_viewed_at":"2026-11-19T00:00:00Z","view_count":1}],
		"next_cursor":"cur_next"}`, &got)

	page, err := c.MyWorkViews(context.Background(), "user_tok", "sfw", "cur_prev", 24)
	if err != nil {
		t.Fatalf("MyWorkViews: %v", err)
	}
	if got.path != "/v2/me/history?content_limit=sfw&cursor=cur_prev&limit=24" || got.auth != "Bearer user_tok" {
		t.Fatalf("request = %s (%s)", got.path, got.auth)
	}
	if len(page.Items) != 1 || page.Items[0].WorkID != 58 || page.Items[0].LastViewedAt != "2026-11-20T00:00:00Z" ||
		page.NextCursor != "cur_next" {
		t.Fatalf("page = %+v", page)
	}
}

func TestClearMyHistoryScopes(t *testing.T) {
	for _, tc := range []struct {
		all  bool
		path string
	}{{false, "/v2/me/history"}, {true, "/v2/me/history?scope=all"}} {
		var got capture
		c := ratingServer(t, 204, ``, &got)
		if err := c.ClearMyHistory(context.Background(), "user_tok", tc.all); err != nil {
			t.Fatalf("ClearMyHistory(%v): %v", tc.all, err)
		}
		if got.method != http.MethodDelete || got.path != tc.path {
			t.Errorf("all=%v: request = %s %s", tc.all, got.method, got.path)
		}
	}
}

func TestHistoryChangesReadsWithTheApplicationKey(t *testing.T) {
	var got capture
	c := ratingServer(t, 200, `{"object":"list","items":[
		{"object":"browsing_history_change","user_id":"7","browsing_history":"off",
		 "cleared_at":"2026-11-27T00:00:00.5Z","changed_at":"2026-11-27T00:00:00.5Z"},
		{"object":"browsing_history_change","user_id":"9","browsing_history":"on",
		 "cleared_at":"2026-11-20T00:00:00Z","changed_at":"2026-11-27T00:01:00Z"}],
		"next_cursor":"cur_full"}`, &got)

	page, err := c.HistoryChanges(context.Background(), "cur_prev", 100)
	if err != nil {
		t.Fatalf("HistoryChanges: %v", err)
	}
	if got.path != "/v2/browsing-history/changes?cursor=cur_prev&limit=100" || got.auth != "Bearer nmk_test_key" {
		t.Fatalf("request = %s (%s)", got.path, got.auth)
	}
	if len(page.Items) != 2 || page.NextCursor != "cur_full" {
		t.Fatalf("page = %+v", page)
	}
	off, on := page.Items[0], page.Items[1]
	if off.UserID != 7 || !off.Off || !off.ClearedAt.Equal(time.Date(2026, 11, 27, 0, 0, 0, 5e8, time.UTC)) {
		t.Errorf("first = %+v", off)
	}
	if on.UserID != 9 || on.Off || !on.ChangedAt.Equal(time.Date(2026, 11, 27, 0, 1, 0, 0, time.UTC)) {
		t.Errorf("second = %+v", on)
	}
}

func TestHistoryChangesRefusesARowItCannotApply(t *testing.T) {
	var got capture
	c := ratingServer(t, 200, `{"object":"list","items":[
		{"object":"browsing_history_change","user_id":"7","browsing_history":"off","cleared_at":"yesterday","changed_at":"2026-11-27T00:00:00Z"}],
		"next_cursor":null}`, &got)

	if _, err := c.HistoryChanges(context.Background(), "", 100); err == nil {
		t.Fatal("a row without a parseable cleared_at was accepted")
	}
}
