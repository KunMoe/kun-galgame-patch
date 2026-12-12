package userclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

const DeletedLimitMax = 500

type DeletedUser struct {
	ID        int    `json:"id"`
	UUID      string `json:"uuid"`
	DeletedAt string `json:"deleted_at"`
}

type DeletedPage struct {
	Users      []DeletedUser `json:"users"`
	NextCursor string        `json:"next_cursor"`
}

// DeletedUsers reads OAuth's account-deletion feed, oldest deletion first.
// At the end Users is empty and NextCursor is the cursor that was sent.
func (c *Client) DeletedUsers(ctx context.Context, cursor string, limit int) (DeletedPage, error) {
	q := url.Values{"limit": {strconv.Itoa(min(max(limit, 1), DeletedLimitMax))}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/users/deleted?"+q.Encode(), nil)
	if err != nil {
		return DeletedPage{}, err
	}
	req.Header.Set("Authorization", c.authHeader)
	var page DeletedPage
	err = c.do(req, "users/deleted", clientKind, &page)
	return page, err
}
