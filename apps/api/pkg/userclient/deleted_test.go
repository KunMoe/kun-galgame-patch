package userclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeletedUsers(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.RequestURI(), r.Header.Get("Authorization")
		writeJSONResp(w, map[string]any{"code": 0, "data": map[string]any{
			"users":       []map[string]any{{"id": 1024, "uuid": "u", "deleted_at": "2026-10-02T03:00:00.123456Z"}},
			"next_cursor": "1759374000123456000.1024",
		}})
	}))
	defer srv.Close()

	cli := New(Config{BaseURL: srv.URL, ClientID: "id", ClientSecret: "secret"})
	page, err := cli.DeletedUsers(context.Background(), "1.2", 9999)
	require.NoError(t, err)
	assert.Equal(t, "/users/deleted?cursor=1.2&limit=500", gotPath)
	assert.Equal(t, "Basic aWQ6c2VjcmV0", gotAuth)
	assert.Equal(t, []DeletedUser{{ID: 1024, UUID: "u", DeletedAt: "2026-10-02T03:00:00.123456Z"}}, page.Users)
	assert.Equal(t, "1759374000123456000.1024", page.NextCursor)

	_, err = cli.DeletedUsers(context.Background(), "", 0)
	require.NoError(t, err)
	assert.Equal(t, "/users/deleted?limit=1", gotPath)
}
