// Package config defines the gatego-proxy configuration model and handles
// loading, saving, and validating it.
package config

import (
	"os"
	"path/filepath"
)

// Route describes a single host-to-upstream mapping.
type Route struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Domain       string `json:"domain"`
	Target       string `json:"target"`
	Scheme       string `json:"scheme"`
	Enabled      bool   `json:"enabled"`
	PreserveHost bool   `json:"preserveHost"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// AdminConfig controls the separate management listener.
type AdminConfig struct {
	Enabled bool   `json:"enabled"`
	Listen  string `json:"listen"`
}

// Config is the complete persisted configuration.
type Config struct {
	Listen string      `json:"listen"`
	Admin  AdminConfig `json:"admin"`
	Routes []*Route    `json:"routes"`
}

// DefaultConfig returns the standard first-run configuration.
func DefaultConfig() *Config {
	return &Config{
		Listen: ":80",
		Admin:  AdminConfig{Enabled: true, Listen: ":81"},
		Routes: []*Route{},
	}
}

// Clone returns a deep copy of cfg, or nil when cfg is nil.
func Clone(cfg *Config) *Config {
	if cfg == nil {
		return nil
	}
	out := *cfg
	if cfg.Routes != nil {
		out.Routes = make([]*Route, len(cfg.Routes))
		for i, route := range cfg.Routes {
			if route != nil {
				copied := *route
				out.Routes[i] = &copied
			}
		}
	}
	return &out
}

// DefaultDir returns the configuration directory, falling back to an
// absolute path when the user home directory cannot be determined.
func DefaultDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".gatego-proxy")
	}
	return "/root/.gatego-proxy"
}
