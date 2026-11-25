package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
)

type testHarness struct {
	server *Server
	router *router.Router
	cfg    *config.ConfigManager
}

func newTestHarness(t *testing.T) *testHarness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	r := router.New()
	cfg, err := config.NewManager(path, func(c *config.Config) { r.Replace(c.Routes) })
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return &testHarness{server: New(cfg, r), router: r, cfg: cfg}
}

func (h *testHarness) request(t *testing.T, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.server.RoutesHandler().ServeHTTP(rec, req)
	return rec
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) Envelope {
	t.Helper()
	var env Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v; body=%q", err, rec.Body.String())
	}
	return env
}

func decodeData[T any](t *testing.T, env Envelope) T {
	t.Helper()
	raw, err := json.Marshal(env.Data)
	if err != nil {
		t.Fatalf("marshal data: %v", err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	return out
}

func apiError(t *testing.T, rec *httptest.ResponseRecorder) *APIError {
	t.Helper()
	env := decodeEnvelope(t, rec)
	if env.OK || env.Error == nil {
		t.Fatalf("expected error envelope, got %+v (status %d)", env, rec.Code)
	}
	if rec.Header().Get("Content-Type") == "" || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON content type, got %q", rec.Header().Get("Content-Type"))
	}
	return env.Error
}

func newRoute(domain string) config.Route {
	return config.Route{
		Name:         "route " + domain,
		Domain:       domain,
		Target:       "127.0.0.1:8080",
		Scheme:       "http",
		Enabled:      true,
		PreserveHost: false,
	}
}

func TestHealth(t *testing.T) {
	h := newTestHarness(t)
	rec := h.request(t, http.MethodGet, "/api/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if !env.OK {
		t.Fatalf("envelope OK = false: %+v", env)
	}
}

func TestCreateRouteUpdatesManagerAndRouter(t *testing.T) {
	h := newTestHarness(t)
	rec := h.request(t, http.MethodPost, "/api/routes", newRoute("a.test"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if !env.OK {
		t.Fatalf("envelope OK = false: %+v", env)
	}
	created := decodeData[config.Route](t, env)
	if created.ID == "" {
		t.Fatal("created route has no ID")
	}
	cfg := h.cfg.GetConfig()
	if len(cfg.Routes) != 1 || cfg.Routes[0].ID != created.ID {
		t.Fatalf("manager routes = %+v, want created route", cfg.Routes)
	}
	got, ok := h.router.Lookup("a.test")
	if !ok || got.ID != created.ID {
		t.Fatalf("router lookup = %+v, %v; want created route", got, ok)
	}
}

func TestDuplicateDomain(t *testing.T) {
	h := newTestHarness(t)
	if rec := h.request(t, http.MethodPost, "/api/routes", newRoute("a.test")); rec.Code != http.StatusOK {
		t.Fatalf("first create status = %d; body=%s", rec.Code, rec.Body.String())
	}
	rec := h.request(t, http.MethodPost, "/api/routes", newRoute("A.test:80"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if err := apiError(t, rec); err.Code != "DUPLICATE_DOMAIN" {
		t.Fatalf("error code = %q, want DUPLICATE_DOMAIN", err.Code)
	}
	if routes := h.cfg.GetConfig().Routes; len(routes) != 1 {
		t.Fatalf("manager has %d routes after duplicate, want 1", len(routes))
	}
}

func TestAllRouteEndpoints(t *testing.T) {
	h := newTestHarness(t)
	created := decodeData[config.Route](t, decodeEnvelope(t,
		h.request(t, http.MethodPost, "/api/routes", newRoute("a.test"))))
	id := created.ID

	listRec := h.request(t, http.MethodGet, "/api/routes", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d", listRec.Code)
	}
	list := decodeData[[]config.Route](t, decodeEnvelope(t, listRec))
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("list = %+v, want created route", list)
	}

	getRec := h.request(t, http.MethodGet, "/api/routes/"+id, nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get status = %d; body=%s", getRec.Code, getRec.Body.String())
	}
	got := decodeData[config.Route](t, decodeEnvelope(t, getRec))
	if got.ID != id {
		t.Fatalf("get ID = %q, want %q", got.ID, id)
	}

	updated := got
	updated.Name = "updated name"
	updated.Target = "127.0.0.1:9090"
	putRec := h.request(t, http.MethodPut, "/api/routes/"+id, updated)
	if putRec.Code != http.StatusOK {
		t.Fatalf("put status = %d; body=%s", putRec.Code, putRec.Body.String())
	}
	putRoute := decodeData[config.Route](t, decodeEnvelope(t, putRec))
	if putRoute.Name != "updated name" || putRoute.Target != "127.0.0.1:9090" {
		t.Fatalf("put route = %+v", putRoute)
	}
	if stored := h.cfg.GetConfig().Routes[0]; stored.Name != "updated name" || stored.Target != "127.0.0.1:9090" {
		t.Fatalf("manager route = %+v", stored)
	}

	disableRec := h.request(t, http.MethodPost, "/api/routes/"+id+"/disable", nil)
	if disableRec.Code != http.StatusOK {
		t.Fatalf("disable status = %d; body=%s", disableRec.Code, disableRec.Body.String())
	}
	disabled := decodeData[config.Route](t, decodeEnvelope(t, disableRec))
	if disabled.Enabled {
		t.Fatal("disable returned enabled route")
	}
	if _, ok := h.router.Lookup("a.test"); ok {
		t.Fatal("router still has disabled route")
	}

	enableRec := h.request(t, http.MethodPost, "/api/routes/"+id+"/enable", nil)
	if enableRec.Code != http.StatusOK {
		t.Fatalf("enable status = %d; body=%s", enableRec.Code, enableRec.Body.String())
	}
	enabled := decodeData[config.Route](t, decodeEnvelope(t, enableRec))
	if !enabled.Enabled {
		t.Fatal("enable returned disabled route")
	}
	if _, ok := h.router.Lookup("a.test"); !ok {
		t.Fatal("router missing re-enabled route")
	}

	delRec := h.request(t, http.MethodDelete, "/api/routes/"+id, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete status = %d; body=%s", delRec.Code, delRec.Body.String())
	}
	deleted := decodeData[config.Route](t, decodeEnvelope(t, delRec))
	if deleted.ID != id {
		t.Fatalf("deleted ID = %q, want %q", deleted.ID, id)
	}
	if routes := h.cfg.GetConfig().Routes; len(routes) != 0 {
		t.Fatalf("manager routes after delete = %+v", routes)
	}
	if _, ok := h.router.Lookup("a.test"); ok {
		t.Fatal("router still has deleted route")
	}
}

func TestNonexistentRoute(t *testing.T) {
	h := newTestHarness(t)
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/routes/missing", nil},
		{http.MethodPut, "/api/routes/missing", newRoute("x.test")},
		{http.MethodDelete, "/api/routes/missing", nil},
		{http.MethodPost, "/api/routes/missing/enable", nil},
		{http.MethodPost, "/api/routes/missing/disable", nil},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := h.request(t, tc.method, tc.path, tc.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
			}
			if err := apiError(t, rec); err.Code != "ROUTE_NOT_FOUND" {
				t.Fatalf("error code = %q, want ROUTE_NOT_FOUND", err.Code)
			}
		})
	}
}

func TestOversizedBody(t *testing.T) {
	h := newTestHarness(t)
	big := strings.Repeat("x", 1<<20+1024)
	req := httptest.NewRequest(http.MethodPost, "/api/routes", strings.NewReader(big))
	rec := httptest.NewRecorder()
	h.server.RoutesHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413; body=%s", rec.Code, rec.Body.String())
	}
	if err := apiError(t, rec); err.Code != "PAYLOAD_TOO_LARGE" {
		t.Fatalf("error code = %q, want PAYLOAD_TOO_LARGE", err.Code)
	}
}

