// Package server assembles the admin API and the proxy HTTP handlers.
package server

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/kkito/gatego-proxy/internal/cert"
	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/proxy"
	"github.com/kkito/gatego-proxy/internal/router"
)

// Server wires the shared configuration manager and router into HTTP handlers.
type Server struct {
	cfg *config.ConfigManager
	r   *router.Router
	cm  *cert.Manager
	renewedAt sync.Map // certificate ID -> time.Time of last explicit renew
}

// New returns a Server using cfg and r. The manager's onChange callback is
// injected by the assembly layer when it constructs cfg; New does not replace
// it.
func New(cfg *config.ConfigManager, r *router.Router) *Server {
	return &Server{cfg: cfg, r: r}
}

// NewWithCert returns a Server with certificate management enabled.
func NewWithCert(cfg *config.ConfigManager, r *router.Router, cm *cert.Manager) *Server {
	return &Server{cfg: cfg, r: r, cm: cm}
}

// NewAdminHandler serves routes, settings, certificates and auth status.
func (s *Server) NewAdminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api/", http.StatusMovedPermanently)
	})
	mux.Handle("/api/", s.extendedAPIHandler())
	mux.Handle("/", staticHandler())
	return mux
}

// RoutesHandler exposes the admin API only.
func (s *Server) RoutesHandler() http.Handler {
	return s.routesHandler()
}

// AdminHandler serves the JSON API under /api/ and the embedded SPA at /.
func (s *Server) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	// Exact /api is part of the API namespace; never let it fall through to
	// the static SPA handler. ServeMux redirects /api to /api/ for the API mux.
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api/", http.StatusMovedPermanently)
	})
	mux.Handle("/api/", s.RoutesHandler())
	mux.Handle("/", staticHandler())
	return mux
}

// ProxyHandler forwards requests according to the live router.
func (s *Server) ProxyHandler() http.Handler {
	return proxy.NewHandler(s.r, nil)
}

// Run serves the proxy and admin listeners until ctx is cancelled or either
// server fails. Shutdown is graceful, and the first non-ErrServerClosed error
// is returned.
func (s *Server) Run(ctx context.Context, proxyAddr, adminAddr string) error {
	servers := []*http.Server{
		{Addr: proxyAddr, Handler: s.ProxyHandler()},
		{Addr: adminAddr, Handler: s.AdminHandler()},
	}
	errCh := make(chan error, len(servers))
	for _, srv := range servers {
		go func(srv *http.Server) {
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
				return
			}
			errCh <- nil
		}(srv)
	}

	select {
	case err := <-errCh:
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, srv := range servers {
			_ = srv.Shutdown(shutdownCtx)
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, srv := range servers {
			_ = srv.Shutdown(shutdownCtx)
		}
		return nil
	}
}
