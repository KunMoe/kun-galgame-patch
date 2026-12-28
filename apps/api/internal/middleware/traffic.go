package middleware

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"kun-galgame-patch-api/pkg/errors"
)

// Traffic logs one line a minute saying how many requests were answered, how,
// and how long they took. Nothing else in production records any of it: the
// proxy's access log is off, because it wrote 7.6 GB a day for nobody to read.
type Traffic struct {
	mu      sync.Mutex
	status  [6]int
	left    int
	took    []time.Duration
	longest time.Duration
	slowest string
}

func (t *Traffic) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		start, seen := time.Now(), &statusWriter{ResponseWriter: w}
		next.ServeHTTP(seen, r)
		// A stream is open for as long as its answer is being written, which says
		// nothing about how fast this service is.
		if !strings.HasPrefix(seen.Header().Get("Content-Type"), "text/event-stream") {
			t.count(r, seen.status, time.Since(start))
		}
	})
}

func (t *Traffic) count(r *http.Request, status int, took time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch status {
	case errors.StatusReaderLeft:
		t.left++
	case 0:
		t.status[2]++
	default:
		t.status[min(status/100, len(t.status)-1)]++
	}
	if took > t.longest {
		t.longest, t.slowest = took, r.Method+" "+r.URL.Path
	}
	t.took = append(t.took, took)
}

// Start reports every minute until the returned func is called.
func (t *Traffic) Start() (stop func()) {
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				t.report()
			case <-done:
				t.report()
				return
			}
		}
	}()
	return func() { close(done) }
}

func (t *Traffic) report() {
	t.mu.Lock()
	status, left, took, slowest := t.status, t.left, t.took, t.slowest
	t.status, t.left, t.took, t.longest = [6]int{}, 0, nil, 0
	t.mu.Unlock()
	if len(took) == 0 {
		return
	}
	slices.Sort(took)
	at := func(percent int) int64 { return took[(len(took)-1)*percent/100].Milliseconds() }
	slog.Info("traffic", "requests", len(took), "2xx", status[2], "3xx", status[3], "4xx", status[4], "5xx", status[5], "left", left,
		"p50_ms", at(50), "p95_ms", at(95), "max_ms", at(100), "slowest", slowest)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

// huma answers a second time, with 499, when the reader leaves while the body
// is being written; passed on, net/http logged each as
// `http: superfluous response.WriteHeader call`.
func (w *statusWriter) WriteHeader(status int) {
	first := w.status == 0
	w.status = status
	if first {
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
