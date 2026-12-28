package middleware

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"kun-galgame-patch-api/pkg/config"
)

// CORSPolicy answers preflights itself and leaves every other request to next.
type CORSPolicy struct {
	// Allow is the origin to echo back, "*", or "" to answer no CORS headers.
	Allow       func(origin string) string
	Methods     string
	Headers     string
	Expose      string
	Credentials bool
}

func (p CORSPolicy) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		allowed := ""
		if origin := r.Header.Get("Origin"); origin != "" {
			allowed = p.Allow(origin)
		}
		if allowed != "*" {
			h.Add("Vary", "Origin")
		}
		if allowed != "" {
			h.Set("Access-Control-Allow-Origin", allowed)
			if p.Credentials {
				h.Set("Access-Control-Allow-Credentials", "true")
			}
			if p.Expose != "" {
				h.Set("Access-Control-Expose-Headers", p.Expose)
			}
		}
		if r.Method != http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		if allowed != "" {
			h.Set("Access-Control-Allow-Methods", p.Methods)
			h.Set("Access-Control-Allow-Headers", p.Headers)
			h.Set("Access-Control-Max-Age", "86400")
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func SiteCORS(cfg config.CORSConfig) CORSPolicy {
	origins := splitOrigins(cfg.AllowOrigins)
	return CORSPolicy{
		Allow: func(origin string) string {
			if slices.Contains(origins, strings.ToLower(origin)) {
				return origin
			}
			return ""
		},
		Methods:     "GET, POST, PUT, DELETE, PATCH, OPTIONS",
		Headers:     "Origin, Content-Type, Accept, Authorization, Idempotency-Key, Last-Event-ID",
		Expose:      "X-Content-Truncated",
		Credentials: true,
	}
}

func splitOrigins(csv string) []string {
	var out []string
	for p := range strings.SplitSeq(csv, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

var hikariOriginPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^http://localhost:\d+$`),
	regexp.MustCompile(`^http://127\.0\.0\.1:\d+$`),
	regexp.MustCompile(`^https://([\w-]+\.)*himoe\.uk$`),
	regexp.MustCompile(`^https://([\w-]+\.)*hikarinagi\.com$`),
	regexp.MustCompile(`^https://([\w-]+\.)*hikarinagi\.org$`),
	regexp.MustCompile(`^https://([\w-]+\.)*shionlib\.com$`),
	regexp.MustCompile(`^https://([\w-]+\.)*touchgal\.us$`),
	regexp.MustCompile(`^https://([\w-]+\.)*touchgal\.top$`),
	regexp.MustCompile(`^https://([\w-]+\.)*touchgal\.ink$`),
	regexp.MustCompile(`^https://([\w-]+\.)*nyne\.dev$`),
	regexp.MustCompile(`^https://([\w-]+\.)*kungal\.com$`),
	regexp.MustCompile(`^https://([\w-]+\.)*kungal\.org$`),
	regexp.MustCompile(`^https://([\w-]+\.)*lycorisgal\.com$`),
	regexp.MustCompile(`^https://([\w-]+\.)*galgamex\.net$`),
	regexp.MustCompile(`^https://([\w-]+\.)*galgamex\.top$`),
	regexp.MustCompile(`^https://([\w-]+\.)*galgamex\.com$`),
	regexp.MustCompile(`^https://([\w-]+\.)*sharotto\.com$`),
	regexp.MustCompile(`^https://([\w-]+\.)*kisuacg\.moe$`),
}

func hikariOriginAllowed(origin string) bool {
	return slices.ContainsFunc(hikariOriginPatterns, func(re *regexp.Regexp) bool { return re.MatchString(origin) })
}

func HikariCORS() CORSPolicy {
	return CORSPolicy{
		Allow: func(origin string) string {
			if hikariOriginAllowed(origin) {
				return origin
			}
			return ""
		},
		Methods: "GET, OPTIONS",
		Headers: "Content-Type, Authorization",
	}
}
