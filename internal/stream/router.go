// Package stream handles raw TCP/UDP traffic routing by SNI without
// terminating TLS, used for Trojan, Hysteria2, and VLESS Reality backends.
package stream

import (
	"sync"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/util"
)

// Router resolves normalized SNI values to enabled stream rules.
type Router struct {
	mu    sync.RWMutex
	rules map[string]*config.StreamRule
}

// NewRouter returns an empty Router.
func NewRouter() *Router {
	return &Router{rules: make(map[string]*config.StreamRule)}
}

// Replace atomically installs an index built from the enabled stream rules.
func (r *Router) Replace(rules []*config.StreamRule) {
	next := make(map[string]*config.StreamRule, len(rules))
	for _, rule := range rules {
		if rule == nil || !rule.Enabled {
			continue
		}
		host := util.NormalizeHost(rule.Domain)
		if host == "" {
			continue
		}
		next[host] = rule
	}
	r.mu.Lock()
	r.rules = next
	r.mu.Unlock()
}

// Lookup returns the rule snapshot registered for rawSNI. Callers must not
// mutate the returned rule.
func (r *Router) Lookup(rawSNI string) (*config.StreamRule, bool) {
	host := util.NormalizeHost(rawSNI)
	if host == "" {
		return nil, false
	}
	r.mu.RLock()
	rule, ok := r.rules[host]
	r.mu.RUnlock()
	return rule, ok
}
