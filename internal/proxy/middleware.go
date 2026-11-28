package proxy

import (
	"crypto/subtle"
	"net/http"

	"github.com/kkito/gatego-proxy/internal/config"
)

// basicAuth wraps next with HTTP Basic authentication for route. When auth is
// disabled the wrapper passes requests through untouched.
func basicAuth(route *config.Route, next http.Handler) http.Handler {
	if route == nil || !route.BasicAuth.Enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authorizeBasic(w, r, route) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func authorizeBasic(w http.ResponseWriter, r *http.Request, route *config.Route) bool {
	user, pass, ok := r.BasicAuth()
	ha1 := config.HashHA1(user, route.BasicAuth.Realm, pass)
	valid := ok && subtle.ConstantTimeCompare([]byte(user), []byte(route.BasicAuth.Username)) == 1 &&
		subtle.ConstantTimeCompare([]byte(ha1), []byte(route.BasicAuth.HA1)) == 1
	if valid {
		return true
	}
	realm := route.BasicAuth.Realm
	w.Header().Set("WWW-Authenticate", `Basic realm="`+realm+`"`)
	writeJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
	return false
}
