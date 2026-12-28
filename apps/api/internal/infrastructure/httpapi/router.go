package httpapi

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"time"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/response"

	"github.com/danielgtaylor/huma/v2"
)

const (
	sessionScheme = "session"
	botScheme     = "bot"

	maxBodyBytes    = 10 << 20
	bodyReadTimeout = 2 * time.Minute
)

// Router registers operations. Each method returns a narrower router, so a
// route reads as what it takes to be served:
//
//	httpapi.Put(r.User().Need(perm.ResourceReorder), "/patch/{id}/resource/order", ...)
type Router struct {
	api     huma.API
	guard   *middleware.Guard
	applied []func(*huma.Operation)
}

func (r Router) API() huma.API { return r.api }

func (r Router) with(apply func(*huma.Operation)) Router {
	r.applied = append(slices.Clip(r.applied), apply)
	return r
}

func (r Router) behind(mw func(huma.Context, func(huma.Context)), security ...map[string][]string) Router {
	return r.with(func(op *huma.Operation) {
		op.Middlewares = append(op.Middlewares, mw)
		op.Security = append(op.Security, security...)
	})
}

func (r Router) Tag(tag string) Router {
	return r.with(func(op *huma.Operation) { op.Tags = []string{tag} })
}

// User serves signed-in readers only.
func (r Router) User() Router {
	return r.behind(r.guard.User, map[string][]string{sessionScheme: {}})
}

// Viewer serves everyone and knows the reader when they are signed in.
func (r Router) Viewer() Router {
	return r.behind(r.guard.Viewer, map[string][]string{}, map[string][]string{sessionScheme: {}})
}

func (r Router) Bot(key string) Router {
	return r.behind(middleware.BotKey(key), map[string][]string{botScheme: {}})
}

func (r Router) Need(p perm.Permission) Router {
	return r.behind(middleware.RequirePermission(p)).with(func(op *huma.Operation) {
		op.Description = "Needs the `" + string(p) + "` permission."
	})
}

func (r Router) NeedAny(ps ...perm.Permission) Router {
	return r.behind(middleware.RequireAnyPermission(ps...))
}

func (r Router) Limit(name string, maxRequests int, window time.Duration) Router {
	return r.behind(r.guard.Limit(name, maxRequests, window))
}

func (r Router) MaxBody(n int64) Router {
	return r.with(func(op *huma.Operation) { op.MaxBodyBytes = n })
}

func (r Router) operation(method, path, summary string) huma.Operation {
	op := huma.Operation{
		OperationID:     huma.GenerateOperationID(method, path, struct{}{}),
		Method:          method,
		Path:            path,
		Summary:         summary,
		MaxBodyBytes:    maxBodyBytes,
		BodyReadTimeout: bodyReadTimeout,
	}
	for _, apply := range r.applied {
		apply(&op)
	}
	return op
}

// Handle registers an operation that shapes its own response: extra headers, a
// cookie, or bytes instead of the envelope.
func Handle[I, O any](r Router, method, path, summary string, h func(context.Context, *I) (*O, error)) {
	mustBeReadable(reflect.TypeFor[I](), path)
	huma.Register(r.api, r.operation(method, path, summary), func(ctx context.Context, in *I) (*O, error) {
		out, err := h(ctx, in)
		if err != nil {
			return nil, failure(ctx, err)
		}
		return out, nil
	})
}

type enveloped[T any] struct {
	Body response.Envelope[T]
}

func operate[I, O any](r Router, method, path, summary string, h func(context.Context, *I) (O, error)) {
	Handle(r, method, path, summary, func(ctx context.Context, in *I) (*enveloped[O], error) {
		data, err := h(ctx, in)
		if err != nil {
			return nil, err
		}
		out := &enveloped[O]{Body: response.OK(data)}
		if said, ok := any(data).(Message); ok {
			out.Body.Message = string(said)
		}
		return out, nil
	})
}

func Get[I, O any](r Router, path, summary string, h func(context.Context, *I) (O, error)) {
	operate(r, http.MethodGet, path, summary, h)
}

func Post[I, O any](r Router, path, summary string, h func(context.Context, *I) (O, error)) {
	operate(r, http.MethodPost, path, summary, h)
}

func Put[I, O any](r Router, path, summary string, h func(context.Context, *I) (O, error)) {
	operate(r, http.MethodPut, path, summary, h)
}

func Patch[I, O any](r Router, path, summary string, h func(context.Context, *I) (O, error)) {
	operate(r, http.MethodPatch, path, summary, h)
}

func Delete[I, O any](r Router, path, summary string, h func(context.Context, *I) (O, error)) {
	operate(r, http.MethodDelete, path, summary, h)
}

// huma passes over an embedded struct whose type is unexported, so its
// parameters would be neither read nor published.
func mustBeReadable(t reflect.Type, path string) {
	for i := range t.NumField() {
		if f := t.Field(i); f.Anonymous && !f.IsExported() {
			panic(path + ": " + t.String() + " embeds unexported " + f.Type.String())
		}
	}
}
