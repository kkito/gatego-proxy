package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/stream"
)

func streamAPIServer(t *testing.T, seed *config.Config) (*httptest.Server, *stream.Router) {
	t.Helper()
	r := router.New()
	sr := stream.NewRouter()
	cfg, err := config.NewManager(filepath.Join(t.TempDir(), "config.json"), func(c *config.Config) {
		r.Replace(c.Routes)
		sr.Replace(c.StreamRules)
	})
	if err != nil {
		t.Fatal(err)
	}
	if seed != nil {
		if err := cfg.Apply(seed); err != nil {
			t.Fatal(err)
		}
	}
	s := New(cfg, r).NewWithStreamRouter(sr)
	return httptest.NewServer(s.NewAdminHandler()), sr
}

func streamAPIRequest(t *testing.T, srv *httptest.Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, result
}

func TestStreamAPICRUDAndLiveRouter(t *testing.T) {
	srv, sr := streamAPIServer(t, config.DefaultConfig())
	defer srv.Close()

	status, body := streamAPIRequest(t, srv, http.MethodPost, "/api/streams", map[string]any{
		"name": "trojan", "domain": "trojan.test", "protocol": "trojan", "target": "127.0.0.1:443", "enabled": true,
	})
	if status != http.StatusOK || body["ok"] != true {
		t.Fatalf("create: %d %v", status, body)
	}
	if _, ok := sr.Lookup("trojan.test"); !ok {
		t.Fatal("live router missing new rule")
	}
	data := body["data"].(map[string]any)
	id := data["id"].(string)

	status, body = streamAPIRequest(t, srv, http.MethodGet, "/api/streams", nil)
	if status != http.StatusOK || len(body["data"].([]any)) != 1 {
		t.Fatalf("list: %d %v", status, body)
	}
	status, body = streamAPIRequest(t, srv, http.MethodGet, "/api/streams/"+id, nil)
	if status != http.StatusOK || body["data"].(map[string]any)["domain"] != "trojan.test" {
		t.Fatalf("get: %d %v", status, body)
	}
	status, _ = streamAPIRequest(t, srv, http.MethodPut, "/api/streams/"+id, map[string]any{
		"name": "trojan", "domain": "trojan.test", "protocol": "trojan", "target": "127.0.0.1:8443", "enabled": true,
	})
	if status != http.StatusOK {
		t.Fatalf("update: %d", status)
	}
	status, _ = streamAPIRequest(t, srv, http.MethodPost, "/api/streams/"+id+"/disable", nil)
	if status != http.StatusOK {
		t.Fatalf("disable: %d", status)
	}
	if _, ok := sr.Lookup("trojan.test"); ok {
		t.Fatal("disabled rule still in live router")
	}
	status, _ = streamAPIRequest(t, srv, http.MethodPost, "/api/streams/"+id+"/enable", nil)
	if status != http.StatusOK {
		t.Fatalf("enable: %d", status)
	}
	if _, ok := sr.Lookup("trojan.test"); !ok {
		t.Fatal("enabled rule missing from live router")
	}
	status, _ = streamAPIRequest(t, srv, http.MethodDelete, "/api/streams/"+id, nil)
	if status != http.StatusOK {
		t.Fatalf("delete: %d", status)
	}
	if _, ok := sr.Lookup("trojan.test"); ok {
		t.Fatal("deleted rule still in live router")
	}
}

func TestStreamAPIRejectsDuplicateDomain(t *testing.T) {
	seed := config.DefaultConfig()
	seed.Routes = []*config.Route{{ID: "r1", Domain: "site.test", Target: "127.0.0.1:8080", Scheme: "http", Enabled: true}}
	srv, _ := streamAPIServer(t, seed)
	defer srv.Close()
	status, body := streamAPIRequest(t, srv, http.MethodPost, "/api/streams", map[string]any{
		"name": "x", "domain": "site.test", "protocol": "trojan", "target": "127.0.0.1:443", "enabled": true,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %v", status, body)
	}
}

func TestStreamAPIRejectsInvalidProtocol(t *testing.T) {
	srv, _ := streamAPIServer(t, config.DefaultConfig())
	defer srv.Close()
	status, body := streamAPIRequest(t, srv, http.MethodPost, "/api/streams", map[string]any{
		"name": "x", "domain": "x.test", "protocol": "vless", "target": "127.0.0.1:443", "enabled": true,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %v", status, body)
	}
}
