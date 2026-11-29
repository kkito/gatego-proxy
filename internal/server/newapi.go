package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
)

// extendedAPIHandler adds settings/certificates/auth endpoints to the route
// API while preserving the shared envelope and 404/405 JSON translation.
func (s *Server) extendedAPIHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/routes", s.handleListRoutes)
	mux.HandleFunc("POST /api/routes", s.handleCreateRoute)
	mux.HandleFunc("GET /api/routes/{id}", s.handleGetRoute)
	mux.HandleFunc("PUT /api/routes/{id}", s.handleUpdateRoute)
	mux.HandleFunc("DELETE /api/routes/{id}", s.handleDeleteRoute)
	mux.HandleFunc("POST /api/routes/{id}/enable", s.handleEnableRoute)
	mux.HandleFunc("POST /api/routes/{id}/disable", s.handleDisableRoute)
	mux.HandleFunc("GET /api/streams", s.handleListStreams)
	mux.HandleFunc("POST /api/streams", s.handleCreateStream)
	mux.HandleFunc("GET /api/streams/{id}", s.handleGetStream)
	mux.HandleFunc("PUT /api/streams/{id}", s.handleUpdateStream)
	mux.HandleFunc("DELETE /api/streams/{id}", s.handleDeleteStream)
	mux.HandleFunc("POST /api/streams/{id}/enable", s.handleEnableStream)
	mux.HandleFunc("POST /api/streams/{id}/disable", s.handleDisableStream)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	mux.HandleFunc("GET /api/certificates", s.handleListCertificates)
	mux.HandleFunc("POST /api/certificates", s.handleCreateCertificate)
	mux.HandleFunc("GET /api/certificates/{id}", s.handleGetCertificate)
	mux.HandleFunc("PUT /api/certificates/{id}", s.handleUpdateCertificate)
	mux.HandleFunc("DELETE /api/certificates/{id}", s.handleDeleteCertificate)
	mux.HandleFunc("POST /api/certificates/{id}/renew", s.handleRenewCertificate)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bw := &bufferedWriter{header: w.Header()}
		mux.ServeHTTP(bw, r)
		if bw.status >= 400 && !strings.Contains(bw.header.Get("Content-Type"), "application/json") {
			code := "NOT_FOUND"
			if bw.status == http.StatusMethodNotAllowed {
				code = "METHOD_NOT_ALLOWED"
			}
			writeAPIError(w, bw.status, code, http.StatusText(bw.status))
			return
		}
		w.WriteHeader(bw.status)
		_, _ = w.Write(bw.body.Bytes())
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, s.cfg.GetConfig())
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var input map[string]json.RawMessage
	if !decodeBody(w, r, &input) {
		return
	}
	var authInput struct {
		Enabled  bool   `json:"enabled"`
		Username string `json:"username"`
		Password string `json:"password"`
		Realm    string `json:"realm"`
	}
	if raw, ok := input["auth"]; ok {
		if err := json.Unmarshal(raw, &authInput); err != nil {
			writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
	}
	var updated *config.Config
	if !s.mutate(w, func(c *config.Config) error {
		for key, raw := range input {
			switch key {
			case "auth":
				c.Auth.Enabled = authInput.Enabled
				c.Auth.Username = authInput.Username
				c.Auth.Realm = authInput.Realm
				if authInput.Password != "" {
					c.Auth.HA1 = config.HashHA1(authInput.Username, authInput.Realm, authInput.Password)
				}
			case "listen":
				_ = json.Unmarshal(raw, &c.Listen)
			case "tlsListen":
				_ = json.Unmarshal(raw, &c.TLSListen)
			case "admin":
				_ = json.Unmarshal(raw, &c.Admin)
			case "acme":
				_ = json.Unmarshal(raw, &c.ACME)
			case "gzip":
				_ = json.Unmarshal(raw, &c.Gzip)
			}
		}
		updated = c
		return nil
	}) {
		return
	}
	// Return a DTO without password fields; config structs never contain one,
	// but an explicit sanitized copy keeps the contract obvious.
	writeOK(w, struct {
		Listen    string             `json:"listen"`
		TLSListen string             `json:"tlsListen"`
		Admin     config.AdminConfig `json:"admin"`
		Auth      config.AuthConfig  `json:"auth"`
		ACME      config.ACMEConfig  `json:"acme"`
		Gzip      config.GzipConfig  `json:"gzip"`
	}{updated.Listen, updated.TLSListen, updated.Admin, updated.Auth, updated.ACME, updated.Gzip})
}

func (s *Server) handleListCertificates(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, s.cfg.GetConfig().Certificates)
}

func (s *Server) handleGetCertificate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, c := range s.cfg.GetConfig().Certificates {
		if c.ID == id {
			writeOK(w, c)
			return
		}
	}
	writeAPIError(w, http.StatusNotFound, "CERTIFICATE_NOT_FOUND", "certificate not found")
}

