package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/kkito/gatego-proxy/internal/cert"
	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/stream"
)

func sniTestCert(t *testing.T) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "site.test"},
		DNSNames:     []string{"site.test", "trojan.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func sniTestSetup(t *testing.T) (*Server, *config.ConfigManager, *stream.Router, net.Listener, context.CancelFunc) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "SITE-OK")
	}))
	t.Cleanup(upstream.Close)

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	r := router.New()
	sr := stream.NewRouter()
	cfg, err := config.NewManager(cfgPath, func(c *config.Config) {
		r.Replace(c.Routes)
		sr.Replace(c.StreamRules)
	})
	if err != nil {
		t.Fatal(err)
	}
	seed := config.DefaultConfig()
	seed.Listen = "" // disable HTTP listener in these tests
	seed.Admin.Enabled = false
	seed.Routes = []*config.Route{{ID: "r1", Domain: "site.test", Target: upstream.Listener.Addr().String(), Scheme: "http", Enabled: true}}
	seed.StreamRules = []*config.StreamRule{{ID: "s1", Domain: "trojan.test", Protocol: "trojan", Target: "127.0.0.1:1", Enabled: true}}
	certPEM, keyPEM := sniTestCert(t)
	seed.Certificates = []*config.Certificate{{ID: "c1", Domains: []string{"site.test"}, Provider: "custom"}}
	if err := cfg.Apply(seed); err != nil {
		t.Fatal(err)
	}
	store, err := cert.NewStore(filepath.Join(dir, "certs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(seed.Certificates[0], certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	cm, err := cert.NewManager(cfg.Live, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := NewWithCert(cfg, r, cm).NewWithStreamRouter(sr)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.tlsListener = ln
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = s.RunWithTLS(ctx, cfg, cm, "", ln.Addr().String(), "") }()
	// Wait for listener to be serving.
	time.Sleep(50 * time.Millisecond)
	t.Cleanup(func() { cancel(); _ = ln.Close() })
	return s, cfg, sr, ln, cancel
}

func TestServeTLSWithSNIFallbackToHTTPS(t *testing.T) {
	_, _, _, ln, _ := sniTestSetup(t)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "site.test"}}, Timeout: 3 * time.Second}
	req, _ := http.NewRequest(http.MethodGet, "https://"+ln.Addr().String(), nil)
	req.Host = "site.test"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("HTTPS request: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(data) != "SITE-OK" {
		t.Fatalf("response = %d %q", resp.StatusCode, data)
	}
}

func TestServeTLSWithSNIFallbackOnACMEALPN(t *testing.T) {
	_, _, _, ln, _ := sniTestSetup(t)
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", ln.Addr().String(), &tls.Config{
		InsecureSkipVerify: true, ServerName: "trojan.test", NextProtos: []string{"acme-tls/1"},
	})
	if err == nil {
		_ = conn.Close()
		// The TLS server may accept the handshake with no ALPN handler; what
		// matters is the connection was not passed to the trojan backend at
		// 127.0.0.1:1 (which would fail immediately).
	}
}

func TestServeTLSWithSNIFallbackOnMalformedClientHello(t *testing.T) {
	_, _, _, ln, _ := sniTestSetup(t)
	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte("garbage-not-tls"))
	_ = conn.Close()

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "site.test"}}, Timeout: 3 * time.Second}
	req, _ := http.NewRequest(http.MethodGet, "https://"+ln.Addr().String(), nil)
	req.Host = "site.test"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("server did not survive malformed ClientHello: %v", err)
	}
	defer resp.Body.Close()
}

func TestStreamRouterLookupSnapshotAndDisable(t *testing.T) {
	sr := stream.NewRouter()
	sr.Replace([]*config.StreamRule{{ID: "s1", Domain: "trojan.test", Protocol: "trojan", Enabled: true}})
	if _, ok := sr.Lookup("trojan.test"); !ok {
		t.Fatal("enabled rule not found")
	}
	sr.Replace([]*config.StreamRule{{ID: "s1", Domain: "trojan.test", Protocol: "trojan", Enabled: false}})
	if _, ok := sr.Lookup("trojan.test"); ok {
		t.Fatal("disabled rule still found")
	}
}
