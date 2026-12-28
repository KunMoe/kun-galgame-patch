package middleware

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/redis/go-redis/v9"
)

// ID is the same integer in OAuth and this database; never translate or renumber it.
type UserInfo struct {
	ID  int    `json:"id"`
	Sub string `json:"sub"`
}

type SessionData struct {
	UserInfo
	OAuthAccessToken  string `json:"oauth_access_token"`
	OAuthRefreshToken string `json:"oauth_refresh_token"`
	OAuthExpiresAt    int64  `json:"oauth_expires_at"`
}

const (
	// Cookie names and Redis prefixes must stay site-specific. Localhost cookies
	// ignore ports; sharing them caused client_id_mismatch logouts.
	SessionCookieName  = "moyu_session"
	SessionTTL         = 90 * 24 * time.Hour
	SessionPrefix      = "moyu:session:"
	sessionRenewPrefix = "moyu:session-renew:"
)

func RevokeUserSessions(ctx context.Context, rdb *redis.Client, userID int) (int, error) {
	var (
		cursor  uint64
		deleted int
	)
	for {
		keys, next, err := rdb.Scan(ctx, cursor, SessionPrefix+"*", 200).Result()
		if err != nil {
			return deleted, err
		}
		for _, key := range keys {
			val, gerr := rdb.Get(ctx, key).Result()
			if gerr != nil {
				continue
			}
			var s SessionData
			if json.Unmarshal([]byte(val), &s) != nil {
				continue
			}
			if s.ID == userID {
				if rdb.Del(ctx, key).Err() == nil {
					deleted++
				}
			}
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
	return deleted, nil
}

// Guard decides who a request belongs to. Its zero value registers routes for
// the OpenAPI document and serves none.
type Guard struct {
	rdb   *redis.Client
	oauth config.OAuthConfig
}

func NewGuard(rdb *redis.Client, oauth config.OAuthConfig) *Guard {
	return &Guard{rdb: rdb, oauth: oauth}
}

func (g *Guard) User(ctx huma.Context, next func(huma.Context)) {
	g.admit(ctx, next, true)
}

// Viewer reads a dead session as anonymous, and nothing else: a reader whose
// session could not be read is not a stranger. Read as one, an owner gets a
// stranger's view of their private folders, which is how 3953 readers saw an
// empty 收藏 tab when the route was registered without this middleware.
func (g *Guard) Viewer(ctx huma.Context, next func(huma.Context)) {
	g.admit(ctx, next, false)
}

func (g *Guard) admit(ctx huma.Context, next func(huma.Context), required bool) {
	r, w := humago.Unwrap(ctx)
	signedIn, refusal := g.signIn(w, r, required)
	if refusal != nil {
		response.Write(w, refusal)
		return
	}
	next(huma.WithContext(ctx, signedIn))
}

// UserHTTP is User for a route that is not a huma operation.
func (g *Guard) UserHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signedIn, refusal := g.signIn(w, r, true)
		if refusal != nil {
			response.Write(w, refusal)
			return
		}
		next.ServeHTTP(w, r.WithContext(signedIn))
	})
}

func (g *Guard) signIn(w http.ResponseWriter, r *http.Request, required bool) (context.Context, *errors.AppError) {
	ctx := r.Context()
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		if required {
			return nil, errors.ErrUnauthorized()
		}
		return ctx, nil
	}
	// OAuth rotates the refresh token as it answers, so a reader who leaves
	// mid-refresh must not cancel saving the new one: the next refresh would be
	// refused and log them out.
	detached := context.WithoutCancel(ctx)
	session, err := g.liveSession(detached, w, cookie.Value)
	switch {
	case stderrors.Is(err, errNoSession) && required:
		return nil, errors.ErrAuthExpired()
	case stderrors.Is(err, errNoSession):
		return ctx, nil
	case err != nil:
		return nil, sessionFailure(ctx, err)
	}
	g.renewSlidingSession(detached, w, cookie.Value)
	return WithSession(ctx, session), nil
}

