package config

import (
	"fmt"
	"net"
	"strings"

	"github.com/kkito/gatego-proxy/internal/util"
)

// Validate rejects configurations that cannot be used safely by the proxy.
func Validate(cfg *Config) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}

	ids := make(map[string]struct{}, len(cfg.Routes))
	domains := make(map[string]struct{}, len(cfg.Routes))
	for i, route := range cfg.Routes {
		if route == nil {
			return fmt.Errorf("routes[%d] is nil", i)
		}
		if route.ID == "" {
			return fmt.Errorf("routes[%d]: id is empty", i)
		}
		if _, exists := ids[route.ID]; exists {
			return fmt.Errorf("routes[%d]: duplicate id %q", i, route.ID)
		}
		ids[route.ID] = struct{}{}

		domain := util.NormalizeHost(route.Domain)
		if domain == "" {
			return fmt.Errorf("routes[%d]: domain is empty", i)
		}
		if _, exists := domains[domain]; exists {
			return fmt.Errorf("routes[%d]: duplicate domain %q", i, domain)
		}
		domains[domain] = struct{}{}

		scheme := strings.ToLower(route.Scheme)
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("routes[%d]: invalid scheme %q", i, route.Scheme)
		}

		if route.Target == "" {
			return fmt.Errorf("routes[%d]: target is empty", i)
		}
		if _, _, err := net.SplitHostPort(route.Target); err != nil {
			return fmt.Errorf("routes[%d]: invalid target %q: %w", i, route.Target, err)
		}
	}
	return nil
}
