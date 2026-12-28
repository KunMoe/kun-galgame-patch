package httpapi

import (
	"net/http"
	"strings"
)

// Mux is a ServeMux that also accepts sibling patterns ServeMux refuses as
// ambiguous. /patch/{id}/comment and /patch/comment/{postId} both match
// /patch/comment/comment and neither is more specific, so each prefix in
// literals gets a ServeMux of its own that is asked instead of the main one.
type Mux struct {
	main     *http.ServeMux
	literals []literal
	refuse   func(http.ResponseWriter, *http.Request, int)
}

type literal struct {
	prefix string
	mux    *http.ServeMux
}

// NewMux takes refuse for a request no pattern accepts: 404, or 405 with Allow
// already set.
func NewMux(refuse func(http.ResponseWriter, *http.Request, int), literals ...string) *Mux {
	m := &Mux{main: http.NewServeMux(), refuse: refuse}
	for _, prefix := range literals {
		m.literals = append(m.literals, literal{prefix, http.NewServeMux()})
	}
	return m
}

func (m *Mux) owner(path string) *http.ServeMux {
	for _, l := range m.literals {
		if strings.HasPrefix(path, l.prefix) {
			return l.mux
		}
	}
	return m.main
}

func (m *Mux) Handle(pattern string, h http.Handler) {
	path := pattern[strings.IndexByte(pattern, '/'):]
	m.owner(path).Handle(pattern, h)
}

func (m *Mux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.Handle(pattern, http.HandlerFunc(h))
}

func (m *Mux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Fiber served /message/ and /message as one route, and the site has always
	// been called both ways.
	if p := r.URL.Path; len(p) > 1 && strings.HasSuffix(p, "/") {
		trimmed := *r.URL
		trimmed.Path = strings.TrimRight(p, "/")
		trimmed.RawPath = strings.TrimRight(r.URL.RawPath, "/")
		r2 := *r
		r2.URL = &trimmed
		r = &r2
	}
	mux := m.owner(r.URL.Path)
	h, pattern := mux.Handler(r)
	if pattern != "" {
		mux.ServeHTTP(w, r)
		return
	}
	probe := statusProbe{header: http.Header{}}
	h.ServeHTTP(&probe, r)
	if allow := probe.header.Get("Allow"); allow != "" {
		w.Header().Set("Allow", allow)
	}
	m.refuse(w, r, probe.status)
}

type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header         { return p.header }
func (p *statusProbe) Write(b []byte) (int, error) { return len(b), nil }
func (p *statusProbe) WriteHeader(status int)      { p.status = status }
