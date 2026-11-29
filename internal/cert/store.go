// Package cert manages TLS certificates: local storage, ACME issuance and
// renewal, and certificate selection for incoming TLS connections.
package cert

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/acme/autocert"

	"github.com/kkito/gatego-proxy/internal/config"
)

// ErrCacheMiss is autocert's cache-miss sentinel. autocert compares cache
// errors with a direct == check, so returning a look-alike error breaks
// first-time certificate issuance (TLS handshake fails with cache miss).
var ErrCacheMiss = autocert.ErrCacheMiss

// Store persists certificate and key material as files in a directory.
type Store struct {
	dir string
}

// NewStore creates dir when needed and returns a Store rooted there.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create cert dir %q: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

func (s *Store) paths(id string) (string, string) {
	return filepath.Join(s.dir, id+".crt"), filepath.Join(s.dir, id+".key")
}

// Save writes the PEM material for c with 0600 permissions.
func (s *Store) Save(c *config.Certificate, certPEM, keyPEM []byte) error {
	certPath, keyPath := s.paths(c.ID)
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		return fmt.Errorf("write cert %q: %w", certPath, err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return fmt.Errorf("write key %q: %w", keyPath, err)
	}
	return nil
}

// Load reads the certificate and key for c from disk.
func (s *Store) Load(c *config.Certificate) (*tls.Certificate, error) {
	certPath, keyPath := s.paths(c.ID)
	// External certificate paths (e.g. certs renewed by lego) take priority.
	if c.CertPath != "" && c.KeyPath != "" {
		certPath, keyPath = c.CertPath, c.KeyPath
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("load cert %q: %w", c.ID, err)
	}
	return &pair, nil
}

// Delete removes the stored certificate and key for id. Missing files are
// treated as success.
func (s *Store) Delete(id string) error {
	certPath, keyPath := s.paths(id)
	for _, path := range []string{certPath, keyPath} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %q: %w", path, err)
		}
	}
	return nil
}

// cache adapts Store to autocert.Cache. autocert keys are domain names; the
// material is stored as a combined PEM under a sanitized file name.
type cache struct{ store *Store }

func (c cache) Get(_ context.Context, key string) ([]byte, error) {
	path := filepath.Join(c.store.dir, ".acme-"+key+".pem")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, autocert.ErrCacheMiss
	}
	return data, err
}

func (c cache) Put(_ context.Context, key string, data []byte) error {
	return os.WriteFile(filepath.Join(c.store.dir, ".acme-"+key+".pem"), data, 0o600)
}

func (c cache) Delete(_ context.Context, key string) error {
	err := os.Remove(filepath.Join(c.store.dir, ".acme-"+key+".pem"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
