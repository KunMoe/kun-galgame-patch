package middleware

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"

	"kun-galgame-patch-api/pkg/reqinfo"
)

// Recover answers a panic with onPanic, unless the response already started.
func Recover(onPanic func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tracked := &startedWriter{ResponseWriter: w}
			defer func() {
				v := recover()
				if v == nil {
					return
				}
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("panic", "error", v, "method", r.Method, "path", r.URL.Path, "stack", string(debug.Stack()))
				if !tracked.started {
					onPanic(w, r)
				}
			}()
			next.ServeHTTP(tracked, r)
		})
	}
}

type startedWriter struct {
	http.ResponseWriter
	started bool
}

func (w *startedWriter) WriteHeader(status int) {
	w.started = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *startedWriter) Write(b []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(b)
}

func (w *startedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Request names the request for logs and rate limits, and lets a write finish
// when its caller hangs up: fasthttp never cancelled one, and the writes here
// span this database and other services with no way to resume halfway.
func Request(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			ctx = context.WithoutCancel(ctx)
		}
		next.ServeHTTP(w, r.WithContext(reqinfo.With(ctx, reqinfo.Info{
			Method: r.Method, Path: r.URL.Path, IP: clientIP(r),
		})))
	})
}

// Without the header every reader was Traefik's address, so each per-IP limit
// was one bucket for the whole site: on 2026-10-23 the 60/min /resource/:id
// limit answered every anonymous request 429. Cloudflare sets CF-Connecting-IP;
// it is honored only from a private peer (Traefik, or moyu-web forwarding it on
// SSR), and is spoofable only by a request that reaches Traefik off the
// Cloudflare path.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !peer.Unmap().IsPrivate() {
		return host
	}
	if ip, err := netip.ParseAddr(r.Header.Get("CF-Connecting-IP")); err == nil {
		return ip.String()
	}
	return host
}
