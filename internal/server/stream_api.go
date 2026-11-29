package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
)

var errStreamNotFound = errors.New("stream not found")

type streamInput struct {
	Name     string `json:"name"`
	Domain   string `json:"domain"`
	Protocol string `json:"protocol"`
	Target   string `json:"target"`
	Enabled  bool   `json:"enabled"`
}

func (s *Server) handleListStreams(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, s.cfg.GetConfig().StreamRules)
}

func (s *Server) handleGetStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, rule := range s.cfg.GetConfig().StreamRules {
		if rule.ID == id {
			writeOK(w, rule)
			return
		}
	}
	writeAPIError(w, http.StatusNotFound, "STREAM_NOT_FOUND", "stream not found")
}

func (s *Server) handleCreateStream(w http.ResponseWriter, r *http.Request) {
	var input streamInput
	if !decodeBody(w, r, &input) {
		return
	}
	now := time.Now().Unix()
	created := &config.StreamRule{
		Name: input.Name, Domain: input.Domain, Protocol: input.Protocol,
		Target: input.Target, Enabled: input.Enabled, CreatedAt: now, UpdatedAt: now,
	}
	if !s.mutateStream(w, func(cfg *config.Config) error {
		id, err := newID()
		if err != nil {
			return err
		}
		created.ID = id
		cfg.StreamRules = append(cfg.StreamRules, created)
		return nil
	}) {
		return
	}
	writeOK(w, created)
}

func (s *Server) handleUpdateStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var input streamInput
	if !decodeBody(w, r, &input) {
		return
	}
	var updated *config.StreamRule
	if !s.mutateStream(w, func(cfg *config.Config) error {
		for _, existing := range cfg.StreamRules {
			if existing.ID == id {
				existing.Name = input.Name
				existing.Domain = input.Domain
				existing.Protocol = input.Protocol
				existing.Target = input.Target
				existing.Enabled = input.Enabled
				existing.UpdatedAt = time.Now().Unix()
				updated = existing
				return nil
			}
		}
		return errStreamNotFound
	}) {
		return
	}
	writeOK(w, updated)
}

func (s *Server) handleDeleteStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var deleted config.StreamRule
	if !s.mutateStream(w, func(cfg *config.Config) error {
		for i, existing := range cfg.StreamRules {
			if existing.ID == id {
				deleted = *existing
				cfg.StreamRules = append(cfg.StreamRules[:i], cfg.StreamRules[i+1:]...)
				return nil
			}
		}
		return errStreamNotFound
	}) {
		return
	}
	writeOK(w, deleted)
}

func (s *Server) handleEnableStream(w http.ResponseWriter, r *http.Request) {
	s.setStreamEnabled(w, r.PathValue("id"), true)
}

func (s *Server) handleDisableStream(w http.ResponseWriter, r *http.Request) {
	s.setStreamEnabled(w, r.PathValue("id"), false)
}

func (s *Server) setStreamEnabled(w http.ResponseWriter, id string, enabled bool) {
	var updated config.StreamRule
	if !s.mutateStream(w, func(cfg *config.Config) error {
		for _, existing := range cfg.StreamRules {
			if existing.ID == id {
				existing.Enabled = enabled
				existing.UpdatedAt = time.Now().Unix()
				updated = *existing
				return nil
			}
		}
		return errStreamNotFound
	}) {
		return
	}
	writeOK(w, updated)
}

func (s *Server) mutateStream(w http.ResponseWriter, fn func(*config.Config) error) bool {
	err := s.cfg.Mutate(fn)
	if err == nil {
		cfg := s.cfg.GetConfig()
		s.r.Replace(cfg.Routes)
		if s.sr != nil {
			s.sr.Replace(cfg.StreamRules)
		}
		return true
	}
	switch {
	case errors.Is(err, errStreamNotFound):
		writeAPIError(w, http.StatusNotFound, "STREAM_NOT_FOUND", err.Error())
	case isDuplicateDomain(err) || strings.Contains(err.Error(), "conflicts with routes or certificates"):
		writeAPIError(w, http.StatusBadRequest, "DUPLICATE_DOMAIN", err.Error())
	default:
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
	}
	return false
}