func TestInvalidJSON(t *testing.T) {
	h := newTestHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/api/routes", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	h.server.RoutesHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	apiError(t, rec)
}

func TestTrailingMalformedJSON(t *testing.T) {
	h := newTestHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/api/routes", strings.NewReader(`{"name":"x"} trailing`))
	rec := httptest.NewRecorder()
	h.server.RoutesHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if err := apiError(t, rec); err.Code != "INVALID_JSON" {
		t.Fatalf("error code = %q, want INVALID_JSON", err.Code)
	}
	if routes := h.cfg.GetConfig().Routes; len(routes) != 0 {
		t.Fatalf("manager routes = %+v, want empty", routes)
	}
}

func TestValidationFailure(t *testing.T) {
	h := newTestHarness(t)
	bad := newRoute("bad.test")
	bad.Scheme = "ftp"
	rec := h.request(t, http.MethodPost, "/api/routes", bad)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	apiError(t, rec)
	if routes := h.cfg.GetConfig().Routes; len(routes) != 0 {
		t.Fatalf("manager routes = %+v, want empty", routes)
	}
}

func TestWrongMethodAndPath(t *testing.T) {
	h := newTestHarness(t)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/health"},
		{http.MethodPatch, "/api/routes"},
		{http.MethodGet, "/api/unknown"},
		{http.MethodGet, "/not-api"},
	} {
		rec := h.request(t, tc.method, tc.path, nil)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: status = %d, want 404 or 405", tc.method, tc.path, rec.Code)
		}
		apiError(t, rec)
	}
}

