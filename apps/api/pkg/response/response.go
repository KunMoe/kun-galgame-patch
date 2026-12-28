// Package response is the {code, message, data} envelope every /api/v1 answer
// travels in. The web app, the bots and letmoe-resource-forge all read it.
package response

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"

	"kun-galgame-patch-api/pkg/errors"
)

type Envelope[T any] struct {
	Code    int    `json:"code" doc:"0 on success"`
	Message string `json:"message"`
	Data    T      `json:"data"`
}

func OK[T any](data T) Envelope[T] {
	return Envelope[T]{Message: "OK", Data: data}
}

type Page[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

// A nil list is written as [], which is what the published schema promises.
var wireFormat = json.JoinOptions(jsonv1.DefaultOptionsV1(), json.FormatNilSliceAsNull(false))

func Encode(w io.Writer, v any) error {
	return json.MarshalWrite(w, v, wireFormat)
}

// Write answers from outside a huma operation: a middleware refusing a request,
// or the router with nothing to route it to.
func Write(w http.ResponseWriter, err *errors.AppError) {
	for name, values := range err.GetHeaders() {
		w.Header()[name] = values
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.HTTPStatus)
	if werr := Encode(w, err); werr != nil {
		slog.Debug("the client left before its answer", "error", werr)
	}
}

func PageOf[T any](items []T, total int64) Page[T] {
	return Page[T]{Items: items, Total: total}
}
