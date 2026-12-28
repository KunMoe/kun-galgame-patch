package middleware

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Traffic logs one line a minute saying how many requests were answered, how,
// and how long they took. Nothing else in production records any of it: the
// proxy's access log is off, because it wrote 7.6 GB a day for nobody to read.
type Traffic struct {
	mu     sync.Mutex
	status [6]int
	took   []time.Duration
}

func (t *Traffic) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		start, seen := time.Now(), &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(seen, r)
		// A stream is open for as long as its answer is being written, which says
		// nothing about how fast this service is.
		if !strings.HasPrefix(seen.Header().Get("Content-Type"), "text/event-stream") {
			t.count(seen.status, time.Since(start))
		}
	})
}

func (t *Traffic) count(status int, took time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status[min(status/100, len(t.status)-1)]++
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
	status, took := t.status, t.took
	t.status, t.took = [6]int{}, nil
	t.mu.Unlock()
	if len(took) == 0 {
		return
	}
	slices.Sort(took)
	at := func(percent int) int64 { return took[(len(took)-1)*percent/100].Milliseconds() }
	slog.Info("traffic", "requests", len(took), "2xx", status[2], "3xx", status[3], "4xx", status[4], "5xx", status[5],
		"p50_ms", at(50), "p95_ms", at(95), "max_ms", at(100))
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
