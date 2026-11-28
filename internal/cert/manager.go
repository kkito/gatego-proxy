package cert

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/util"
)

// Manager issues, stores and selects TLS certificates.
type Manager struct {
	store      *Store
	cfg        func() *config.Config
	onChange   func(*config.Certificate)
	acme       *autocert.Manager
	acmeClient *acme.Client
	promptTOS  bool
}

// NewManager builds a Manager using an ACME client derived from the live
// configuration.
func NewManager(cfg func() *config.Config, store *Store, onChange func(*config.Certificate)) (*Manager, error) {
	return NewManagerWithClient(cfg, store, onChange, nil)
}

// NewManagerWithClient builds a Manager with an injectable ACME client, used
// by tests to point at a local fake directory.
func NewManagerWithClient(cfg func() *config.Config, store *Store, onChange func(*config.Certificate), client *acme.Client) (*Manager, error) {
	if cfg == nil {
		return nil, errors.New("nil config getter")
	}
	m := &Manager{
		store:      store,
		cfg:        cfg,
		onChange:   onChange,
		acmeClient: client,
	}
	m.buildAutocert()
	return m, nil
}

func (m *Manager) buildAutocert() {
	cfg := m.cfg()
	client := m.acmeClient
	if client == nil {
		client = &acme.Client{}
		if cfg.ACME.DirectoryURL != "" {
			client.DirectoryURL = cfg.ACME.DirectoryURL
		}
	}
	m.acme = &autocert.Manager{
		Prompt:      autocert.AcceptTOS,
		Cache:       cache{store: m.store},
		HostPolicy:  m.hostPolicy,
		RenewBefore: 30 * 24 * time.Hour,
		Client:      client,
		Email:       cfg.ACME.Email,
	}
}

func (m *Manager) hostPolicy(ctx context.Context, host string) error {
	host = util.NormalizeHost(host)
	if host == "" {
		return errors.New("invalid host")
	}
	for _, c := range m.cfg().Certificates {
		if c == nil || c.Provider != "letsencrypt" {
			continue
		}
		for _, domain := range c.Domains {
			if util.NormalizeHost(domain) == host {
				return nil
			}
		}
	}
	return fmt.Errorf("host %q is not configured for ACME", host)
}

// HTTPHandler serves ACME HTTP-01 challenges. Non-challenge paths return 404
// from autocert; the caller mounts it only on the challenge prefix.
func (m *Manager) HTTPHandler() http.Handler {
	return m.acme.HTTPHandler(nil)
}

// TLSConfig returns a TLS config that selects certificates by SNI.
func (m *Manager) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"h2", "http/1.1", "acme-tls/1"},
		GetCertificate: m.GetCertificate,
	}
}

// GetCertificate returns the certificate for hello.ServerName. Custom certs
// are loaded from the local store; Let's Encrypt certs come from autocert.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	host := util.NormalizeHost(hello.ServerName)
	if host == "" {
		return nil, errors.New("missing server name")
	}
	for _, c := range m.cfg().Certificates {
		if c == nil || c.Provider != "custom" {
			continue
		}
		for _, domain := range c.Domains {
			if util.NormalizeHost(domain) == host {
				return m.store.Load(c)
			}
		}
	}
	for _, c := range m.cfg().Certificates {
		if c == nil || c.Provider != "letsencrypt" {
			continue
		}
		for _, domain := range c.Domains {
			if util.NormalizeHost(domain) == host {
				return m.acme.GetCertificate(&tls.ClientHelloInfo{ServerName: domain})
			}
		}
	}
	return nil, fmt.Errorf("no certificate for %q", host)
}

// Renew reissues or refreshes certificate id and updates its metadata.
func (m *Manager) Renew(ctx context.Context, id string) error {
	var found *config.Certificate
	for _, c := range m.cfg().Certificates {
		if c != nil && c.ID == id {
			found = c
			break
		}
	}
	if found == nil {
		return fmt.Errorf("certificate %q not found", id)
	}

	if found.Provider == "custom" {
		pair, err := m.store.Load(found)
		if err != nil {
			return m.recordFailure(found, err)
		}
		m.recordSuccess(found, pair)
		return nil
	}

	if len(found.Domains) == 0 {
		return m.recordFailure(found, errors.New("no domains"))
	}
	if m.acme.Cache != nil {
		if err := m.acme.Cache.Delete(ctx, found.Domains[0]); err != nil && !errors.Is(err, ErrCacheMiss) {
			return m.recordFailure(found, err)
		}
	}
	pair, err := m.acme.GetCertificate(&tls.ClientHelloInfo{ServerName: found.Domains[0]})
	if err != nil {
		return m.recordFailure(found, err)
	}
	m.recordSuccess(found, pair)
	return nil
}

func (m *Manager) recordSuccess(c *config.Certificate, pair *tls.Certificate) {
	now := time.Now()
	c.Status = "active"
	c.LastError = ""
	c.NotBefore = pair.Leaf.NotBefore.Unix()
	c.NotAfter = pair.Leaf.NotAfter.Unix()
	c.RenewAt = pair.Leaf.NotAfter.Add(-30 * 24 * time.Hour).Unix()
	c.UpdatedAt = now.Unix()
	if m.onChange != nil {
		m.onChange(c)
	}
}

func (m *Manager) recordFailure(c *config.Certificate, err error) error {
	c.Status = "error"
	c.LastError = err.Error()
	c.UpdatedAt = time.Now().Unix()
	if m.onChange != nil {
		m.onChange(c)
	}
	return fmt.Errorf("renew certificate %q: %w", c.ID, err)
}

// RunRenewLoop periodically renews certificates nearing expiry. It returns
// when ctx is cancelled.
func (m *Manager) RunRenewLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.renewDue(ctx)
		}
	}
}

func (m *Manager) renewDue(ctx context.Context) {
	now := time.Now()
	for _, c := range m.cfg().Certificates {
		if c == nil || c.Provider == "custom" {
			continue
		}
		due := c.RenewAt > 0 && now.Unix() >= c.RenewAt
		if c.NotAfter > 0 && now.After(time.Unix(c.NotAfter, 0).Add(-30*24*time.Hour)) {
			due = true
		}
		if due {
			_ = m.Renew(ctx, c.ID)
		}
	}
}