type identity struct {
	user        UserInfo
	roles       []string
	siteRoles   []string
	accessToken string
}

type identityKey struct{}

func WithSession(ctx context.Context, session *SessionData) context.Context {
	roles, siteRoles := decodeJWTClaims(session.OAuthAccessToken)
	return context.WithValue(ctx, identityKey{}, &identity{
		user: session.UserInfo, roles: roles, siteRoles: siteRoles, accessToken: session.OAuthAccessToken,
	})
}

func identityOf(ctx context.Context) *identity {
	id, _ := ctx.Value(identityKey{}).(*identity)
	return id
}

func GetUser(ctx context.Context) *UserInfo {
	if id := identityOf(ctx); id != nil {
		return &id.user
	}
	return nil
}

// MustGetUser is for operations registered behind User.
func MustGetUser(ctx context.Context) *UserInfo { return &identityOf(ctx).user }

func GetUserID(ctx context.Context) int {
	if id := identityOf(ctx); id != nil {
		return id.user.ID
	}
	return 0
}

func GetAccessToken(ctx context.Context) string {
	if id := identityOf(ctx); id != nil {
		return id.accessToken
	}
	return ""
}

func GetRoles(ctx context.Context) []string {
	if id := identityOf(ctx); id != nil {
		return id.roles
	}
	return nil
}

func GetSiteRoles(ctx context.Context) []string {
	if id := identityOf(ctx); id != nil {
		return id.siteRoles
	}
	return nil
}

func EffectiveRoles(ctx context.Context) []string {
	if id := identityOf(ctx); id != nil {
		return mergeRoles(id.roles, id.siteRoles)
	}
	return nil
}

func mergeRoles(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	out := append([]string(nil), a...)
	for _, r := range b {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

func HasRole(ctx context.Context, role string) bool {
	return slices.Contains(EffectiveRoles(ctx), role)
}

var superAdminRoles = []string{"admin", "ren"}

func IsAdmin(ctx context.Context) bool {
	return slices.ContainsFunc(EffectiveRoles(ctx), func(role string) bool {
		return slices.Contains(superAdminRoles, role)
	})
}

var SecureCookies = true

func sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     SessionCookieName,
		Value:    value,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   SecureCookies,
		SameSite: http.SameSiteLaxMode,
		Path:     "/",
	}
}

func CreateSession(ctx context.Context, rdb *redis.Client, session *SessionData) (*http.Cookie, error) {
	sessionID, err := generateSessionID()
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(session)
	if err != nil {
		return nil, err
	}
	if err := rdb.Set(ctx, SessionPrefix+sessionID, data, SessionTTL).Err(); err != nil {
		return nil, err
	}
	return sessionCookie(sessionID, int(SessionTTL.Seconds())), nil
}

func (g *Guard) renewSlidingSession(ctx context.Context, w http.ResponseWriter, sessionID string) {
	if ok, _ := g.rdb.SetNX(ctx, sessionRenewPrefix+sessionID, "1", SessionTTL/2).Result(); !ok {
		return
	}
	g.rdb.Expire(ctx, SessionPrefix+sessionID, SessionTTL)
	http.SetCookie(w, sessionCookie(sessionID, int(SessionTTL.Seconds())))
}

// DestroySession answers the cookie that clears the browser's copy.
func DestroySession(ctx context.Context, rdb *redis.Client, sessionID string) *http.Cookie {
	if sessionID != "" {
		rdb.Del(ctx, SessionPrefix+sessionID)
	}
	return sessionCookie("", -1)
}

func generateSessionID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func decodeJWTClaims(token string) (roles, siteRoles []string) {
	if token == "" {
		return nil, nil
	}
	parts := strings.SplitN(token, ".", 3)
	if len(parts) < 2 {
		return nil, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		payload, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil, nil
		}
	}
	var claims struct {
		Roles     []string `json:"roles"`
		SiteRoles []string `json:"site_roles"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, nil
	}
	return claims.Roles, claims.SiteRoles
}