type certificateInput struct {
	Name      string   `json:"name"`
	Domains   []string `json:"domains"`
	Provider  string   `json:"provider"`
	Email     string   `json:"email"`
	CertPath  string   `json:"certPath"`
	KeyPath   string   `json:"keyPath"`
	CertPEM   string   `json:"certPEM"`
	KeyPEM    string   `json:"keyPEM"`
}

func (s *Server) handleCreateCertificate(w http.ResponseWriter, r *http.Request) {
	var input certificateInput
	if !decodeBody(w, r, &input) {
		return
	}
	id, err := newID()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "ID_ERROR", err.Error())
		return
	}
	now := time.Now().Unix()
	created := &config.Certificate{
		ID: id, Name: input.Name, Domains: input.Domains, Provider: input.Provider,
		CertPath: input.CertPath, KeyPath: input.KeyPath,
		Status: "pending", CreatedAt: now, UpdatedAt: now,
	}
	if input.Provider == "letsencrypt" && input.Email != "" {
		if !s.mutate(w, func(c *config.Config) error {
			c.ACME.Email = input.Email
			return nil
		}) {
			return
		}
	}
	if !s.mutate(w, func(c *config.Config) error {
		c.Certificates = append(c.Certificates, created)
		return nil
	}) {
		return
	}
	if s.cm != nil {
		// The certificate stays in config even if issuance fails; the UI
		// shows the recorded status and lastError, and offers retry.
		_ = s.cm.Renew(r.Context(), created.ID)
		s.persistCertificateMetadata(created.ID)
	}
	writeOK(w, s.findCertificate(created.ID))
}

func (s *Server) findCertificate(id string) *config.Certificate {
	for _, c := range s.cfg.GetConfig().Certificates {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (s *Server) handleUpdateCertificate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var input certificateInput
	if !decodeBody(w, r, &input) {
		return
	}
	var updated *config.Certificate
	if !s.mutate(w, func(c *config.Config) error {
		for _, existing := range c.Certificates {
			if existing.ID == id {
				existing.Name = input.Name
				existing.Domains = input.Domains
				existing.Provider = input.Provider
				existing.CertPath = input.CertPath
				existing.KeyPath = input.KeyPath
				existing.UpdatedAt = time.Now().Unix()
				updated = existing
				return nil
			}
		}
		return errCertificateNotFound
	}) {
		return
	}
	writeOK(w, updated)
}

var errCertificateNotFound = errNotFound("certificate not found")

type errNotFound string

func (e errNotFound) Error() string { return string(e) }

func (s *Server) handleDeleteCertificate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var deleted config.Certificate
	if !s.mutate(w, func(c *config.Config) error {
		for i, existing := range c.Certificates {
			if existing.ID == id {
				deleted = *existing
				c.Certificates = append(c.Certificates[:i], c.Certificates[i+1:]...)
				return nil
			}
		}
		return errCertificateNotFound
	}) {
		return
	}
	writeOK(w, deleted)
}

func (s *Server) handleRenewCertificate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c := s.findCertificate(id)
	if c == nil {
		writeAPIError(w, http.StatusNotFound, "CERTIFICATE_NOT_FOUND", "certificate not found")
		return
	}
	if last, ok := s.renewedAt.Load(id); ok && time.Since(last.(time.Time)) < 5*time.Minute {
		writeAPIError(w, http.StatusTooManyRequests, "RENEW_THROTTLED", "renew requested too recently")
		return
	}
	s.renewedAt.Store(id, time.Now())
	if s.cm == nil {
		writeAPIError(w, http.StatusBadRequest, "ACME_DISABLED", "certificate manager is unavailable")
		return
	}
	_ = s.cm.Renew(r.Context(), id)
	s.persistCertificateMetadata(id)
	writeOK(w, s.findCertificate(id))
}

func (s *Server) persistCertificateMetadata(id string) {
	live := s.cfg.Live()
	var snapshot *config.Certificate
	for _, c := range live.Certificates {
		if c != nil && c.ID == id {
			copied := *c
			copied.Domains = append([]string(nil), c.Domains...)
			snapshot = &copied
			break
		}
	}
	if snapshot == nil {
		return
	}
	_ = s.cfg.Mutate(func(c *config.Config) error {
		for _, existing := range c.Certificates {
			if existing.ID == id {
				existing.Status = snapshot.Status
				existing.LastError = snapshot.LastError
				existing.NotBefore = snapshot.NotBefore
				existing.NotAfter = snapshot.NotAfter
				existing.RenewAt = snapshot.RenewAt
				existing.UpdatedAt = snapshot.UpdatedAt
				return nil
			}
		}
		return errCertificateNotFound
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.GetConfig()
	writeOK(w, map[string]bool{
		"enabled":       cfg.Auth.Enabled,
		"authenticated": !cfg.Auth.Enabled || r.Header.Get("Authorization") != "",
	})
}

