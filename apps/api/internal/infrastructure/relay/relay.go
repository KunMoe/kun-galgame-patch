// Package relay carries a signed-in reader's request to another NextMoe service
// under their own session token, and its answer back in this site's envelope.
package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/reqinfo"
	"kun-galgame-patch-api/pkg/response"
)

const (
	requestLimit  = 10 << 20
	responseLimit = 8 << 20
)

type Service struct {
	Name string
	// Origin is empty where this deployment has no such service.
	Origin string
	// Prefix is the only part of the service readers may reach. Its process
	// also serves internal routes, such as chat's /trust/callback.
	Prefix string
	Client *http.Client
	Down   *errors.AppError
}

type Answer = response.Envelope[json.RawMessage]

// Problem words the service's own refusal: the status and answer to give for it.
type Problem func(status int, raw []byte) (int, Answer)

// Request is in, addressed to path below the service's prefix.
func (s Service) Request(ctx context.Context, in *http.Request, path string) (*http.Request, *errors.AppError) {
	token := middleware.GetAccessToken(ctx)
	if token == "" {
		return nil, errors.ErrUnauthorized()
	}
	if s.Origin == "" {
		return nil, s.Down
	}
	if path == "" || strings.Contains(path, "..") || strings.ContainsAny(path, "?#\\") {
		return nil, errors.ErrNotFound("")
	}
	query, err := url.ParseQuery(in.URL.RawQuery)
	if err != nil {
		return nil, errors.ErrBadRequest("")
	}
	// useApi appends these to every request.
	for _, name := range []string{"content_limit", "include_empty", "exclude_tag_trees", "exclude_tag_ids"} {
		query.Del(name)
	}
	target := strings.TrimRight(s.Origin, "/") + (&url.URL{Path: s.Prefix + path}).EscapedPath()
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, in.Body, requestLimit))
	if err != nil {
		return nil, errors.New(41300, "请求体过大", http.StatusRequestEntityTooLarge)
	}
	req, err := http.NewRequestWithContext(ctx, in.Method, target, bytes.NewReader(body))
	if err != nil {
		return nil, errors.ErrBadRequest("")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	// Believed only from a private peer, which this relay is.
	req.Header.Set("CF-Connecting-IP", reqinfo.From(ctx).IP)
	if ct := in.Header.Get("Content-Type"); ct != "" && len(body) > 0 {
		req.Header.Set("Content-Type", ct)
	}
	if key := in.Header.Get("Idempotency-Key"); key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return req, nil
}

// Do is nil when the service could not be reached; w has its answer by then.
func (s Service) Do(w http.ResponseWriter, client *http.Client, req *http.Request) *http.Response {
	resp, err := client.Do(req)
	if err != nil {
		slog.Warn("relay failed", "service", s.Name, "path", req.URL.Path, "error", err)
		response.Write(w, s.Down)
		return nil
	}
	return resp
}

// Forward relays one JSON exchange.
func (s Service) Forward(w http.ResponseWriter, in *http.Request, path string, problem Problem) {
	req, refused := s.Request(in.Context(), in, path)
	if refused != nil {
		response.Write(w, refused)
		return
	}
	req.Header.Set("Accept", "application/json")
	resp := s.Do(w, s.Client, req)
	if resp == nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		s.Refuse(w, resp, problem)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit))
	if err != nil {
		response.Write(w, s.Down)
		return
	}
	answer := Answer{Message: "OK"}
	if json.Valid(raw) {
		answer.Data = raw
	}
	// A 204 cannot carry the envelope: the browser drops the body and the page
	// reads undefined, which is how letmoe's 接受 button broke.
	status := resp.StatusCode
	if status == http.StatusNoContent {
		status = http.StatusOK
	}
	write(w, status, answer)
}

// Refuse answers a refusal the service made.
func (s Service) Refuse(w http.ResponseWriter, resp *http.Response, problem Problem) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit))
	if err != nil {
		response.Write(w, s.Down)
		return
	}
	if after := resp.Header.Get("Retry-After"); after != "" {
		w.Header().Set("Retry-After", after)
	}
	status, answer := problem(resp.StatusCode, raw)
	write(w, status, answer)
}

func write(w http.ResponseWriter, status int, answer Answer) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := response.Encode(w, answer); err != nil {
		slog.Debug("the client left before its answer", "error", err)
	}
}
