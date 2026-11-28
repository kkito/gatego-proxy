package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/acme"

	"github.com/kkito/gatego-proxy/internal/cert"
	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
)

func newAPITestHarness(t *testing.T) (*Server, *config.ConfigManager, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	r := router.New()
	cfg, err := config.NewManager(path, func(c *config.Config) { r.Replace(c.Routes) })
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	store, err := cert.NewStore(filepath.Join(dir, "certs"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cm, err := cert.NewManagerWithClient(cfg.Live, store, nil, &acme.Client{DirectoryURL: "http://127.0.0.1:1/directory"})
	if err != nil {
		t.Fatalf("NewManagerWithClient: %v", err)
	}
	return NewWithCert(cfg, r, cm), cfg, path
}

func apiRequest(t *testing.T, s *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.NewAdminHandler().ServeHTTP(rec, req)
	return rec
}

func TestSettingsPasswordHashedNotEchoed(t *testing.T) {
	s, cfg, path := newAPITestHarness(t)
	body := map[string]any{
		"auth": map[string]any{"enabled": true, "username": "u", "password": "p", "realm": "r"},
	}
	rec := apiRequest(t, s, http.MethodPut, "/api/settings", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"password"`) {
		t.Fatalf("response echoed password field: %s", rec.Body.String())
	}
	wantHA1 := config.HashHA1("u", "r", "p")
	if got := cfg.GetConfig().Auth.HA1; got != wantHA1 {
		t.Fatalf("stored HA1 = %q, want %q", got, wantHA1)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if strings.Contains(string(data), `"password"`) || !strings.Contains(string(data), wantHA1) {
		t.Fatalf("config file does not store HA1 only: %s", data)
	}
	get := apiRequest(t, s, http.MethodGet, "/api/settings", nil)
	if get.Code != http.StatusOK || strings.Contains(get.Body.String(), `"password"`) {
		t.Fatalf("GET settings leaked password: %d %s", get.Code, get.Body.String())
	}
}

func TestCertificateCRUDAndRenew(t *testing.T) {
	s, cfg, _ := newAPITestHarness(t)
	created := apiRequest(t, s, http.MethodPost, "/api/certificates", map[string]any{
		"name": "c1", "domains": []string{"a.test"}, "provider": "letsencrypt",
	})
	if created.Code != http.StatusOK {
		t.Fatalf("POST certificate status = %d, body=%s", created.Code, created.Body.String())
	}
	list := apiRequest(t, s, http.MethodGet, "/api/certificates", nil)
	if !strings.Contains(list.Body.String(), "a.test") {
		t.Fatalf("certificate list missing domain: %s", list.Body.String())
	}
	var createdCert config.Certificate
	if err := json.Unmarshal(created.Body.Bytes(), &struct{}{}); err != nil {
		t.Fatal(err)
	}
	var env struct{ Data config.Certificate `json:"data"` }
	if err := json.Unmarshal(created.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode created certificate: %v", err)
	}
	createdCert = env.Data
	renew := apiRequest(t, s, http.MethodPost, "/api/certificates/"+createdCert.ID+"/renew", nil)
	if renew.Code != http.StatusOK {
		t.Fatalf("renew status = %d, body=%s", renew.Code, renew.Body.String())
	}
	if got := cfg.GetConfig().Certificates[0].Status; got != "error" {
		t.Fatalf("status after failing renew = %q, want error", got)
	}
	createdRoute := apiRequest(t, s, http.MethodPost, "/api/routes", map[string]any{
		"name": "x", "domain": "b.test", "target": "127.0.0.1:3000", "scheme": "http", "enabled": true,
	})
	var routeEnv struct{ Data config.Route `json:"data"` }
	if err := json.Unmarshal(createdRoute.Body.Bytes(), &routeEnv); err != nil {
		t.Fatalf("decode created route: %v", err)
	}
	route := apiRequest(t, s, http.MethodPut, "/api/routes/"+routeEnv.Data.ID, map[string]any{
		"name": "x", "domain": "b.test", "target": "127.0.0.1:3000", "scheme": "http", "enabled": true,
		"certificateID": "missing",
	})
	if route.Code != http.StatusBadRequest {
		t.Fatalf("route with unknown cert status = %d, want 400", route.Code)
	}
	deleted := apiRequest(t, s, http.MethodDelete, "/api/certificates/"+createdCert.ID, nil)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete status = %d, body=%s", deleted.Code, deleted.Body.String())
	}
	list2 := apiRequest(t, s, http.MethodGet, "/api/certificates", nil)
	if strings.Contains(list2.Body.String(), "a.test") {
		t.Fatalf("certificate still listed after delete: %s", list2.Body.String())
	}
}

func TestAuthStatusDisabled(t *testing.T) {
	s, _, _ := newAPITestHarness(t)
	rec := apiRequest(t, s, http.MethodGet, "/api/auth/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Enabled       bool `json:"enabled"`
			Authenticated bool `json:"authenticated"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Data.Enabled || !env.Data.Authenticated {
		t.Fatalf("auth status = %+v, want enabled=false authenticated=true", env.Data)
	}
}
