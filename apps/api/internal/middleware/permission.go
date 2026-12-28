package middleware

import (
	"context"
	"slices"

	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/response"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

func RequirePermission(p perm.Permission) func(huma.Context, func(huma.Context)) {
	return RequireAnyPermission(p)
}

// RequireAnyPermission over more than one key is a floor, not a gate: each
// route behind it still names its own permission.
func RequireAnyPermission(ps ...perm.Permission) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		var refusal *errors.AppError
		switch c := ctx.Context(); {
		case GetUser(c) == nil:
			refusal = errors.ErrUnauthorized()
		case !slices.ContainsFunc(ps, func(p perm.Permission) bool { return Can(c, p) }):
			refusal = errors.ErrForbidden()
		default:
			next(ctx)
			return
		}
		_, w := humago.Unwrap(ctx)
		response.Write(w, refusal)
	}
}

func Can(ctx context.Context, p perm.Permission) bool {
	return GetUser(ctx) != nil && perm.CanUser(GetUserID(ctx), EffectiveRoles(ctx), p)
}

func Permissions(ctx context.Context) []perm.Permission {
	if GetUser(ctx) == nil {
		return []perm.Permission{}
	}
	return perm.Effective(GetUserID(ctx), EffectiveRoles(ctx))
}
