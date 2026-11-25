// Package router maintains an in-memory index for host-based route lookup.
package router

import (
	"sync"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/util"
)

// Router resolves normalized request hosts to their configured routes.
type Router struct {
	mu     sync.RWMutex
	routes map[string]*config.Route
}

// New returns an empty Router.
func New() *Router {
	return &Router{routes: make(map[string]*config.Route)}
}

// Replace atomically installs an index built from the enabled routes.
func (r *Router) Replace(routes []*config.Route) {
	next := make(map[string]*config.Route, len(routes))
	for _, route := range routes {
		if route == nil || !route.Enabled {
			continue
		}
		host := util.NormalizeHost(route.Domain)
		if host == "" {
			continue
		}
		next[host] = route
	}

	r.mu.Lock()
	r.routes = next
	r.mu.Unlock()
}

// Lookup returns the route snapshot registered for rawHost. Callers must not
// mutate the returned route.
func (r *Router) Lookup(rawHost string) (*config.Route, bool) {
	host := util.NormalizeHost(rawHost)
	if host == "" {
		return nil, false
	}

	r.mu.RLock()
	route, ok := r.routes[host]
	r.mu.RUnlock()
	return route, ok
}
