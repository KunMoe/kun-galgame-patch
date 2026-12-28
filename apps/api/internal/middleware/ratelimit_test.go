package middleware_test

import (
	"net/http"
	"testing"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/testutil"

	"github.com/stretchr/testify/assert"
)

func TestRateLimit_AllowsWithinLimit(t *testing.T) {
	ta := testutil.NewTestApp(t)

	httpapi.Get(ta.Limit("test", 3, time.Minute), "/limited", "", whoami)

	for i := 0; i < 3; i++ {
		resp := ta.Request(t, http.MethodGet, "/limited", "", "")
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	}
}

func TestRateLimit_BlocksOverLimit(t *testing.T) {
	ta := testutil.NewTestApp(t)

	httpapi.Get(ta.Limit("test2", 2, time.Minute), "/limited", "", whoami)

	ta.Request(t, http.MethodGet, "/limited", "", "")
	ta.Request(t, http.MethodGet, "/limited", "", "")

	resp := ta.Request(t, http.MethodGet, "/limited", "", "")
	assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)

	r := testutil.ParseResponse(t, resp)
	assert.Equal(t, 42900, r.Code)
}

func TestRateLimit_AKeyWithoutExpiryHeals(t *testing.T) {
	ta := testutil.NewTestApp(t)
	httpapi.Get(ta.Limit("test3", 2, time.Minute), "/limited", "", whoami)
	key := "ratelimit:test3:ip:192.0.2.1"
	assert.NoError(t, ta.MR.Set(key, "1429391"))

	resp := ta.Request(t, http.MethodGet, "/limited", "", "")
	assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
	assert.Equal(t, time.Minute, ta.MR.TTL(key))

	ta.MR.FastForward(time.Minute)
	resp = ta.Request(t, http.MethodGet, "/limited", "", "")
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestRateLimit_LaterHitsDoNotExtendTheWindow(t *testing.T) {
	ta := testutil.NewTestApp(t)
	httpapi.Get(ta.Limit("test4", 5, time.Minute), "/limited", "", whoami)
	key := "ratelimit:test4:ip:192.0.2.1"
	ta.Request(t, http.MethodGet, "/limited", "", "")
	ta.MR.FastForward(40 * time.Second)
	ta.Request(t, http.MethodGet, "/limited", "", "")
	assert.Equal(t, 20*time.Second, ta.MR.TTL(key))
}
