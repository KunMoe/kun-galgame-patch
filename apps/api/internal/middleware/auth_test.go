package middleware_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/testutil"
	"kun-galgame-patch-api/pkg/perm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func whoami(ctx context.Context, _ *struct{}) (*int, error) {
	id := middleware.GetUserID(ctx)
	return &id, nil
}

func TestUserAndViewer(t *testing.T) {
	ta := testutil.NewTestApp(t)
	httpapi.Get(ta.User(), "/user", "", whoami)
	httpapi.Get(ta.Viewer(), "/viewer", "", whoami)
	live := ta.CreateTestSession(t, 42, "user")

	for _, tc := range []struct {
		name, path, session string
		status, code        int
		data                any
	}{
		{"no session", "/user", "", 401, 40100, nil},
		{"a session that is gone", "/user", "nonexistent-session", 401, 40101, nil},
		{"a live session", "/user", live, 200, 0, float64(42)},
		{"anonymous viewer", "/viewer", "", 200, 0, float64(0)},
		{"a viewer whose session is gone", "/viewer", "nonexistent-session", 200, 0, float64(0)},
		{"a signed-in viewer", "/viewer", live, 200, 0, float64(42)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := ta.Request(t, http.MethodGet, tc.path, "", tc.session)
			got := testutil.ParseResponse(t, resp)
			assert.Equal(t, tc.status, resp.StatusCode)
			assert.Equal(t, tc.code, got.Code)
			assert.Equal(t, tc.data, got.Data)
		})
	}
}

func TestNeedReadsBothRoleSets(t *testing.T) {
	ta := testutil.NewTestApp(t)
	httpapi.Get(ta.User().Need(perm.TrustReview), "/moderate", "", whoami)
	httpapi.Get(ta.User().Need(perm.SettingManage), "/administer", "", whoami)

	user := ta.CreateTestSession(t, 1, "user")
	moderator := ta.CreateTestSession(t, 2, "moderator")
	siteModerator := ta.CreateTestSessionSiteRoles(t, 3, nil, []string{"moderator"})
	admin := ta.CreateTestSession(t, 4, "admin")

	for _, tc := range []struct {
		name, path, session string
		status              int
	}{
		{"a reader is refused", "/moderate", user, http.StatusForbidden},
		{"a moderator may moderate", "/moderate", moderator, http.StatusOK},
		{"a site role counts like a global one", "/moderate", siteModerator, http.StatusOK},
		{"a site moderator is no admin", "/administer", siteModerator, http.StatusForbidden},
		{"an admin may administer", "/administer", admin, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := ta.Request(t, http.MethodGet, tc.path, "", tc.session)
			assert.Equal(t, tc.status, resp.StatusCode)
			if tc.status == http.StatusForbidden {
				assert.Equal(t, 40300, testutil.ParseResponse(t, resp).Code)
			}
		})
	}
}

func TestCreateSessionThenDestroySession(t *testing.T) {
	ta := testutil.NewTestApp(t)
	ctx := t.Context()

	cookie, err := middleware.CreateSession(ctx, ta.RDB, &middleware.SessionData{UserInfo: middleware.UserInfo{ID: 99, Sub: "test-sub"}})
	require.NoError(t, err)
	assert.Equal(t, middleware.SessionCookieName, cookie.Name)
	assert.True(t, cookie.HttpOnly)

	raw, err := ta.RDB.Get(ctx, middleware.SessionPrefix+cookie.Value).Bytes()
	require.NoError(t, err)
	var session middleware.SessionData
	require.NoError(t, json.Unmarshal(raw, &session))
	assert.Equal(t, 99, session.ID)

	assert.Negative(t, middleware.DestroySession(ctx, ta.RDB, cookie.Value).MaxAge)
	assert.Error(t, ta.RDB.Get(ctx, middleware.SessionPrefix+cookie.Value).Err())
}

func TestIdentityHelpers(t *testing.T) {
	assert.Nil(t, middleware.GetUser(t.Context()))
	assert.Empty(t, middleware.GetAccessToken(t.Context()))

	ta := testutil.NewTestApp(t)
	type seen struct {
		ID        int      `json:"id"`
		Roles     []string `json:"roles"`
		Moderator bool     `json:"moderator"`
	}
	httpapi.Get(ta.User(), "/helpers", "", func(ctx context.Context, _ *struct{}) (*seen, error) {
		return &seen{middleware.MustGetUser(ctx).ID, middleware.EffectiveRoles(ctx), middleware.HasRole(ctx, "moderator")}, nil
	})
	session := ta.CreateTestSessionSiteRoles(t, 7, []string{"user"}, []string{"moderator"})
	got := testutil.ParseResponse(t, ta.Request(t, http.MethodGet, "/helpers", "", session))
	assert.Equal(t, map[string]any{"id": float64(7), "roles": []any{"user", "moderator"}, "moderator": true}, got.Data)
}
