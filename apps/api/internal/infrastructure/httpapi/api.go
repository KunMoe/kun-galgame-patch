// Package httpapi is the site's HTTP edge: huma operations on net/http, each
// answering the {code, message, data} envelope and published in the OpenAPI
// document as it is served.
package httpapi

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/reqinfo"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/jackc/pgx/v5"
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
	api := humago.NewWithPrefix(mux, Prefix, configure(cfg))
	api.OpenAPI().Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		sessionScheme: {Type: "apiKey", In: "cookie", Name: middleware.SessionCookieName,
			Description: "Opaque session cookie set by POST /auth/oauth/callback."},
		botScheme: {Type: "http", Scheme: "bearer", Description: "The bot submission key."},
	}
	return Router{api: api, guard: guard}
}

// configure turns huma into this API: no routes of its own,
// tolerant of unknown fields, and lists that are never null.
func configure(cfg huma.Config) huma.Config {
	installEnvelope()
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath = "", "", ""
	cfg.CreateHooks = nil
	cfg.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", namer())
	cfg.AllowAdditionalPropertiesByDefault = true
	json := huma.DefaultJSONFormat
	json.Marshal = response.Encode
	cfg.Formats = map[string]huma.Format{"application/json": json, "json": json}
	return cfg
}

var installOnce sync.Once

// huma keeps its error constructor and its array default in package variables.
func installEnvelope() {
	installOnce.Do(func() {
		huma.DefaultArrayNullable = false
		huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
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
	case status >= http.StatusInternalServerError && slices.ContainsFunc(errs, database.IsNotText):
		status, msg, errs = http.StatusBadRequest, "the text holds a character that cannot be stored", nil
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
	refused := errors.ErrBadRequest(strings.Join(details, "; "))
	req := reqinfo.From(ctx)
	slog.Info("input refused", "method", req.Method, "path", req.Path, "detail", refused.Message)
	return refused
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

// Refused answers with a service's own wording, and leaves everything the service
// did not word — a database error, a failed upstream, a reader who left — to
// failure. A failed insert used to reach the reader as
// `ERROR: value too long for type character varying(17) (SQLSTATE 22001)`.
func Refused(err error, word func(string) *errors.AppError) error {
	_, worded := stderrors.AsType[*errors.AppError](err)
	_, upstreamFailed := upstream.As(err)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return errors.ErrNotFound("内容不存在或已被删除")
	case worded, upstreamFailed, database.IsFault(err):
		return err
	}
	return word(err.Error())
}

// failure is what a handler's error becomes. A handler returns an AppError for
// a refusal it words itself, and anything else as it came.
func failure(ctx context.Context, err error) error {
	refused, ok := stderrors.AsType[*errors.AppError](err)
	if ok && refused.HTTPStatus < http.StatusInternalServerError {
		return refused
	}
	// Whatever the reader's leaving broke is not a fault of this service.
	if stderrors.Is(ctx.Err(), context.Canceled) {
		return errors.ErrReaderLeft()
	}
	if ok {
		return refused
	}
	if _, ok := upstream.As(err); ok {
		return response.Upstream(ctx, err, "")
	}
	return refusal(ctx, http.StatusInternalServerError, "", err)
}
