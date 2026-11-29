// Package config defines the gatego-proxy configuration model and handles
// loading, saving, and validating it.
package config

import (
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// BasicAuthConfig is per-route HTTP Basic authentication.
type BasicAuthConfig struct {
	Enabled  bool   `json:"enabled"`
	Username string `json:"username"`
	Realm    string `json:"realm"`
	HA1      string `json:"ha1"`
}

// Route describes a single host-to-upstream mapping.
type Route struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Domain        string          `json:"domain"`
	Target        string          `json:"target"`
	Scheme        string          `json:"scheme"`
	Enabled       bool            `json:"enabled"`
	PreserveHost  bool            `json:"preserveHost"`
	HostHeader    string          `json:"hostHeader"`
	CertificateID string          `json:"certificateID"`
	BasicAuth     BasicAuthConfig `json:"basicAuth"`
	CreatedAt     int64           `json:"createdAt"`
	UpdatedAt     int64           `json:"updatedAt"`
}

// StreamRule describes a domain whose raw TCP/UDP traffic is relayed to a
// backend without TLS termination. Protocol is one of trojan, hy2, or
// vless-reality.
type StreamRule struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Domain    string `json:"domain"`
	Protocol  string `json:"protocol"`
	Target    string `json:"target"`
	Enabled   bool   `json:"enabled"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// AdminConfig controls the separate management listener.
type AdminConfig struct {
	Enabled       bool   `json:"enabled"`
	Listen        string `json:"listen"`
	TLSEnabled    bool   `json:"tlsEnabled"`
	CertificateID string `json:"certificateID"`
}

// AuthConfig controls HTTP Digest authentication on the admin listener.
type AuthConfig struct {
	Enabled  bool   `json:"enabled"`
	Username string `json:"username"`
	Realm    string `json:"realm"`
	HA1      string `json:"ha1"`
}

// ACMEConfig controls Let's Encrypt certificate issuance.
type ACMEConfig struct {
	Enabled      bool   `json:"enabled"`
	Email        string `json:"email"`
	DirectoryURL string `json:"directoryURL"`
	Challenge    string `json:"challenge"`
	CacheDir     string `json:"cacheDir"`
}

// GzipConfig controls response compression.
type GzipConfig struct {
	Enabled  bool `json:"enabled"`
	MinBytes int  `json:"minBytes"`
}

// Certificate describes a managed TLS certificate.
type Certificate struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Domains   []string `json:"domains"`
	Provider  string   `json:"provider"`
	CertPath  string   `json:"certPath"`
	KeyPath   string   `json:"keyPath"`
	Status    string   `json:"status"`
	NotBefore int64    `json:"notBefore"`
	NotAfter  int64    `json:"notAfter"`
	RenewAt   int64    `json:"renewAt"`
	LastError string   `json:"lastError"`
	CreatedAt int64    `json:"createdAt"`
	UpdatedAt int64    `json:"updatedAt"`
}

// Config is the complete persisted configuration.
type Config struct {
	Listen       string        `json:"listen"`
	TLSListen    string        `json:"tlsListen"`
	Admin        AdminConfig   `json:"admin"`
	Auth         AuthConfig    `json:"auth"`
	ACME         ACMEConfig    `json:"acme"`
	Gzip         GzipConfig    `json:"gzip"`
	Certificates []*Certificate `json:"certificates"`
	Routes       []*Route      `json:"routes"`
	StreamRules  []*StreamRule `json:"streamRules"`
}

// DefaultConfig returns the standard first-run configuration.
func DefaultConfig() *Config {
	return &Config{
		Listen:    ":80",
		TLSListen: ":443",
		Admin:     AdminConfig{Enabled: true, Listen: ":81"},
		Auth:      AuthConfig{Realm: "gatego-proxy"},
		ACME:      ACMEConfig{Enabled: true, Challenge: "http-01"},
		Gzip:      GzipConfig{Enabled: true, MinBytes: 1024},
		Routes:      []*Route{},
		StreamRules: []*StreamRule{},
	}
}

// HashHA1 computes the HTTP Digest HA1 value (MD5 of user:realm:password).
func HashHA1(username, realm, password string) string {
	sum := md5.Sum([]byte(username + ":" + realm + ":" + password))
	return strings.ToLower(hex.EncodeToString(sum[:]))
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
	if cfg.StreamRules != nil {
		out.StreamRules = make([]*StreamRule, len(cfg.StreamRules))
		for i, rule := range cfg.StreamRules {
			if rule != nil {
				copied := *rule
				out.StreamRules[i] = &copied
			}
		}
	}
	if cfg.Certificates != nil {
		out.Certificates = make([]*Certificate, len(cfg.Certificates))
		for i, cert := range cfg.Certificates {
			if cert != nil {
				copied := *cert
				copied.Domains = append([]string(nil), cert.Domains...)
				out.Certificates[i] = &copied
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
