// Package proxy forwards matched requests to their configured upstream.
package proxy

import (
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
)

// NewHandler returns an HTTP handler that forwards requests to the upstream of
// the route matching the request Host. When transport is nil, a transport
// derived from http.DefaultTransport is used. Compression is disabled.
func NewHandler(r *router.Router, transport http.RoundTripper) http.Handler {
	return NewHandlerWithOptions(r, transport, config.GzipConfig{})
}

// NewHandlerWithOptions returns a proxy handler with gzip and streaming
// settings. A nil transport uses a clone of http.DefaultTransport with no
// overall request timeout (so SSE streams are not cut off).
func NewHandlerWithOptions(r *router.Router, transport http.RoundTripper, gzipCfg config.GzipConfig) http.Handler {
	if transport == nil {
		base := http.DefaultTransport.(*http.Transport).Clone()
		base.ResponseHeaderTimeout = 30 * time.Second
		base.IdleConnTimeout = 90 * time.Second
		transport = base
	}
	return &handler{router: r, transport: transport, gzipEnabled: gzipCfg.Enabled, minBytes: gzipCfg.MinBytes}
}

type handler struct {
	router      *router.Router
	transport   http.RoundTripper
	gzipEnabled bool
	minBytes    int
}

func (h *handler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	route, ok := h.router.Lookup(req.Host)
	if !ok || route == nil {
		writeNotFound(w)
		return
	}
	if route.BasicAuth.Enabled && !authorizeBasic(w, req, route) {
		return
	}

	// Lookup returns the route pointer after releasing the router lock. Copy its
	// fields so later configuration changes cannot race with forwarding.
	snapshot := *route
	proxy := &httputil.ReverseProxy{
		Transport:     h.transport,
		Director:      newDirector(&snapshot),
		ErrorHandler:  errorHandler,
		FlushInterval: -1,
	}

	next := http.Handler(proxy)
	if h.gzipEnabled && shouldConsiderGzip(req) && req.Header.Get("Upgrade") == "" {
		next = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gw := newGzipResponseWriter(w, h.minBytes)
			proxy.ServeHTTP(gw, r)
			if c, ok := gw.(*gzipResponseWriter); ok && c.gz != nil {
				_ = c.gz.Close()
			}
		})
	}
	next.ServeHTTP(w, req)
}

func shouldConsiderGzip(req *http.Request) bool {
	for _, token := range strings.Split(req.Header.Get("Accept-Encoding"), ",") {
		if strings.EqualFold(strings.TrimSpace(token), "gzip") {
			return true
		}
	}
	return false
}
