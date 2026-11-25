//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/server"
)

func TestEndToEnd(t *testing.T) {
	serviceA := newUpstream(t, "service-a")
	serviceB := newUpstream(t, "service-b")

	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")

	r := router.New()
	cfg, err := config.NewManager(configPath, func(c *config.Config) {
		r.Replace(c.Routes)
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	seed := config.DefaultConfig()
	seed.Routes = []*config.Route{
		routePtr(newRoute("route-a", "a.test", serviceA, true)),
		routePtr(newRoute("route-b", "b.test", serviceB, true)),
	}
	if err := cfg.Apply(seed); err != nil {
		t.Fatalf("Apply seed config: %v", err)
	}
	r.Replace(cfg.GetConfig().Routes)

	srv := server.New(cfg, r)
	proxyServer := httptest.NewServer(srv.ProxyHandler())
	t.Cleanup(proxyServer.Close)
	adminServer := httptest.NewServer(srv.RoutesHandler())
	t.Cleanup(adminServer.Close)

	t.Run("initial routes and unknown host", func(t *testing.T) {
		assertProxyResponse(t, proxyServer, "a.test", http.StatusOK, "service-a")
		assertProxyResponse(t, proxyServer, "b.test", http.StatusOK, "service-b")
		assertProxyError(t, proxyServer, "unknown.test", http.StatusNotFound, "ROUTE_NOT_FOUND")
	})

	var routeC config.Route
	t.Run("hot add route", func(t *testing.T) {
		created := createRoute(t, adminServer, newRoute("", "c.test", serviceA, true))
		routeC = created
		if routeC.ID == "" {
			t.Fatal("created route has no id")
		}
		assertProxyResponse(t, proxyServer, "c.test", http.StatusOK, "service-a")
	})

	var routeAID string
	t.Run("hot disable route", func(t *testing.T) {
		var found *config.Route
		for _, route := range cfg.GetConfig().Routes {
			if route.Domain == "a.test" {
				found = route
				break
			}
		}
		if found == nil {
			t.Fatal("route a.test not found in config")
		}
		routeAID = found.ID
		status, body := doJSONRequest(t, adminServer, http.MethodPost,
			"/api/routes/"+url.PathEscape(routeAID)+"/disable", nil)
		if status != http.StatusOK {
			t.Fatalf("disable a.test: status %d body %s", status, body)
		}
		assertProxyError(t, proxyServer, "a.test", http.StatusNotFound, "ROUTE_NOT_FOUND")
	})

	t.Run("routes persist after manager restart", func(t *testing.T) {
		restarted, err := config.NewManager(configPath, nil)
		if err != nil {
			t.Fatalf("NewManager (restart): %v", err)
		}
		persisted := restarted.GetConfig().Routes
		want := map[string]bool{"a.test": true, "b.test": true, "c.test": true}
		for _, route := range persisted {
			delete(want, route.Domain)
		}
		if len(want) != 0 {
			t.Fatalf("missing routes after restart: %v", want)
		}
		for _, route := range persisted {
			switch route.Domain {
			case "a.test":
				if route.ID != routeAID || route.Enabled {
					t.Fatalf("a.test did not persist disabled state: %+v", route)
				}
			case "c.test":
				if route.ID != routeC.ID || !route.Enabled {
					t.Fatalf("c.test did not persist enabled state: %+v", route)
				}
			}
		}
	})
}

func newUpstream(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func newRoute(id, domain, target string, enabled bool) config.Route {
	return config.Route{
		ID:      id,
		Name:    domain,
		Domain:  domain,
		Target:  target,
		Scheme:  "http",
		Enabled: enabled,
	}
}

func routePtr(route config.Route) *config.Route {
	return &route
}

func assertProxyResponse(t *testing.T, srv *httptest.Server, host string, status int, body string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Host = host
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET Host %s: %v", host, err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != status {
		t.Fatalf("Host %s: status %d, want %d; body %q", host, resp.StatusCode, status, got)
	}
	if string(got) != body {
		t.Fatalf("Host %s: body %q, want %q", host, got, body)
	}
}

func assertProxyError(t *testing.T, srv *httptest.Server, host string, status int, code string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Host = host
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET Host %s: %v", host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("Host %s: status %d, want %d", host, resp.StatusCode, status)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Host %s: Content-Type %q, want application/json", host, ct)
	}
	var payload struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if payload.OK || payload.Error.Code != code {
		t.Fatalf("Host %s: unexpected payload %+v, want error code %q", host, payload, code)
	}
}

func createRoute(t *testing.T, srv *httptest.Server, route config.Route) config.Route {
	t.Helper()
	body, err := json.Marshal(route)
	if err != nil {
		t.Fatalf("Marshal route: %v", err)
	}
	status, response := doJSONRequest(t, srv, http.MethodPost, "/api/routes", bytes.NewReader(body))
	if status != http.StatusOK {
		t.Fatalf("create route: status %d body %s", status, response)
	}
	var envelope struct {
		OK   bool         `json:"ok"`
		Data config.Route `json:"data"`
	}
	if err := json.Unmarshal([]byte(response), &envelope); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if !envelope.OK {
		t.Fatalf("create route response not OK: %s", response)
	}
	return envelope.Data
}

func doJSONRequest(t *testing.T, srv *httptest.Server, method, path string, body io.Reader) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, body)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, string(got)
}
