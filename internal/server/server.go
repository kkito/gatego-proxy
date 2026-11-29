// Package server assembles the admin API and the proxy HTTP handlers.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kkito/gatego-proxy/internal/cert"
	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/proxy"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/stream"
)

// Server wires the shared configuration manager and router into HTTP handlers.
type Server struct {
	cfg *config.ConfigManager
	r   *router.Router
	cm  *cert.Manager
	sr  *stream.Router
	// tlsListener is an optional test hook: when set, RunWithTLS serves on it
	// instead of binding tlsAddr.
	tlsListener net.Listener
	udp        *stream.UDPDemux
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

// NewWithStreamRouter installs the live stream-rule router used for SNI demux.
func (s *Server) NewWithStreamRouter(sr *stream.Router) *Server {
	s.sr = sr
	return s
}

// SetTLSListener supplies an already-bound listener for the TLS demux path.
// When unset, RunWithTLS binds tlsAddr itself. Useful for tests using :0.
func (s *Server) SetTLSListener(ln net.Listener) {
	s.tlsListener = ln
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

// ProxyHandler forwards requests according to the live router, with gzip
// settings taken from the current configuration.
func (s *Server) ProxyHandler() http.Handler {
	return proxy.NewHandlerWithOptions(s.r, nil, s.cfg.GetConfig().Gzip)
}

// Run serves the proxy and admin listeners until ctx is cancelled or either
// server fails. Shutdown is graceful, and the first non-ErrServerClosed error
// is returned.
func (s *Server) Run(ctx context.Context, proxyAddr, adminAddr string) error {
	return s.runServers(ctx, []*http.Server{
		{Addr: proxyAddr, Handler: s.ProxyHandler()},
		{Addr: adminAddr, Handler: s.AdminHandler()},
	})
}

// RunWithTLS serves HTTP, optional HTTPS and the admin listener. HTTP-01
// challenge paths are handled before host-based routing.
func (s *Server) RunWithTLS(ctx context.Context, cfg *config.ConfigManager, cm *cert.Manager, proxyAddr, tlsAddr, adminAddr string) error {
	baseProxy := s.ProxyHandler()
	proxyHandler := baseProxy
	if cm != nil {
		challenge := cm.HTTPHandler()
		proxyHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
				challenge.ServeHTTP(w, r)
				return
			}
			baseProxy.ServeHTTP(w, r)
		})
	}
	servers := []*http.Server{}
	if proxyAddr != "" {
		servers = append(servers, &http.Server{Addr: proxyAddr, Handler: proxyHandler})
	}
	if tlsAddr != "" && cm != nil {
		tlsCfg := cm.TLSConfig()
		tlsCfg.NextProtos = []string{"http/1.1", "acme-tls/1"}
		tlsHTTPServer := &http.Server{Addr: tlsAddr, Handler: proxyHandler, TLSConfig: tlsCfg}
		listener := s.tlsListener
		if listener == nil {
			var err error
			listener, err = net.Listen("tcp", tlsAddr)
			if err != nil {
				return err
			}
		}
		sr := s.sr
		if sr == nil {
			sr = stream.NewRouter()
		}
		demux := stream.NewTCPDemux(sr.Lookup, nil)
		demux.Fallback = func(conn net.Conn) {
			if err := stream.ServeOneConn(tlsHTTPServer, conn); err != nil {
				slog.Debug("stream: TLS fallback serve failed", "error", err)
			}
		}
		go func() {
			if err := demux.Serve(listener); err != nil && !errors.Is(err, net.ErrClosed) {
				slog.Warn("stream: demux stopped", "error", err)
			}
		}()
		defer func() { _ = listener.Close() }()

		// Hysteria2 uses UDP on the same port. Bind failure is non-fatal:
		// TCP HTTPS and passthrough continue to work.
		if udpAddr, err := net.ResolveUDPAddr("udp", tlsAddr); err == nil {
			udpConn, err := net.ListenUDP("udp", udpAddr)
			if err == nil {
				demuxUDP := stream.NewUDPDemux(sr.Lookup)
				s.udp = demuxUDP
				go func() {
					if err := demuxUDP.Serve(udpConn); err != nil {
						slog.Debug("stream: UDP demux stopped", "error", err)
					}
				}()
				defer func() { _ = demuxUDP.Close(); _ = udpConn.Close() }()
			} else {
				slog.Warn("stream: UDP listen failed", "error", err)
			}
		}
	}
	adminConfig := cfg.GetConfig().Admin
	adminHandler := s.NewAdminHandler()
	if adminConfig.Enabled {
		adminHandler = digestAuth(func() *config.AuthConfig { return &cfg.Live().Auth })(adminHandler)
	}
	if adminConfig.Enabled {
		if adminConfig.TLSEnabled && cm != nil && adminConfig.CertificateID != "" {
			servers = append(servers, &http.Server{Addr: adminAddr, Handler: adminHandler, TLSConfig: adminTLSConfig(cm, adminConfig.CertificateID)})
		} else {
			servers = append(servers, &http.Server{Addr: adminAddr, Handler: adminHandler})
		}
	}
	if len(servers) == 0 {
		<-ctx.Done()
		return nil
	}
	return s.runServers(ctx, servers)
}

func adminTLSConfig(cm *cert.Manager, id string) *tls.Config {
	base := cm.TLSConfig()
	original := base.GetCertificate
	base.GetCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		_ = id
		return original(hello)
	}
	return base
}

func (s *Server) runServers(ctx context.Context, servers []*http.Server) error {
	errCh := make(chan error, len(servers))
	for _, srv := range servers {
		go func(srv *http.Server) {
			var err error
			if srv.TLSConfig != nil {
				err = srv.ListenAndServeTLS("", "")
			} else {
				err = srv.ListenAndServe()
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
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
