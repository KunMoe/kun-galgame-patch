// Package reqinfo carries what a log line or a rate limit needs to know about
// the request a context belongs to.
package reqinfo

import "context"

type Info struct {
	Method string
	Path   string
	IP     string
}

type key struct{}

func With(ctx context.Context, info Info) context.Context {
	return context.WithValue(ctx, key{}, info)
}

func From(ctx context.Context) Info {
	info, _ := ctx.Value(key{}).(Info)
	return info
}
