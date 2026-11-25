package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveThenLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	original := DefaultConfig()
	original.Routes = []*Route{
		{ID: "r_1", Name: "demo", Domain: "demo.local", Target: "127.0.0.1:3000", Scheme: "http", Enabled: true, CreatedAt: 1760000000000, UpdatedAt: 1760000000000},
	}

	if err := Save(path, original); err != nil {
		t.Fatalf("Save(%q) error: %v", path, err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}

	if got.Listen != original.Listen || got.Admin != original.Admin {
		t.Errorf("top-level config = %+v, want %+v", got, original)
	}
	if len(got.Routes) != len(original.Routes) {
		t.Fatalf("len(Routes) = %d, want %d", len(got.Routes), len(original.Routes))
	}
	for i := range original.Routes {
		if *got.Routes[i] != *original.Routes[i] {
			t.Errorf("Routes[%d] = %+v, want %+v", i, got.Routes[i], original.Routes[i])
		}
	}
}

func TestSaveWritesIndentedJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := Save(path, DefaultConfig()); err != nil {
		t.Fatalf("Save(%q) error: %v", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error: %v", path, err)
	}
	if string(data) != "{\n  \"listen\": \":80\",\n  \"admin\": {\n    \"enabled\": true,\n    \"listen\": \":81\"\n  },\n  \"routes\": []\n}\n" {
		t.Errorf("unexpected JSON:\n%s", data)
	}
}

func TestCloneDeepCopy(t *testing.T) {
	original := DefaultConfig()
	original.Routes = []*Route{
		{ID: "r_1", Name: "demo", Domain: "demo.local", Target: "127.0.0.1:3000", Scheme: "http", Enabled: true},
	}

	clone := Clone(original)
	if clone == original {
		t.Fatal("Clone returned the same Config pointer")
	}
	if len(clone.Routes) != len(original.Routes) {
		t.Fatalf("len(clone.Routes) = %d, want %d", len(clone.Routes), len(original.Routes))
	}
	if clone.Routes[0] == original.Routes[0] {
		t.Fatal("Clone shared a Route pointer with the original")
	}

	clone.Routes[0].Domain = "changed.local"
	clone.Listen = ":8080"
	clone.Routes[0].Enabled = false
	if original.Routes[0].Domain != "demo.local" {
		t.Errorf("original route domain changed to %q", original.Routes[0].Domain)
	}
	if original.Listen != ":80" {
		t.Errorf("original listen changed to %q", original.Listen)
	}
	if !original.Routes[0].Enabled {
		t.Error("original route enabled changed to false")
	}
}
