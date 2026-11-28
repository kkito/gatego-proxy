package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
	var got map[string]json.RawMessage
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("decode saved JSON: %v", err)
	}
	for _, key := range []string{"listen", "tlsListen", "admin", "auth", "acme", "gzip", "certificates", "routes"} {
		if _, ok := got[key]; !ok {
			t.Errorf("saved JSON missing key %q", key)
		}
	}
	if !strings.Contains(string(data), "\n  \"listen\":") {
		t.Errorf("saved JSON is not indented:\n%s", data)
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
