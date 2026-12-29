package database

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const slowQuery = 200 * time.Millisecond

// queryTracer logs failed and slow statements by name. It never logs the
// arguments, which carry readers' text and resource passwords.
type queryTracer struct{}

type tracedQuery struct {
	name  string
	start time.Time
}

type tracerKey struct{}

func (queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, tracerKey{}, tracedQuery{name: queryName(data.SQL), start: time.Now()})
}

func (queryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	query, ok := ctx.Value(tracerKey{}).(tracedQuery)
	if !ok {
		return
	}
	elapsed := time.Since(query.start)
	switch {
	case data.Err != nil && !expected(data.Err):
		slog.Error("query failed", "query", query.name, "elapsed", elapsed.String(), "error", data.Err)
	case elapsed > slowQuery:
		slog.Warn("slow query", "query", query.name, "elapsed", elapsed.String())
	}
}

// expected names the errors that are an answer rather than a fault: the reader
// went away, a unique key refused a row and the caller turns it into 409, or
// what they sent is not text and is refused as bad input.
func expected(err error) bool {
	if errors.Is(err, context.Canceled) || IsNotText(err) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation
}

// queryName reads the `-- name: GetPatch :one` line sqlc leads every statement
// with, and falls back to the statement itself for the hand-written ones.
func queryName(sql string) string {
	rest, found := strings.CutPrefix(sql, "-- name: ")
	if !found {
		return strings.Join(strings.Fields(sql), " ")
	}
	name, _, _ := strings.Cut(rest, " ")
	return name
}
