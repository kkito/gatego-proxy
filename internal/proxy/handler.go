// Package proxy forwards matched requests to their configured upstream.
package proxy

import (
	"net/http"
	"net/http/httputil"

	"github.com/kkito/gatego-proxy/internal/router"
)

// NewHandler returns an HTTP handler that forwards requests to the upstream of
// the route matching the request Host. When transport is nil,
// http.DefaultTransport is used.
func NewHandler(r *router.Router, transport http.RoundTripper) http.Handler {
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &handler{router: r, transport: transport}
}

type handler struct {
	router    *router.Router
	transport http.RoundTripper
}

func (h *handler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	route, ok := h.router.Lookup(req.Host)
	if !ok || route == nil {
		writeNotFound(w)
		return
	}

	// Lookup returns the route pointer after releasing the router lock. Copy its
	// fields so later configuration changes cannot race with forwarding.
	snapshot := *route
	proxy := &httputil.ReverseProxy{
		Transport:    h.transport,
		Director:     newDirector(&snapshot),
		ErrorHandler: errorHandler,
	}
	proxy.ServeHTTP(w, req)
}
