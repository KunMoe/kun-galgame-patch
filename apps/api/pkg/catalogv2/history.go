package catalogv2

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	BrowsingHistoryOn  = "on"
	BrowsingHistoryOff = "off"

	HistoryLimitMax        = 100
	HistoryChangesLimitMax = 100
)

type BrowsingHistoryPrivacy struct {
	BrowsingHistory string
	ClearedAt       *time.Time
}

func (p BrowsingHistoryPrivacy) Off() bool { return p.BrowsingHistory == BrowsingHistoryOff }

type browsingPrivacyWire struct {
	BrowsingHistory          string  `json:"browsing_history"`
	BrowsingHistoryClearedAt *string `json:"browsing_history_cleared_at"`
}

func (w browsingPrivacyWire) privacy() (BrowsingHistoryPrivacy, error) {
	out := BrowsingHistoryPrivacy{BrowsingHistory: w.BrowsingHistory}
	if w.BrowsingHistoryClearedAt != nil && *w.BrowsingHistoryClearedAt != "" {
		t, err := time.Parse(time.RFC3339Nano, *w.BrowsingHistoryClearedAt)
		if err != nil {
			return out, fmt.Errorf("browsing_history_cleared_at %q: %w", *w.BrowsingHistoryClearedAt, err)
		}
		out.ClearedAt = &t
	}
	return out, nil
}

func (c *Client) BrowsingHistoryPrivacy(ctx context.Context, accessToken string) (BrowsingHistoryPrivacy, error) {
	var out browsingPrivacyWire
	if _, err := c.userDo(ctx, http.MethodGet, "/v2/me/privacy", accessToken, nil, &out); err != nil {
		return BrowsingHistoryPrivacy{}, err
	}
	return out.privacy()
}

// Switching off erases every app's history on the server at once; a site that
// keeps its own history has to erase that itself.
func (c *Client) SetBrowsingHistory(ctx context.Context, accessToken string, on bool) (BrowsingHistoryPrivacy, error) {
	state := BrowsingHistoryOff
	if on {
		state = BrowsingHistoryOn
	}
	var out browsingPrivacyWire
	if _, err := c.userDo(ctx, http.MethodPatch, "/v2/me/privacy", accessToken,
		map[string]string{"browsing_history": state}, &out); err != nil {
		return BrowsingHistoryPrivacy{}, err
	}
	return out.privacy()
}

type WorkView struct {
	WorkID       int64
	LastViewedAt string
}

type WorkViewPage struct {
	Items      []WorkView
	NextCursor string
}

// MyWorkViews reads only what this app recorded (the default scope=app).
func (c *Client) MyWorkViews(ctx context.Context, accessToken, contentLimit, cursor string, limit int) (WorkViewPage, error) {
	v := url.Values{"limit": {strconv.Itoa(min(max(limit, 1), HistoryLimitMax))}}
	if contentLimit != "" {
		v.Set("content_limit", contentLimit)
	}
	if cursor != "" {
		v.Set("cursor", cursor)
	}
	var page List[struct {
		WorkID       string `json:"work_id"`
		LastViewedAt string `json:"last_viewed_at"`
	}]
	if _, err := c.userDo(ctx, http.MethodGet, "/v2/me/history?"+v.Encode(), accessToken, nil, &page); err != nil {
		return WorkViewPage{}, err
	}
	out := WorkViewPage{Items: make([]WorkView, 0, len(page.Items)), NextCursor: page.Next()}
	for _, it := range page.Items {
		if id, ok := ParseID(it.WorkID); ok {
			out.Items = append(out.Items, WorkView{WorkID: id, LastViewedAt: it.LastViewedAt})
		}
	}
	return out, nil
}

func (c *Client) RecordWorkView(ctx context.Context, accessToken string, workID int64) error {
	_, err := c.userDo(ctx, http.MethodPut, "/v2/me/history/works/"+FormatID(workID), accessToken, nil, nil)
	return err
}

// allApps clears every NextMoe app's history; the other sites hear of it from
// the changes feed.
func (c *Client) ClearMyHistory(ctx context.Context, accessToken string, allApps bool) error {
	path := "/v2/me/history"
	if allApps {
		path += "?scope=all"
	}
	_, err := c.userDo(ctx, http.MethodDelete, path, accessToken, nil, nil)
	return err
}

type BrowsingHistoryChange struct {
	UserID    int
	Off       bool
	ClearedAt time.Time
	ChangedAt time.Time
}

type BrowsingHistoryChangePage struct {
	Items []BrowsingHistoryChange
	// Only a full page carries one, so the last partial page is read again.
	NextCursor string
}

type historyChangeWire struct {
	UserID          string `json:"user_id"`
	BrowsingHistory string `json:"browsing_history"`
	ClearedAt       string `json:"cleared_at"`
	ChangedAt       string `json:"changed_at"`
}

// HistoryChanges needs an application key holding the operator-granted
// history_changes:read on top of catalog:read; a user token is 403
// SCOPE_REQUIRED, which is not an expired token.
func (c *Client) HistoryChanges(ctx context.Context, cursor string, limit int) (BrowsingHistoryChangePage, error) {
	v := url.Values{"limit": {strconv.Itoa(min(max(limit, 1), HistoryChangesLimitMax))}}
	if cursor != "" {
		v.Set("cursor", cursor)
	}
	var page List[historyChangeWire]
	if _, err := c.do(ctx, http.MethodGet, "/v2/browsing-history/changes?"+v.Encode(), "", "", nil, &page); err != nil {
		return BrowsingHistoryChangePage{}, err
	}
	out := BrowsingHistoryChangePage{Items: make([]BrowsingHistoryChange, 0, len(page.Items)), NextCursor: page.Next()}
	for _, w := range page.Items {
		uid, err := strconv.Atoi(w.UserID)
		if err != nil || uid <= 0 {
			return BrowsingHistoryChangePage{}, fmt.Errorf("browsing history change names user_id %q", w.UserID)
		}
		cleared, err := time.Parse(time.RFC3339Nano, w.ClearedAt)
		if err != nil {
			return BrowsingHistoryChangePage{}, fmt.Errorf("browsing history change for %d: cleared_at %q: %w", uid, w.ClearedAt, err)
		}
		changed, err := time.Parse(time.RFC3339Nano, w.ChangedAt)
		if err != nil {
			return BrowsingHistoryChangePage{}, fmt.Errorf("browsing history change for %d: changed_at %q: %w", uid, w.ChangedAt, err)
		}
		out.Items = append(out.Items, BrowsingHistoryChange{
			UserID: uid, Off: w.BrowsingHistory == BrowsingHistoryOff, ClearedAt: cleared, ChangedAt: changed,
		})
	}
	return out, nil
}
