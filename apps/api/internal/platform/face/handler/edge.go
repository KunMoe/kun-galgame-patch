package handler

import (
	"bytes"
	"fmt"
	"hash/crc32"
	"net/http"
	"strings"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/problem"
)

// CORS is deliberately not the site's. The site allows a fixed origin list and
// sends credentials; the face is a public read API with no cookies, so it allows
// any origin and no credentials. Preflight is answered here for completeness,
// though a browser cannot get one past the gateway: an OPTIONS request carries
// no API key, so ForwardAuth refuses it before it arrives. That is intended; an
// nmk_ key does not belong in a browser.
func CORS() middleware.CORSPolicy {
	return middleware.CORSPolicy{
		Allow:   func(string) string { return "*" },
		Methods: "GET, OPTIONS",
		Headers: "Authorization, X-API-Key, Accept, If-None-Match",
		Expose: strings.Join([]string{
			"ETag", "X-Request-ID",
			"X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset",
			"X-Quota-Limit", "X-Quota-Remaining", "Retry-After",
		}, ", "),
	}
}

// Refuse is the face's 404, 405 and 500: the site's envelope here would be the
// second error dialect the face exists to avoid.
func Refuse(w http.ResponseWriter, r *http.Request, status int) {
	code := problem.CodeInternalError
	switch status {
	case http.StatusNotFound:
		code = problem.CodeNotFound
	case http.StatusMethodNotAllowed:
		code = problem.CodeMethodNotAllowed
	}
	problem.Write(w, r, problem.New(code, ""))
}

var etagTable = crc32.MakeTable(0xD5828281)

// withETag keeps the tags callers already hold: length and CRC-32Q, as the
// middleware this replaced computed them.
func withETag(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buffered := &bufferedWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(buffered, r)
		body := buffered.body.Bytes()
		if buffered.status == http.StatusOK {
			tag := fmt.Sprintf(`"%d-%d"`, len(body), crc32.Checksum(body, etagTable))
			w.Header().Set("ETag", tag)
			if held := r.Header.Get("If-None-Match"); strings.Contains(held, tag) {
				w.Header().Del("Content-Type")
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.WriteHeader(buffered.status)
		_, _ = w.Write(body)
	})
}

type bufferedWriter struct {
	http.ResponseWriter
	body   bytes.Buffer
	status int
}

func (w *bufferedWriter) WriteHeader(status int)      { w.status = status }
func (w *bufferedWriter) Write(b []byte) (int, error) { return w.body.Write(b) }
