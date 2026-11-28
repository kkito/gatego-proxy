//go:build e2e

package e2e

import (
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/kkito/gatego-proxy/internal/cert"
	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/server"
)

func TestHTTPSAndFeatures(t *testing.T) {
	upstream := newUpstream(t, "e2e-service")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	r := router.New()
	cfg, err := config.NewManager(path, func(c *config.Config) { r.Replace(c.Routes) })
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	seed := config.DefaultConfig()
	seed.Routes = []*config.Route{{ID: "r1", Name: "site", Domain: "site.test", Target: upstream, Scheme: "http", Enabled: true}}
	if err := cfg.Apply(seed); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	store, err := cert.NewStore(filepath.Join(dir, "certs"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cm, err := cert.NewManagerWithClient(cfg.Live, store, nil, &acme.Client{DirectoryURL: "http://127.0.0.1:1/directory"})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	s := server.NewWithCert(cfg, r, cm)

	t.Run("admin API and settings", func(t *testing.T) {
		admin := httptest.NewServer(s.NewAdminHandler())
		defer admin.Close()
		status, body := doJSONRequest(t, admin, http.MethodGet, "/api/health", nil)
		if status != http.StatusOK || !strings.Contains(body, `"ok":true`) {
			t.Fatalf("health: %d %s", status, body)
		}
	})

	t.Run("gzip and SSE through proxy handler", func(t *testing.T) {
		stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for i := 1; i <= 2; i++ {
				_, _ = io.WriteString(w, "data:"+string(rune('0'+i))+"\n\n")
				w.(http.Flusher).Flush()
			}
		}))
		defer stream.Close()
		cfgMut := config.DefaultConfig()
		cfgMut.Routes = []*config.Route{{ID: "sse", Domain: "sse.test", Target: strings.TrimPrefix(stream.URL, "http://"), Scheme: "http", Enabled: true}}
		rr := router.New()
		rr.Replace(cfgMut.Routes)
		h := server.New(cfg, rr).ProxyHandler()
		srv := httptest.NewServer(h)
		defer srv.Close()
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		req.Host = "sse.test"
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("SSE request: %v", err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read SSE: %v", err)
		}
		if !strings.Contains(string(raw), "data:1") || !strings.Contains(string(raw), "data:2") {
			t.Fatalf("SSE stream lost events: %q", string(raw))
		}
	})

	t.Run("HTTPS route forwarding", func(t *testing.T) {
		certPEM, keyPEM := writeSelfSigned(t)
		c := &config.Certificate{ID: "c1", Domains: []string{"site.test"}, Provider: "custom", Status: "active"}
		if err := store.Save(c, certPEM, keyPEM); err != nil {
			t.Fatalf("Save cert: %v", err)
		}
		if err := cfg.Mutate(func(x *config.Config) error {
			x.Certificates = []*config.Certificate{c}
			return nil
		}); err != nil {
			t.Fatalf("Mutate cert: %v", err)
		}
		tlsServer := &http.Server{Addr: "127.0.0.1:0", Handler: s.ProxyHandler(), TLSConfig: cm.TLSConfig()}
		ln, err := tls.Listen("tcp", tlsServer.Addr, tlsServer.TLSConfig)
		if err != nil {
			t.Fatalf("TLS listen: %v", err)
		}
		go func() { _ = tlsServer.Serve(ln) }()
		defer func() { ctx, cancel := context.WithTimeout(context.Background(), time.Second); defer cancel(); _ = tlsServer.Shutdown(ctx) }()

		client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "site.test"}}, Timeout: 3 * time.Second}
		req, _ := http.NewRequest(http.MethodGet, "https://"+ln.Addr().String(), nil)
		req.Host = "site.test"
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("HTTPS request: %v", err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || string(data) != "e2e-service" {
			t.Fatalf("HTTPS response = %d %q", resp.StatusCode, data)
		}
	})

	t.Run("gzip compresses text", func(t *testing.T) {
		bodyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, strings.Repeat("payload ", 100))
		}))
		defer bodyServer.Close()
		if err := cfg.Mutate(func(x *config.Config) error {
			x.Gzip.MinBytes = 1
			x.Routes = []*config.Route{{ID: "gz", Domain: "gz.test", Target: strings.TrimPrefix(bodyServer.URL, "http://"), Scheme: "http", Enabled: true}}
			return nil
		}); err != nil {
			t.Fatalf("Mutate gzip config: %v", err)
		}
		srv := httptest.NewServer(s.ProxyHandler())
		defer srv.Close()
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		req.Host = "gz.test"
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("gzip request: %v", err)
		}
		defer resp.Body.Close()
		if resp.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", resp.Header.Get("Content-Encoding"))
		}
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer zr.Close()
		data, err := io.ReadAll(zr)
		if err != nil || len(data) == 0 {
			t.Fatalf("decompressed: %v, len=%d", err, len(data))
		}
	})

	t.Run("certificate renew endpoint survives", func(t *testing.T) {
		admin := httptest.NewServer(s.NewAdminHandler())
		defer admin.Close()
		status, body := doJSONRequest(t, admin, http.MethodPost, "/api/certificates/c1/renew", nil)
		if status != http.StatusOK {
			t.Fatalf("renew: %d %s", status, body)
		}
		var env struct {
			Data config.Certificate `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &env); err != nil {
			t.Fatalf("decode renew: %v", err)
		}
		if env.Data.ID != "c1" {
			t.Fatalf("renew returned %+v", env.Data)
		}
	})
}

func generateSelfSigned(t *testing.T, certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "site.test"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"site.test"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatalf("write key: %v", err)
	}
}

func writeSelfSigned(t *testing.T) ([]byte, []byte) {
	t.Helper()
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "c.crt"), filepath.Join(dir, "c.key")
	// Reuse the same generation code as the server tests via a tiny local helper.
	generateSelfSigned(t, certPath, keyPath)
	return mustRead(t, certPath), mustRead(t, keyPath)
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	return data
}
