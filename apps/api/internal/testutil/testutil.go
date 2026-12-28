package testutil

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/errors"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/response"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// TestApp serves the operations a test registers on its Router, behind the same
// middleware production puts in front of them.
type TestApp struct {
	httpapi.Router
	RDB *redis.Client
	MR  *miniredis.Miniredis

	handler http.Handler
}

// Answer is the envelope with its data undecoded into any one type.
type Answer = response.Envelope[any]

func NewTestApp(t *testing.T) *TestApp {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	mux := httpapi.NewMux(func(w http.ResponseWriter, _ *http.Request, status int) {
		response.Write(w, errors.New(status*100, http.StatusText(status), status))
	}, httpapi.Literals...)
	return &TestApp{
		Router:  httpapi.New(mux, middleware.NewGuard(rdb, config.OAuthConfig{})),
		RDB:     rdb,
		MR:      mr,
		handler: middleware.Request(mux),
	}
}

// Test serves one request. A path may leave /api/v1 out.
func (ta *TestApp) Test(req *http.Request) *http.Response {
	if !strings.HasPrefix(req.URL.Path, httpapi.Prefix) {
		req.URL.Path = httpapi.Prefix + req.URL.Path
		if req.URL.RawPath != "" {
			req.URL.RawPath = httpapi.Prefix + req.URL.RawPath
		}
	}
	rec := httptest.NewRecorder()
	ta.handler.ServeHTTP(rec, req)
	return rec.Result()
}

func SignIn(req *http.Request, sessionID string) *http.Request {
	req.AddCookie(&http.Cookie{Name: middleware.SessionCookieName, Value: sessionID})
	return req
}

func (ta *TestApp) CreateTestSession(t *testing.T, userID int, roles ...string) string {
	t.Helper()
	sessionID := fmt.Sprintf("test-session-%d-%d", userID, time.Now().UnixNano())
	session := middleware.SessionData{
		UserInfo: middleware.UserInfo{
			ID:  userID,
			Sub: fmt.Sprintf("test-sub-%d", userID),
		},
		OAuthAccessToken: fakeJWTWithRoles(roles),
	}
	data, _ := json.Marshal(session)
	ta.RDB.Set(context.Background(), middleware.SessionPrefix+sessionID, data, middleware.SessionTTL)
	return sessionID
}

func (ta *TestApp) CreateTestSessionSiteRoles(t *testing.T, userID int, roles, siteRoles []string) string {
	t.Helper()
	sessionID := fmt.Sprintf("test-session-%d-%d", userID, time.Now().UnixNano())
	session := middleware.SessionData{
		UserInfo: middleware.UserInfo{
			ID:  userID,
			Sub: fmt.Sprintf("test-sub-%d", userID),
		},
		OAuthAccessToken: fakeJWTWithClaims(roles, siteRoles),
	}
	data, _ := json.Marshal(session)
	ta.RDB.Set(context.Background(), middleware.SessionPrefix+sessionID, data, middleware.SessionTTL)
	return sessionID
}

func fakeJWTWithRoles(roles []string) string {
	return fakeJWTWithClaims(roles, nil)
}

func fakeJWTWithClaims(roles, siteRoles []string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims := map[string]any{"roles": roles}
	if siteRoles != nil {
		claims["site_roles"] = siteRoles
	}
	payloadJSON, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(payloadJSON)
	return header + "." + payload + ".sig"
}

func (ta *TestApp) Request(t *testing.T, method, path string, body string, sessionID string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		SignIn(req, sessionID)
	}
	return ta.Test(req)
}

func ParseResponse(t *testing.T, resp *http.Response) Answer {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var r Answer
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("failed to parse response: %s, body: %s", err, string(body))
	}
	return r
}

func ReadBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return string(body)
}
