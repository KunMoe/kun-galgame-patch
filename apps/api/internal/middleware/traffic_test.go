package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTrafficReportsWhatItAnswered(t *testing.T) {
	var out bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	var traffic Traffic
	h := traffic.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/refused":
			w.WriteHeader(http.StatusBadRequest)
		case "/broken":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	for _, path := range []string{"/", "/", "/refused", "/broken", "/healthz"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	traffic.report()
	if got := out.String(); !strings.Contains(got, "requests=4 2xx=2 3xx=0 4xx=1 5xx=1") {
		t.Errorf("reported %q", got)
	}

	out.Reset()
	traffic.report()
	if out.Len() != 0 {
		t.Errorf("a quiet minute reported %q", out.String())
	}
}
