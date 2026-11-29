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

	if cfg.Auth.Enabled {
		if cfg.Auth.Username == "" {
			return fmt.Errorf("auth.username is empty")
		}
		if !isHA1(cfg.Auth.HA1) {
			return fmt.Errorf("auth.ha1 is invalid")
		}
	}
	if challenge := cfg.ACME.Challenge; challenge != "" && challenge != "http-01" && challenge != "tls-alpn-01" {
		return fmt.Errorf("invalid acme challenge %q", challenge)
	}
	if cfg.Gzip.MinBytes < 0 {
		return fmt.Errorf("gzip.minBytes is negative")
	}

	certIDs := make(map[string]struct{}, len(cfg.Certificates))
	for i, c := range cfg.Certificates {
		if c == nil {
			return fmt.Errorf("certificates[%d] is nil", i)
		}
		if c.ID == "" {
			return fmt.Errorf("certificates[%d]: id is empty", i)
		}
		if _, exists := certIDs[c.ID]; exists {
			return fmt.Errorf("certificates[%d]: duplicate id %q", i, c.ID)
		}
		certIDs[c.ID] = struct{}{}
		if len(c.Domains) == 0 {
			return fmt.Errorf("certificates[%d]: domains is empty", i)
		}
		for _, domain := range c.Domains {
			if util.NormalizeHost(domain) == "" {
				return fmt.Errorf("certificates[%d]: invalid domain %q", i, domain)
			}
		}
		if c.Provider != "letsencrypt" && c.Provider != "custom" {
			return fmt.Errorf("certificates[%d]: invalid provider %q", i, c.Provider)
		}
	}
	if ref := cfg.Admin.CertificateID; ref != "" {
		if _, exists := certIDs[ref]; !exists {
			return fmt.Errorf("admin.certificateID %q not found", ref)
		}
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
		if ref := route.CertificateID; ref != "" {
			if _, exists := certIDs[ref]; !exists {
				return fmt.Errorf("routes[%d]: certificateID %q not found", i, ref)
			}
		}
		if route.BasicAuth.Enabled {
			if route.BasicAuth.Username == "" {
				return fmt.Errorf("routes[%d]: basicAuth.username is empty", i)
			}
			if !isHA1(route.BasicAuth.HA1) {
				return fmt.Errorf("routes[%d]: basicAuth.ha1 is invalid", i)
			}
		}
	}

	streamIDs := make(map[string]struct{}, len(cfg.StreamRules))
	streamDomains := make(map[string]struct{}, len(cfg.StreamRules))
	routeDomains := make(map[string]struct{}, len(cfg.Routes))
	for _, route := range cfg.Routes {
		if route != nil {
			routeDomains[util.NormalizeHost(route.Domain)] = struct{}{}
		}
	}
	certDomains := make(map[string]struct{})
	for _, cert := range cfg.Certificates {
		if cert == nil {
			continue
		}
		for _, domain := range cert.Domains {
			certDomains[util.NormalizeHost(domain)] = struct{}{}
		}
	}
	for i, rule := range cfg.StreamRules {
		if rule == nil {
			return fmt.Errorf("streamRules[%d] is nil", i)
		}
		if rule.ID == "" {
			return fmt.Errorf("streamRules[%d]: id is empty", i)
		}
		if _, exists := streamIDs[rule.ID]; exists {
			return fmt.Errorf("streamRules[%d]: duplicate id %q", i, rule.ID)
		}
		streamIDs[rule.ID] = struct{}{}

		domain := util.NormalizeHost(rule.Domain)
		if domain == "" {
			return fmt.Errorf("streamRules[%d]: domain is empty", i)
		}
		if _, exists := streamDomains[domain]; exists {
			return fmt.Errorf("streamRules[%d]: duplicate domain %q", i, domain)
		}
		streamDomains[domain] = struct{}{}
		if _, exists := routeDomains[domain]; exists {
			return fmt.Errorf("streamRules[%d]: domain %q conflicts with routes or certificates", i, domain)
		}
		if _, exists := certDomains[domain]; exists {
			return fmt.Errorf("streamRules[%d]: domain %q conflicts with routes or certificates", i, domain)
		}

		switch strings.ToLower(rule.Protocol) {
		case "trojan", "hy2", "vless-reality":
		default:
			return fmt.Errorf("streamRules[%d]: invalid protocol %q", i, rule.Protocol)
		}
		if _, _, err := net.SplitHostPort(rule.Target); err != nil {
			return fmt.Errorf("streamRules[%d]: invalid target %q: %w", i, rule.Target, err)
		}
	}
	return nil
}

func isHA1(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
