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
