package middleware

import (
	"fmt"
	"time"

	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/reqinfo"
	"kun-galgame-patch-api/pkg/response"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

// Limit counts per signed-in user, or per address for everyone else, so it
// belongs behind User or Viewer.
func (g *Guard) Limit(name string, maxRequests int, window time.Duration) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		c := ctx.Context()
		key := fmt.Sprintf("ratelimit:%s:ip:%s", name, reqinfo.From(c).IP)
		if userID := GetUserID(c); userID > 0 {
			key = fmt.Sprintf("ratelimit:%s:user:%d", name, userID)
		}

		// Expiry set only on the first hit let a key outlive its window for
		// good: production held moyu counters with no TTL at 5,398 to
		// 1,429,391 on 2026-10-23, each answering 429 forever. EXPIRE NX on
		// every hit restores a missing TTL without extending a live one.
		pipe := g.rdb.TxPipeline()
		hits := pipe.Incr(c, key)
		pipe.ExpireNX(c, key, window)
		if _, err := pipe.Exec(c); err == nil && hits.Val() > int64(maxRequests) {
			_, w := humago.Unwrap(ctx)
			response.Write(w, errors.ErrTooManyRequests(""))
			return
		}
		next(ctx)
	}
}
