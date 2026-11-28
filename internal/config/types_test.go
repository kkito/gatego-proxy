package config

import "testing"

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg == nil {
		t.Fatal("DefaultConfig() = nil")
	}
	if cfg.Listen != ":80" {
		t.Errorf("Listen = %q, want %q", cfg.Listen, ":80")
	}
	if !cfg.Admin.Enabled {
		t.Error("Admin.Enabled = false, want true")
	}
	if cfg.Admin.Listen != ":81" {
		t.Errorf("Admin.Listen = %q, want %q", cfg.Admin.Listen, ":81")
	}
	if len(cfg.Routes) != 0 {
		t.Errorf("len(Routes) = %d, want 0", len(cfg.Routes))
	}
}

func TestDefaultDir(t *testing.T) {
	if dir := DefaultDir(); dir == "" {
		t.Error("DefaultDir() is empty")
	}
}

func TestDefaultConfigNewFields(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.TLSListen != ":443" {
		t.Fatalf("TLSListen = %q", cfg.TLSListen)
	}
	if !cfg.Gzip.Enabled || cfg.Gzip.MinBytes != 1024 {
		t.Fatalf("gzip = %+v", cfg.Gzip)
	}
	if cfg.ACME.Challenge != "http-01" || !cfg.ACME.Enabled {
		t.Fatalf("acme = %+v", cfg.ACME)
	}
}

func TestHashHA1(t *testing.T) {
	got := HashHA1("user", "realm", "pass")
	if got != "8493fbc53ba582fb4c044c456bdc40eb" {
		t.Fatalf("HA1 = %q", got)
	}
}

func TestCloneDeepCopiesNewFields(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Certificates = []*Certificate{{ID: "c1", Domains: []string{"a.test"}}}
	cfg.Routes = []*Route{{ID: "r1", BasicAuth: BasicAuthConfig{Enabled: true, Username: "u"}}}
	c := Clone(cfg)
	c.Certificates[0].Domains[0] = "b.test"
	c.Routes[0].BasicAuth.Username = "x"
	if cfg.Certificates[0].Domains[0] != "a.test" || cfg.Routes[0].BasicAuth.Username != "u" {
		t.Fatal("Clone shares nested state")
	}
}
