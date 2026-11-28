package config

import (
	"os"
	"path/filepath"
	"testing"
)

const readmeExampleJSON = `{
  "listen": ":80",
  "admin": {
    "enabled": true,
    "listen": ":81"
  },
  "routes": [
    {
      "id": "r_1",
      "name": "local-demo-3000",
      "domain": "demo.local",
      "target": "127.0.0.1:3000",
      "scheme": "http",
      "enabled": true,
      "preserveHost": false,
      "createdAt": 1760000000000,
      "updatedAt": 1760000000000
    },
    {
      "id": "r_2",
      "name": "remote-api",
      "domain": "api.example.com",
      "target": "backend.example.com:8443",
      "scheme": "https",
      "enabled": true,
      "preserveHost": false,
      "createdAt": 1760000000000,
      "updatedAt": 1760000000000
    }
  ]
}`

func TestLoadReadmeExample(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(readmeExampleJSON), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}
	if cfg.Listen != ":80" || !cfg.Admin.Enabled || cfg.Admin.Listen != ":81" {
		t.Errorf("unexpected top-level config: %+v", cfg)
	}
	if len(cfg.Routes) != 2 {
		t.Fatalf("len(Routes) = %d, want 2", len(cfg.Routes))
	}

	want := []*Route{
		{ID: "r_1", Name: "local-demo-3000", Domain: "demo.local", Target: "127.0.0.1:3000", Scheme: "http", Enabled: true, PreserveHost: false, CreatedAt: 1760000000000, UpdatedAt: 1760000000000},
		{ID: "r_2", Name: "remote-api", Domain: "api.example.com", Target: "backend.example.com:8443", Scheme: "https", Enabled: true, PreserveHost: false, CreatedAt: 1760000000000, UpdatedAt: 1760000000000},
	}
	for i, got := range cfg.Routes {
		if *got != *want[i] {
			t.Errorf("Routes[%d] = %+v, want %+v", i, got, want[i])
		}
	}
}

func TestLoadMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	if _, err := Load(path); err == nil {
		t.Fatal("Load(missing file) succeeded, want error")
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"listen":`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load(invalid JSON) succeeded, want error")
	}
}

func TestLoadLegacyConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(readmeExampleJSON), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load legacy config: %v", err)
	}
	if cfg.TLSListen != "" {
		t.Errorf("TLSListen = %q, want empty for legacy config", cfg.TLSListen)
	}
	if cfg.Auth.Enabled {
		t.Error("Auth.Enabled = true, want false for legacy config")
	}
	if len(cfg.Routes) != 2 {
		t.Fatalf("len(Routes) = %d, want 2", len(cfg.Routes))
	}
}
