package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
)

const maxBodyBytes = 1 << 20

// Envelope is the standard JSON response wrapper for the admin API.
type Envelope struct {
	OK    bool      `json:"ok"`
	Data  any       `json:"data,omitempty"`
	Error *APIError `json:"error,omitempty"`
}

// APIError describes a failed API request.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (s *Server) routesHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/routes", s.handleListRoutes)
	mux.HandleFunc("POST /api/routes", s.handleCreateRoute)
	mux.HandleFunc("GET /api/routes/{id}", s.handleGetRoute)
	mux.HandleFunc("PUT /api/routes/{id}", s.handleUpdateRoute)
	mux.HandleFunc("DELETE /api/routes/{id}", s.handleDeleteRoute)
	mux.HandleFunc("POST /api/routes/{id}/enable", s.handleEnableRoute)
	mux.HandleFunc("POST /api/routes/{id}/disable", s.handleDisableRoute)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		if rec.Code >= 400 && !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
			code := "NOT_FOUND"
			if rec.Code == http.StatusMethodNotAllowed {
				code = "METHOD_NOT_ALLOWED"
			}
			writeAPIError(w, rec.Code, code, http.StatusText(rec.Code))
			return
		}
		for key, values := range rec.Header() {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	})
}

func writeJSON(w http.ResponseWriter, status int, env Envelope) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}

func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, Envelope{OK: true, Data: data})
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, Envelope{OK: false, Error: &APIError{Code: code, Message: message}})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, nil)
}

func (s *Server) handleListRoutes(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, s.cfg.GetConfig().Routes)
}

func (s *Server) handleCreateRoute(w http.ResponseWriter, r *http.Request) {
	var route config.Route
	if !decodeBody(w, r, &route) {
		return
	}
	route.ID = ""
	now := time.Now().Unix()
	route.CreatedAt, route.UpdatedAt = now, now

	var created config.Route
	if !s.mutate(w, func(cfg *config.Config) error {
		id, err := newID()
		if err != nil {
			return err
		}
		route.ID = id
		cfg.Routes = append(cfg.Routes, &route)
		created = route
		return nil
	}) {
		return
	}
	writeOK(w, created)
}

func (s *Server) handleGetRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, route := range s.cfg.GetConfig().Routes {
		if route.ID == id {
			writeOK(w, route)
			return
		}
	}
	writeAPIError(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "route not found")
}

func (s *Server) handleUpdateRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var route config.Route
	if !decodeBody(w, r, &route) {
		return
	}
	route.ID = id

	var updated config.Route
	if !s.mutate(w, func(cfg *config.Config) error {
		for i, existing := range cfg.Routes {
			if existing.ID == id {
				route.CreatedAt = existing.CreatedAt
				route.UpdatedAt = time.Now().Unix()
				cfg.Routes[i] = &route
				updated = route
				return nil
			}
		}
		return errRouteNotFound
	}) {
		return
	}
	writeOK(w, updated)
}

func (s *Server) handleDeleteRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var deleted config.Route
	if !s.mutate(w, func(cfg *config.Config) error {
		for i, route := range cfg.Routes {
			if route.ID == id {
				deleted = *route
				cfg.Routes = append(cfg.Routes[:i], cfg.Routes[i+1:]...)
				return nil
			}
		}
		return errRouteNotFound
	}) {
		return
	}
	writeOK(w, deleted)
}

func (s *Server) handleEnableRoute(w http.ResponseWriter, r *http.Request) {
	s.setEnabled(w, r.PathValue("id"), true)
}

func (s *Server) handleDisableRoute(w http.ResponseWriter, r *http.Request) {
	s.setEnabled(w, r.PathValue("id"), false)
}

func (s *Server) setEnabled(w http.ResponseWriter, id string, enabled bool) {
	var updated config.Route
	if !s.mutate(w, func(cfg *config.Config) error {
		for _, route := range cfg.Routes {
			if route.ID == id {
				route.Enabled = enabled
				route.UpdatedAt = time.Now().Unix()
				updated = *route
				return nil
			}
		}
		return errRouteNotFound
	}) {
		return
	}
	writeOK(w, updated)
}

var errRouteNotFound = errors.New("route not found")

// mutate applies fn through the serialized ConfigManager, then refreshes the
// router. The refresh is idempotent and guarantees immediate visibility even
// when the manager has no onChange callback.
func (s *Server) mutate(w http.ResponseWriter, fn func(*config.Config) error) bool {
	err := s.cfg.Mutate(fn)
	if err == nil {
		cfg := s.cfg.GetConfig()
		s.r.Replace(cfg.Routes)
		return true
	}
	switch {
	case errors.Is(err, errRouteNotFound):
		writeAPIError(w, http.StatusNotFound, "ROUTE_NOT_FOUND", err.Error())
	case isDuplicateDomain(err):
		writeAPIError(w, http.StatusBadRequest, "DUPLICATE_DOMAIN", err.Error())
	default:
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
	}
	return false
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.ContentLength > maxBodyBytes {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body exceeds 1MB")
		return false
	}
	limited := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer limited.Close()
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			writeAPIError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body exceeds 1MB")
		case errors.Is(err, io.EOF):
			writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", "request body is empty")
		default:
			writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		}
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", "multiple JSON values in request body")
		return false
	}
	return true
}

func isDuplicateDomain(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "duplicate domain")
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate route id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
