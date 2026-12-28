// Package httpapi is the site's HTTP edge: huma operations on net/http, each
// answering the {code, message, data} envelope and published in the OpenAPI
// document as it is served.
package httpapi

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/reqinfo"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

const Prefix = "/api/v1"

// Literals are the /patch segments that share a position with {id}.
var Literals = []string{
	Prefix + "/patch/comment/", Prefix + "/patch/resource/", Prefix + "/patch/legacy/", Prefix + "/patch/rating/",
}

// New mounts the site API on mux and returns the router every domain registers
// its operations on.
func New(mux *Mux, guard *middleware.Guard) Router {
	cfg := huma.DefaultConfig("KUN Galgame Patch API", "1.0.0")
	cfg.Info.Description = "The first-party API of moyu.moe. Every answer is an envelope: `code` is 0 on success and the site's error code otherwise."
	api := humago.NewWithPrefix(mux, Prefix, Configure(cfg))
	api.OpenAPI().Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		sessionScheme: {Type: "apiKey", In: "cookie", Name: middleware.SessionCookieName,
			Description: "Opaque session cookie set by POST /auth/oauth/callback."},
		botScheme: {Type: "http", Scheme: "bearer", Description: "The bot submission key."},
	}
	return Router{api: api, guard: guard}
}

// Configure is what every API of this service shares: no routes of huma's own,
// tolerant of unknown fields, and lists that are never null.
func Configure(cfg huma.Config) huma.Config {
	installDialects()
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath = "", "", ""
	cfg.CreateHooks = nil
	cfg.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", namer())
	cfg.AllowAdditionalPropertiesByDefault = true
	json := huma.DefaultJSONFormat
	json.Marshal = response.Encode
	cfg.Formats = map[string]huma.Format{"application/json": json, "json": json}
	return cfg
}

// Dialect turns a rejection huma makes itself into the API's error shape.
type Dialect func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError

var (
	dialects     = map[string]Dialect{}
	dialectsOnce sync.Once
)

// Speak gives every operation under prefix its own error shape. The default is
// the envelope.
func Speak(prefix string, d Dialect) { dialects[prefix] = d }

func installDialects() {
	dialectsOnce.Do(func() {
		huma.DefaultArrayNullable = false
		huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
			for prefix, speak := range dialects {
				if u := ctx.URL(); strings.HasPrefix(u.Path, prefix) {
					return speak(ctx, status, msg, errs...)
				}
			}
			return refusal(ctx.Context(), status, msg, errs...)
		}
		huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
			return refusal(context.Background(), status, msg, errs...)
		}
	})
}

// Input that does not fit the operation is 40000 whichever way it fails to fit;
// huma tells 400 and 422 apart, and no caller of this API ever has.
func refusal(ctx context.Context, status int, msg string, errs ...error) *errors.AppError {
	switch {
	case status == 0:
		return &errors.AppError{}
	case status >= http.StatusInternalServerError:
		req := reqinfo.From(ctx)
		slog.Error("Unhandled error", "error", stderrors.Join(errs...), "detail", msg, "method", req.Method, "path", req.Path)
		return errors.ErrInternal("")
	case status != http.StatusBadRequest && status != http.StatusUnprocessableEntity:
		return errors.New(status*100, http.StatusText(status), status)
	}
	details := make([]string, 0, len(errs))
	for _, err := range errs {
		details = append(details, describe(err))
	}
	if len(details) == 0 {
		details = append(details, msg)
	}
	return errors.ErrBadRequest(strings.Join(details, "; "))
}

func describe(err error) string {
	detail, ok := stderrors.AsType[*huma.ErrorDetail](err)
	if !ok {
		return err.Error()
	}
	_, field, found := strings.Cut(detail.Location, ".")
	if !found {
		return detail.Message
	}
	return field + ": " + detail.Message
}

// failure is what a handler's error becomes. A handler returns an AppError for
// a refusal it words itself, and anything else as it came.
func failure(ctx context.Context, err error) error {
	if refused, ok := stderrors.AsType[*errors.AppError](err); ok {
		return refused
	}
	if ctx.Err() != nil {
		return errors.New(49900, "Client closed the request", 499)
	}
	if _, ok := upstream.As(err); ok {
		return response.Upstream(ctx, err, "")
	}
	return refusal(ctx, http.StatusInternalServerError, "", err)
}
