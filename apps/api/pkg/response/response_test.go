package response_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

func TestEncode(t *testing.T) {
	type row struct {
		Tags  []string       `json:"tags"`
		Extra map[string]int `json:"extra"`
	}
	for _, tc := range []struct {
		data any
		want string
	}{
		{response.OK(map[string]string{"key": "<value>"}), `{"code":0,"message":"OK","data":{"key":"\u003cvalue\u003e"}}`},
		{response.OK(row{}), `{"code":0,"message":"OK","data":{"tags":[],"extra":null}}`},
		{response.OK(response.PageOf[row](nil, 3)), `{"code":0,"message":"OK","data":{"items":[],"total":3}}`},
	} {
		var out strings.Builder
		if err := response.Encode(&out, tc.data); err != nil || out.String() != tc.want {
			t.Errorf("Encode = %s (%v), want %s", out.String(), err, tc.want)
		}
	}
}

func TestWrite(t *testing.T) {
	limited := errors.ErrTooManyRequests("慢一点")
	limited.RetryAfter = 90 * time.Second
	rec := httptest.NewRecorder()
	response.Write(rec, limited)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "90" ||
		rec.Body.String() != `{"code":42900,"message":"慢一点","data":null}` {
		t.Errorf("got %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
}
