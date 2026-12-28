package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kun-galgame-patch-api/pkg/errors"
)

// onceWriter fails the test on the second WriteHeader net/http would log.
type onceWriter struct {
	http.ResponseWriter
	t     *testing.T
	wrote bool
}

func (w *onceWriter) WriteHeader(status int) {
	if w.wrote {
		w.t.Errorf("a second WriteHeader(%d) reached net/http", status)
	}
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}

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
		case "/left":
			// What huma does when the reader leaves while a body is written.
			w.WriteHeader(http.StatusOK)
			w.WriteHeader(errors.StatusReaderLeft)
		case "/slow":
			time.Sleep(20 * time.Millisecond)
		}
	}))
	for _, path := range []string{"/", "/slow", "/refused", "/broken", "/left", "/healthz"} {
		h.ServeHTTP(&onceWriter{ResponseWriter: httptest.NewRecorder(), t: t}, httptest.NewRequest(http.MethodGet, path, nil))
	}
	traffic.report()
	if got := out.String(); !strings.Contains(got, "requests=5 2xx=2 3xx=0 4xx=1 5xx=1 left=1") || !strings.Contains(got, `slowest="GET /slow"`) {
		t.Errorf("reported %q", got)
	}

	out.Reset()
	traffic.report()
	if out.Len() != 0 {
		t.Errorf("a quiet minute reported %q", out.String())
	}
}
