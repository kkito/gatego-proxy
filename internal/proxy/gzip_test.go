package proxy

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
)

func gzipUpstream(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func gzipProxy(t *testing.T, target string, minBytes int) http.Handler {
	t.Helper()
	return NewHandlerWithOptions(newRouter(route("gz.test", strings.TrimPrefix(target, "http://"), "http", false)),
		nil, config.GzipConfig{Enabled: true, MinBytes: minBytes})
}

func TestGzipCompresses(t *testing.T) {
	srv := gzipUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, strings.Repeat("hello ", 200))
	})
	h := gzipProxy(t, srv.URL, 1)
	req := httptest.NewRequest(http.MethodGet, "http://gz.test/", nil)
	req.Host = "gz.test"
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("Vary = %q, want Accept-Encoding", rec.Header().Get("Vary"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer zr.Close()
	data, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read decompressed: %v", err)
	}
	if got, want := string(data), strings.Repeat("hello ", 200); got != want {
		t.Fatalf("decompressed body mismatch")
	}
}

func TestGzipSkipsExistingEncoding(t *testing.T) {
	srv := gzipUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = io.WriteString(w, "already")
	})
	h := gzipProxy(t, srv.URL, 0)
	req := httptest.NewRequest(http.MethodGet, "http://gz.test/", nil)
	req.Host = "gz.test"
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Body.String(); got != "already" {
		t.Fatalf("body = %q, want untouched %q", got, "already")
	}
}

func TestGzipSkipsSmallAndNoAccept(t *testing.T) {
	srv := gzipUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "tiny")
	})
	h := gzipProxy(t, srv.URL, 1024)
	for _, accept := range []string{"", "gzip"} {
		req := httptest.NewRequest(http.MethodGet, "http://gz.test/", nil)
		req.Host = "gz.test"
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("Content-Encoding") == "gzip" {
			t.Fatal("small response was compressed")
		}
	}
}

func TestGzipSkipsUpgrade(t *testing.T) {
	srv := gzipUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Connection", "Upgrade")
		w.Header().Set("Upgrade", "websocket")
		w.WriteHeader(http.StatusSwitchingProtocols)
	})
	h := gzipProxy(t, srv.URL, 0)
	proxyServer := httptest.NewServer(h)
	defer proxyServer.Close()
	req, _ := http.NewRequest(http.MethodGet, proxyServer.URL, nil)
	req.Host = "gz.test"
	req.Header.Set("Accept-Encoding", "gzip")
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
	if resp.Header.Get("Content-Encoding") == "gzip" {
		t.Fatal("101 response was compressed")
	}
}
