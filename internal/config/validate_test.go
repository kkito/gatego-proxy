package config

import "testing"

func validRoute(id, domain string) *Route {
	return &Route{ID: id, Domain: domain, Target: "127.0.0.1:3000", Scheme: "http", Enabled: true}
}

func TestValidateDuplicateDomainAfterNormalization(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routes = []*Route{validRoute("r_1", "A.local:80"), validRoute("r_2", "a.local")}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted duplicate domains after normalization")
	}
}

func TestValidateInvalidScheme(t *testing.T) {
	cfg := DefaultConfig()
	route := validRoute("r_1", "demo.local")
	route.Scheme = "ftp"
	cfg.Routes = []*Route{route}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted scheme ftp")
	}
}

func TestValidateEmptyTarget(t *testing.T) {
	cfg := DefaultConfig()
	route := validRoute("r_1", "demo.local")
	route.Target = ""
	cfg.Routes = []*Route{route}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted empty target")
	}
}

func TestValidateTargetWithoutPort(t *testing.T) {
	cfg := DefaultConfig()
	route := validRoute("r_1", "demo.local")
	route.Target = "127.0.0.1"
	cfg.Routes = []*Route{route}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted target without port")
	}
}

func TestValidateValidConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routes = []*Route{
		validRoute("r_1", "demo.local"),
		validRoute("r_2", "api.example.com:8080"),
	}
	cfg.Routes[1].Scheme = "https"
	if err := Validate(cfg); err != nil {
		t.Fatalf("Validate(valid config) error: %v", err)
	}
}

func TestValidateDuplicateID(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routes = []*Route{validRoute("r_1", "demo.local"), validRoute("r_1", "other.local")}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted duplicate IDs")
	}
}

func TestValidateAuthAndCertRefs(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"auth enabled without username", func(c *Config) { c.Auth = AuthConfig{Enabled: true, HA1: "8493fbc53ba582fb4c044c456bdc40eb"} }},
		{"auth enabled without ha1", func(c *Config) { c.Auth = AuthConfig{Enabled: true, Username: "u"} }},
		{"bad challenge", func(c *Config) { c.ACME.Challenge = "dns-01" }},
		{"certificate without domains", func(c *Config) { c.Certificates = []*Certificate{{ID: "c1", Provider: "letsencrypt"}} }},
		{"duplicate cert id", func(c *Config) {
			c.Certificates = []*Certificate{{ID: "c1", Domains: []string{"a.test"}, Provider: "letsencrypt"}, {ID: "c1", Domains: []string{"b.test"}, Provider: "letsencrypt"}}
		}},
		{"route ref unknown cert", func(c *Config) { cfg := DefaultConfig(); c.Routes[0].CertificateID = cfg.Auth.Realm }},
		{"negative gzip min bytes", func(c *Config) { c.Gzip.MinBytes = -1 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Routes = []*Route{validRoute("r_1", "demo.local")}
			tc.mutate(cfg)
			if err := Validate(cfg); err == nil {
				t.Fatal("Validate accepted invalid config")
			}
		})
	}
}

func TestValidateValidCertAndAuth(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routes = []*Route{validRoute("r_1", "demo.local")}
	cfg.Certificates = []*Certificate{{ID: "c1", Domains: []string{"demo.local"}, Provider: "letsencrypt"}}
	cfg.Routes[0].CertificateID = "c1"
	cfg.Admin.CertificateID = "c1"
	cfg.Auth = AuthConfig{Enabled: true, Username: "u", Realm: "r", HA1: HashHA1("u", "r", "p")}
	cfg.Routes[0].BasicAuth = BasicAuthConfig{Enabled: true, Username: "u", Realm: "r", HA1: HashHA1("u", "r", "p")}
	if err := Validate(cfg); err != nil {
		t.Fatalf("Validate(valid cert/auth) error: %v", err)
	}
}
