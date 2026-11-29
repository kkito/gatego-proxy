// Package router maintains an in-memory index for host-based route lookup.
package router

import (
	"strings"
	"sync"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/util"
)

// Router resolves normalized request hosts to their configured routes.
type Router struct {
	mu        sync.RWMutex
	routes    map[string]*config.Route
	wildcards map[string]*config.Route // keyed by suffix, e.g. ".dr.kkito.cn"
}

// New returns an empty Router.
func New() *Router {
	return &Router{
		routes:    make(map[string]*config.Route),
		wildcards: make(map[string]*config.Route),
	}
}

// Replace atomically installs an index built from the enabled routes.
func (r *Router) Replace(routes []*config.Route) {
	next := make(map[string]*config.Route, len(routes))
	wild := make(map[string]*config.Route)
	for _, route := range routes {
		if route == nil || !route.Enabled {
			continue
		}
		host := util.NormalizeHost(route.Domain)
		if host == "" {
			continue
		}
		if strings.HasPrefix(host, "*.") {
			suffix := host[1:] // ".dr.kkito.cn"
			if len(suffix) > 1 {
				wild[suffix] = route
			}
			continue
		}
		next[host] = route
	}

	r.mu.Lock()
	r.routes = next
	r.wildcards = wild
	r.mu.Unlock()
}

// Lookup returns the route snapshot registered for rawHost. Exact matches win
// over wildcard matches. Callers must not mutate the returned route.
func (r *Router) Lookup(rawHost string) (*config.Route, bool) {
	host := util.NormalizeHost(rawHost)
	if host == "" {
		return nil, false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	if route, ok := r.routes[host]; ok {
		return route, true
	}
	// Single-label wildcard only: ".dr.kkito.cn" matches "foo.dr.kkito.cn"
	// but not "dr.kkito.cn" or "a.b.dr.kkito.cn".
	if i := strings.IndexByte(host, '.'); i > 0 {
		if route, ok := r.wildcards[host[i:]]; ok {
			return route, true
		}
	}
	return nil, false
}
