// Package handler is the HTTP edge of the public developer-platform face. Its
// contract is written by hand in docs/open-api/moyu-openapi.yaml, which
// service/spec_test.go holds the parser to.
//
// It reads no credential. The gateway has already decided who may call:
// Traefik runs ForwardAuth against oauth's
// /internal/devapi/forward-auth?face=moyu, which validates the nmk_ key,
// spends the key's rate and quota budget and meters the admitted request.
// Nothing reaches here unkeyed from the public internet, and every answer but
// the file route's is the same for every caller -- which is what makes the
// rest of the face cacheable.
package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"kun-galgame-patch-api/internal/platform/face"
	"kun-galgame-patch-api/internal/platform/face/service"
	"kun-galgame-patch-api/pkg/problem"
)

type Handler struct {
	svc *service.Service
}

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

type mux interface {
	Handle(pattern string, h http.Handler)
}

// Mount has no rate limiter: the only client address this service can see is
// Traefik's, so an IP limiter would put every application on one budget. The
// real per-key budget is spent at the gateway before the request arrives.
func (h *Handler) Mount(m mux) {
	for path, read := range map[string]operation{
		"/patches":                {cacheShared, h.listPatches},
		"/patches/{id}":           {cacheShared, h.getPatch},
		"/patches/{id}/resources": {cacheShared, h.listPatchResources},
		"/resources/{id}":         {cacheShared, h.getResource},
		"/resources/{id}/file":    {"private, no-store", h.getResourceFile},
		"/changes":                {"no-store", h.listChanges},
	} {
		m.Handle("GET "+face.Prefix+path, withETag(read))
	}
}

// cacheShared matches catalog /v2's public lane verbatim. Every response it is
// set on is viewer-independent, so a shared cache is correct; the cost, accepted
// by infra in §16.5, is that a request Cloudflare answers is one the platform
// never meters. The file route answers no-store instead: a shared copy would
// hand its link and password to callers the gateway never checked. So does the
// change feed, whose cached tail would hide new changes.
const cacheShared = "public, max-age=300, s-maxage=1800, stale-while-revalidate=3600"

type operation struct {
	cache string
	read  func(*http.Request) (any, *problem.Problem)
}

func (o operation) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", o.cache)
	w.Header().Set("Vary", "Accept-Encoding, Origin")
	out, prob := o.read(r)
	if prob != nil {
		problem.Write(w, r, prob)
		return
	}
	body, err := json.Marshal(out)
	if err != nil {
		slog.Error("face answer does not marshal", "path", r.URL.Path, "error", err)
		problem.Write(w, r, problem.New(problem.CodeInternalError, ""))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

func (h *Handler) listPatches(r *http.Request) (any, *problem.Problem) {
	q, prob := service.ParsePatchQuery(r.URL.Query())
	if prob != nil {
		return nil, prob
	}
	out, prob := h.svc.ListPatches(r.Context(), q)
	return out, prob
}

func (h *Handler) getPatch(r *http.Request) (any, *problem.Problem) {
	id, prob := pathID(r)
	if prob != nil {
		return nil, prob
	}
	include, prob := service.ParseInclude(r.URL.Query(), service.PatchIncludes)
	if prob != nil {
		return nil, prob
	}
	out, prob := h.svc.GetPatch(r.Context(), id, include)
	return out, prob
}

func (h *Handler) listPatchResources(r *http.Request) (any, *problem.Problem) {
	params := r.URL.Query()
	id, prob := pathID(r)
	if prob != nil {
		return nil, prob
	}
	include, prob := service.ParseInclude(params, service.ResourceIncludes)
	if prob != nil {
		return nil, prob
	}
	types, prob := service.ParseResourceTypes(params)
	if prob != nil {
		return nil, prob
	}
	limit, prob := service.ParseLimit(params, false)
	if prob != nil {
		return nil, prob
	}
	offset, prob := service.ParseCursor(params)
	if prob != nil {
		return nil, prob
	}
	includeTotal, prob := service.ParseBool(params, "include_total", false)
	if prob != nil {
		return nil, prob
	}
	out, prob := h.svc.ListPatchResources(r.Context(), id, types, offset, limit, include, includeTotal)
	return out, prob
}

func (h *Handler) getResource(r *http.Request) (any, *problem.Problem) {
	id, prob := pathID(r)
	if prob != nil {
		return nil, prob
	}
	include, prob := service.ParseInclude(r.URL.Query(), service.ResourceIncludes)
	if prob != nil {
		return nil, prob
	}
	out, prob := h.svc.GetResource(r.Context(), id, include)
	return out, prob
}

func (h *Handler) listChanges(r *http.Request) (any, *problem.Problem) {
	params := r.URL.Query()
	after, prob := service.ParseChangeCursor(params)
	if prob != nil {
		return nil, prob
	}
	limit, prob := service.ParseLimit(params, false)
	if prob != nil {
		return nil, prob
	}
	out, prob := h.svc.ListChanges(r.Context(), after, limit)
	return out, prob
}

const filesScope = "moyu:files"

func (h *Handler) getResourceFile(r *http.Request) (any, *problem.Problem) {
	// Trusted only because docker-compose.prod.yml lists X-NextMoe-Scopes in the
	// forwardauth authResponseHeaders: Traefik overwrites a listed header and
	// passes an unlisted one through exactly as the client sent it.
	if !slices.Contains(strings.Fields(r.Header.Get("X-NextMoe-Scopes")), filesScope) {
		return nil, problem.New(problem.CodeScopeRequired,
			"this operation needs the "+filesScope+" scope, which an operator grants")
	}
	id, prob := pathID(r)
	if prob != nil {
		return nil, prob
	}
	out, prob := h.svc.GetResourceFile(r.Context(), id)
	return out, prob
}

// pathID refuses a non-numeric id rather than looking it up and answering 404.
// The two are different answers: one says this URL is malformed, the other says
// nothing lives at a well-formed one.
func pathID(r *http.Request) (int, *problem.Problem) {
	raw := r.PathValue("id")
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, problem.Param(problem.CodeInvalidParameter, "id",
			problem.ReasonInvalidFormat, "not an id: "+raw)
	}
	return id, nil
}
