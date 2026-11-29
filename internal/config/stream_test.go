package config

import (
	"strings"
	"testing"
)

func TestDefaultConfigHasEmptyStreamRules(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.StreamRules == nil || len(cfg.StreamRules) != 0 {
		t.Fatalf("streamRules = %v, want empty non-nil slice", cfg.StreamRules)
	}
}

func TestValidateStreamRule(t *testing.T) {
	cases := []struct {
		name    string
		rule    *StreamRule
		wantErr string
	}{
		{"trojan", &StreamRule{ID: "s1", Domain: "trojan.example.com", Protocol: "trojan", Target: "127.0.0.1:443", Enabled: true}, ""},
		{"hy2", &StreamRule{ID: "s2", Domain: "hy2.example.com", Protocol: "hy2", Target: "127.0.0.1:443", Enabled: true}, ""},
		{"reality", &StreamRule{ID: "s3", Domain: "vless.example.com", Protocol: "vless-reality", Target: "127.0.0.1:443", Enabled: true}, ""},
		{"bad protocol", &StreamRule{ID: "s4", Domain: "x.example.com", Protocol: "vless", Target: "127.0.0.1:443", Enabled: true}, "invalid protocol"},
		{"empty domain", &StreamRule{ID: "s5", Domain: "  ", Protocol: "trojan", Target: "127.0.0.1:443", Enabled: true}, "domain is empty"},
		{"bad target", &StreamRule{ID: "s6", Domain: "x.example.com", Protocol: "trojan", Target: "127.0.0.1", Enabled: true}, "invalid target"},
		{"empty id", &StreamRule{ID: "", Domain: "x.example.com", Protocol: "trojan", Target: "127.0.0.1:443", Enabled: true}, "id is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.StreamRules = []*StreamRule{tc.rule}
			err := Validate(cfg)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidateStreamRuleDuplicates(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StreamRules = []*StreamRule{
		{ID: "s1", Domain: "a.example.com", Protocol: "trojan", Target: "127.0.0.1:443", Enabled: true},
		{ID: "s1", Domain: "b.example.com", Protocol: "hy2", Target: "127.0.0.1:443", Enabled: true},
	}
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "duplicate id") {
		t.Fatalf("duplicate id error = %v", err)
	}
	cfg.StreamRules[1].ID = "s2"
	cfg.StreamRules[1].Domain = "A.EXAMPLE.COM"
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "duplicate domain") {
		t.Fatalf("duplicate domain error = %v", err)
	}
}

func TestValidateStreamRuleConflicts(t *testing.T) {
	routeCfg := DefaultConfig()
	routeCfg.Routes = []*Route{{ID: "r1", Domain: "site.example.com", Target: "127.0.0.1:8080", Scheme: "http", Enabled: true}}
	routeCfg.StreamRules = []*StreamRule{{ID: "s1", Domain: "SITE.example.com", Protocol: "trojan", Target: "127.0.0.1:443", Enabled: true}}
	if err := Validate(routeCfg); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("route conflict error = %v", err)
	}

	certCfg := DefaultConfig()
	certCfg.Certificates = []*Certificate{{ID: "c1", Domains: []string{"cert.example.com"}, Provider: "custom"}}
	certCfg.StreamRules = []*StreamRule{{ID: "s1", Domain: "cert.example.com", Protocol: "hy2", Target: "127.0.0.1:443", Enabled: true}}
	if err := Validate(certCfg); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("cert conflict error = %v", err)
	}
}

func TestCloneDeepCopiesStreamRules(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StreamRules = []*StreamRule{{ID: "s1", Domain: "a.example.com", Protocol: "trojan", Target: "127.0.0.1:443", Enabled: true}}
	copied := Clone(cfg)
	copied.StreamRules[0].Domain = "changed.example.com"
	copied.StreamRules = append(copied.StreamRules, &StreamRule{ID: "s2"})
	if cfg.StreamRules[0].Domain != "a.example.com" || len(cfg.StreamRules) != 1 {
		t.Fatalf("clone shares state: original = %+v", cfg.StreamRules)
	}
}
