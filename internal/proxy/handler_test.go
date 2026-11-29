package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
)

type errorBody struct {
	OK    bool `json:"ok"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func newRouter(routes ...*config.Route) *router.Router {
	r := router.New()
	r.Replace(routes)
	return r
}

func route(domain, target, scheme string, preserveHost bool) *config.Route {
	return &config.Route{Domain: domain, Target: target, Scheme: scheme, Enabled: true, PreserveHost: preserveHost}
}

func get(t *testing.T, handler http.Handler, host, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func assertNotFound(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON 404 body %q: %v", rec.Body.String(), err)
	}
	if body.OK {
		t.Fatalf("404 body ok = true, want false: %s", rec.Body.String())
	}
	if body.Error.Code != "ROUTE_NOT_FOUND" || body.Error.Message != "route not found" {
		t.Fatalf("404 error = %+v, want ROUTE_NOT_FOUND / route not found", body.Error)
	}
}

func assertBadGateway(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502; body=%s", rec.Code, rec.Body.String())
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON 502 body %q: %v", rec.Body.String(), err)
	}
	if body.OK {
		t.Fatalf("502 body ok = true, want false: %s", rec.Body.String())
	}
}

func TestNewHandlerForwardsHTTPPathAndQuery(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream", "yes")
		_, _ = io.WriteString(w, r.URL.Path+"?"+r.URL.RawQuery)
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	h := NewHandler(newRouter(route("app.test", upstreamURL.Host, "http", false)), nil)

	rec := get(t, h, "app.test", "http://app.test/orders/42?debug=1&q=a%20b")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Body.String(), "/orders/42?debug=1&q=a%20b"; got != want {
		t.Fatalf("upstream received %q, want %q", got, want)
	}
	if got := rec.Header().Get("X-Upstream"); got != "yes" {
		t.Fatalf("X-Upstream = %q, want yes", got)
	}
}

func TestNewHandlerForwardsHTTPSToTLSServer(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "secure:"+r.URL.Path)
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	h := NewHandler(newRouter(route("secure.test", upstreamURL.Host, "https", false)), upstream.Client().Transport)

	rec := get(t, h, "secure.test", "http://secure.test/private")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Body.String(), "secure:/private"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestNewHandlerUnmatchedAndEmptyHostReturn404(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	h := NewHandler(newRouter(route("app.test", upstreamURL.Host, "http", false)), nil)

	for _, host := range []string{"unknown.test", "", "   "} {
		rec := get(t, h, host, "http://app.test/")
		assertNotFound(t, rec)
	}
}

func TestNewHandlerPreserveHost(t *testing.T) {
	seen := make(chan string, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Host
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	targetHost := upstreamURL.Host

	t.Run("preserved", func(t *testing.T) {
		h := NewHandler(newRouter(route("original.test", targetHost, "http", true)), nil)
		rec := get(t, h, "original.test:8080", "http://original.test:8080/path")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if got := <-seen; got != "original.test:8080" {
			t.Fatalf("upstream Host = %q, want original.test:8080", got)
		}
	})

	t.Run("replaced", func(t *testing.T) {
		h := NewHandler(newRouter(route("app.test", targetHost, "http", false)), nil)
		rec := get(t, h, "app.test", "http://app.test/path")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if got := <-seen; got != targetHost {
			t.Fatalf("upstream Host = %q, want target host %q", got, targetHost)
		}
	})
}

func TestNewHandlerUpstreamClosedReturns502(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	targetHost := upstreamURL.Host
	upstream.Close()

	h := NewHandler(newRouter(route("app.test", targetHost, "http", false)), nil)
	rec := get(t, h, "app.test", "http://app.test/")
	assertBadGateway(t, rec)
}

func TestNewHandlerDisabledRouteReturns404(t *testing.T) {
	disabled := route("disabled.test", "127.0.0.1:1", "http", false)
	disabled.Enabled = false
	h := NewHandler(newRouter(disabled), nil)

	rec := get(t, h, "disabled.test", "http://disabled.test/")
	assertNotFound(t, rec)
}

func TestNewHandlerHostWithPortNormalized(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "matched")
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	h := NewHandler(newRouter(route("APP.test", upstreamURL.Host, "http", false)), nil)

	rec := get(t, h, "App.Test:8443", "http://app.test:8443/match")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Body.String(), "matched"; !strings.EqualFold(got, want) {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestHostHeaderOverridesPreserveHost(t *testing.T) {
	seen := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Host
	}))
	defer upstream.Close()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	r := route("host.test", u.Host, "http", true)
	r.HostHeader = "custom.example"
	h := NewHandler(newRouter(r), nil)
	rec := get(t, h, "host.test", "http://host.test/path")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := <-seen; got != "custom.example" {
		t.Fatalf("upstream Host = %q, want custom.example", got)
	}
}

func TestSSEStream(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 1; i <= 3; i++ {
			_, _ = io.WriteString(w, "data:"+string(rune('0'+i))+"\n\n")
			w.(http.Flusher).Flush()
		}
	}))
	defer upstream.Close()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	h := NewHandler(newRouter(route("sse.test", u.Host, "http", false)), nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://sse.test/events", nil)
	req.Host = "sse.test"
	h.ServeHTTP(rec, req)
	if got, want := rec.Body.String(), "data:1\n\ndata:2\n\ndata:3\n\n"; got != want {
		t.Fatalf("SSE body = %q, want %q", got, want)
	}
}

func TestWebSocketUpgradePassthrough(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Connection"), "Upgrade") {
			t.Error("upstream did not receive Connection: Upgrade")
		}
		w.Header().Set("Connection", "Upgrade")
		w.Header().Set("Upgrade", "websocket")
		w.WriteHeader(http.StatusSwitchingProtocols)
	}))
	defer upstream.Close()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	h := NewHandler(newRouter(route("ws.test", u.Host, "http", false)), nil)
	proxyServer := httptest.NewServer(h)
	defer proxyServer.Close()

	req, _ := http.NewRequest(http.MethodGet, proxyServer.URL+"/ws", nil)
	req.Host = "ws.test"
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upgrade request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.StatusCode)
	}
	if got := resp.Header.Get("Upgrade"); got != "websocket" {
		t.Fatalf("Upgrade = %q, want websocket", got)
	}
}

func TestPreserveHostDoesNotSetForwardedHostButDirectorAlwaysDoes(t *testing.T) {
	// X-Forwarded-Host must carry the original Host even when preserveHost is
	// false (the default) so upstream apps can reconstruct absolute URLs.
	var gotFwd, gotHost string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotFwd = r.Header.Get("X-Forwarded-Host")
		gotHost = r.Host
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	target := strings.TrimPrefix(up.URL, "http://")
	r := router.New()
	r.Replace([]*config.Route{{ID: "r", Domain: "app.test", Target: target, Scheme: "http", Enabled: true}})
	srv := httptest.NewServer(NewHandler(r, nil))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Host = "app.test:8080"
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	resp.Body.Close()
	if gotFwd != "app.test:8080" {
		t.Fatalf("X-Forwarded-Host = %q, want original Host", gotFwd)
	}
	if gotHost != target {
		t.Fatalf("upstream Host = %q, want target %q", gotHost, target)
	}
}
