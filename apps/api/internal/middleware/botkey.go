package middleware

import (
	"crypto/subtle"
	"strings"

	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

func BotKey(key string) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		scheme, token, ok := strings.Cut(ctx.Header("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" ||
			subtle.ConstantTimeCompare([]byte(token), []byte(key)) != 1 {
			_, w := humago.Unwrap(ctx)
			response.Write(w, errors.ErrUnauthorized())
			return
		}
		next(ctx)
	}
}
