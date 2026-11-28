package cert

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/kkito/gatego-proxy/internal/config"
)

func newTestManager(t *testing.T, cfg *config.Config, onChange func(*config.Certificate)) *Manager {
	t.Helper()
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	m, err := NewManager(func() *config.Config { return cfg }, s, onChange)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return m
}

func TestHTTP01HandlerServesChallengeOrFallsThrough(t *testing.T) {
	cfg := config.DefaultConfig()
	m := newTestManager(t, cfg, nil)
	rec := httptest.NewRecorder()
	m.HTTPHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/acme-challenge/token", nil))
	// With no pending challenge, autocert rejects the path itself (403/404)
	// rather than delegating to a proxy route. The handler must own this prefix.
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("challenge path status = %d, want autocert 403/404", rec.Code)
	}
}

func failingACMEClient(t *testing.T) *acme.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return &acme.Client{DirectoryURL: srv.URL + "/directory"}
}

func TestGetCertificateCustom(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Certificates = []*config.Certificate{{ID: "c1", Domains: []string{"custom.test"}, Provider: "custom"}}
	m := newTestManager(t, cfg, nil)
	certPEM, keyPEM := testCertPEM(t)
	if err := m.store.Save(cfg.Certificates[0], certPEM, keyPEM); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "custom.test"})
	if err != nil {
		t.Fatalf("GetCertificate: %v", err)
	}
	if got == nil || len(got.Certificate) == 0 {
		t.Fatal("GetCertificate returned no certificate")
	}
}

func TestGetCertificateUnknownHostRejected(t *testing.T) {
	cfg := config.DefaultConfig()
	m := newTestManager(t, cfg, nil)
	_, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "unknown.test"})
	if err == nil {
		t.Fatal("GetCertificate accepted unknown host, want policy rejection")
	}
}

func TestRenewCustomCertRefreshesMetadata(t *testing.T) {
	cfg := config.DefaultConfig()
	c := &config.Certificate{ID: "c1", Domains: []string{"custom.test"}, Provider: "custom"}
	cfg.Certificates = []*config.Certificate{c}
	m := newTestManager(t, cfg, nil)
	certPEM, keyPEM := testCertPEM(t)
	if err := m.store.Save(c, certPEM, keyPEM); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := m.Renew(context.Background(), "c1"); err != nil {
		t.Fatalf("Renew(custom): %v", err)
	}
	if c.NotAfter == 0 {
		t.Fatal("Renew did not update NotAfter")
	}
	if c.Status != "active" {
		t.Fatalf("Status = %q, want active", c.Status)
	}
}

func TestRenewUnknownIDFails(t *testing.T) {
	cfg := config.DefaultConfig()
	m := newTestManager(t, cfg, nil)
	if err := m.Renew(context.Background(), "missing"); err == nil {
		t.Fatal("Renew(missing) succeeded, want error")
	}
}

func TestRenewACMEFailureRecordsError(t *testing.T) {
	cfg := config.DefaultConfig()
	c := &config.Certificate{ID: "c1", Domains: []string{"acme.test"}, Provider: "letsencrypt"}
	cfg.Certificates = []*config.Certificate{c}
	changed := false
	m := newTestManager(t, cfg, func(*config.Certificate) { changed = true })
	m.acmeClient = failingACMEClient(t)
	if err := m.Renew(context.Background(), "c1"); err == nil {
		t.Fatal("Renew against failing ACME server succeeded, want error")
	}
	if c.LastError == "" || c.Status != "error" || !changed {
		t.Fatalf("failure not recorded: status=%q lastError=%q onChange=%v", c.Status, c.LastError, changed)
	}
}

func TestRenewLoopSkipsFreshCerts(t *testing.T) {
	cfg := config.DefaultConfig()
	c := &config.Certificate{ID: "c1", Domains: []string{"custom.test"}, Provider: "custom"}
	cfg.Certificates = []*config.Certificate{c}
	m := newTestManager(t, cfg, nil)
	certPEM, keyPEM := testCertPEM(t)
	if err := m.store.Save(c, certPEM, keyPEM); err != nil {
		t.Fatalf("Save: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.RunRenewLoop(ctx, 20*time.Millisecond); close(done) }()
	time.Sleep(80 * time.Millisecond)
	cancel()
	<-done
	if strings.Contains(c.LastError, "renew") {
		t.Fatalf("fresh cert was renewed: %q", c.LastError)
	}
}

func TestTLSConfigIncludesALPN(t *testing.T) {
	m := newTestManager(t, config.DefaultConfig(), nil)
	tc := m.TLSConfig()
	want := map[string]bool{"h2": false, "http/1.1": false, "acme-tls/1": false}
	for _, proto := range tc.NextProtos {
		if _, ok := want[proto]; ok {
			want[proto] = true
		}
	}
	for proto, found := range want {
		if !found {
			t.Errorf("NextProtos missing %q: %v", proto, tc.NextProtos)
		}
	}
}