func TestProxyHandlerReflectsDisableImmediately(t *testing.T) {
	h := newTestHarness(t)
	created := decodeData[config.Route](t, decodeEnvelope(t,
		h.request(t, http.MethodPost, "/api/routes", newRoute("proxy.test"))))

	proxyHandler := h.server.ProxyHandler()
	req := httptest.NewRequest(http.MethodGet, "http://proxy.test/path", nil)
	rec := httptest.NewRecorder()
	proxyHandler.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound {
		t.Fatal("proxy handler returned 404 for enabled route")
	}

	if rec := h.request(t, http.MethodPost, "/api/routes/"+created.ID+"/disable", nil); rec.Code != http.StatusOK {
		t.Fatalf("disable status = %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "http://proxy.test/path", nil)
	rec = httptest.NewRecorder()
	proxyHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("proxy status after disable = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

func TestRunStartsAndShutsDownOnContextCancel(t *testing.T) {
	h := newTestHarness(t)
	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen proxy: %v", err)
	}
	proxyAddr := proxyLn.Addr().String()
	if err := proxyLn.Close(); err != nil {
		t.Fatalf("close proxy listener: %v", err)
	}
	adminLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen admin: %v", err)
	}
	adminAddr := adminLn.Addr().String()
	if err := adminLn.Close(); err != nil {
		t.Fatalf("close admin listener: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.server.Run(ctx, proxyAddr, adminAddr) }()

	deadline := time.Now().Add(3 * time.Second)
	var adminOK bool
	for time.Now().Before(deadline) {
		resp, err := http.Get("http://" + adminAddr + "/api/health")
		if err == nil {
			adminOK = resp.StatusCode == http.StatusOK
			resp.Body.Close()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !adminOK {
		t.Fatal("admin server did not become ready")
	}

	resp, err := http.Get("http://" + proxyAddr + "/missing")
	if err != nil {
		t.Fatalf("proxy server not reachable: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("proxy status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after context cancellation")
	}

	_, err = net.DialTimeout("tcp", adminAddr, 200*time.Millisecond)
	if err == nil {
		t.Fatal("admin listener still open after shutdown")
	}
}

func TestRunReturnsBindErrorWithoutBlocking(t *testing.T) {
	h := newTestHarness(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.server.Run(ctx, ln.Addr().String(), "127.0.0.1:0") }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "bind") && !strings.Contains(strings.ToLower(err.Error()), "address") {
			t.Fatalf("Run error = %v, want bind error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run blocked after a listener failed to bind")
	}
}

func TestConcurrentCreatesAreSerialized(t *testing.T) {
	h := newTestHarness(t)
	const n = 20
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			route := newRoute(fmt.Sprintf("route-%d.test", i))
			rec := h.request(t, http.MethodPost, "/api/routes", route)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("create %d: status %d: %s", i, rec.Code, rec.Body.String())
				return
			}
			errs <- nil
		}(i)
	}
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if routes := h.cfg.GetConfig().Routes; len(routes) != n {
		t.Fatalf("manager has %d routes, want %d", len(routes), n)
	}
	if raw, err := os.ReadFile(h.cfg.Path()); err != nil {
		t.Fatalf("read config: %v", err)
	} else if !json.Valid(raw) {
		t.Fatal("config file is invalid JSON after concurrent writes")
	}
}
