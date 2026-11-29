package proxy

import (
	"encoding/json"
	"net/http"

	"github.com/kkito/gatego-proxy/internal/config"
)

// newDirector returns a Director that rewrites each outbound request to the
// route's upstream scheme and target. It never holds router locks.
func newDirector(route *config.Route) func(*http.Request) {
	return func(out *http.Request) {
		// Preserve the original client Host for upstream apps that build
		// absolute URLs. ReverseProxy only rewrites out.Host below; the
		// incoming Request.Host is still available here in the Director.
		if original := out.Host; original != "" {
			out.Header.Set("X-Forwarded-Host", original)
		}
		out.URL.Scheme = route.Scheme
		out.URL.Host = route.Target
		if route.HostHeader != "" {
			out.Host = route.HostHeader
			return
		}
		if route.PreserveHost {
			return
		}
		out.Host = route.Target
	}
}

func errorHandler(w http.ResponseWriter, _ *http.Request, err error) {
	writeJSONError(w, http.StatusBadGateway, "BAD_GATEWAY", "bad gateway")
}

func writeNotFound(w http.ResponseWriter) {
	writeJSONError(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "route not found")
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorResponse{
		OK:    false,
		Error: errorDetail{Code: code, Message: message},
	})
}

type errorResponse struct {
	OK    bool        `json:"ok"`
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
