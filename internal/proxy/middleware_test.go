package proxy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
)

func TestBasicAuthPassAndReject(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	r := route("auth.test", u.Host, "http", false)
	r.BasicAuth = config.BasicAuthConfig{
		Enabled: true, Username: "u", Realm: "r", HA1: config.HashHA1("u", "r", "p"),
	}
	h := NewHandler(newRouter(r), nil)

	t.Run("missing credentials", func(t *testing.T) {
		rec := get(t, h, "auth.test", "http://auth.test/")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if got := rec.Header().Get("WWW-Authenticate"); !strings.Contains(got, `Basic realm="r"`) {
			t.Fatalf("WWW-Authenticate = %q, want Basic realm", got)
		}
	})

	t.Run("valid credentials", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://auth.test/", nil)
		req.Host = "auth.test"
		req.SetBasicAuth("u", "p")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("wrong password", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://auth.test/", nil)
		req.Host = "auth.test"
		req.SetBasicAuth("u", "wrong")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		r2 := route("open.test", u.Host, "http", false)
		h2 := NewHandler(newRouter(r2), nil)
		rec := get(t, h2, "open.test", "http://open.test/")
		if rec.Code != http.StatusOK {
			t.Fatalf("disabled basic auth status = %d, want 200", rec.Code)
		}
	})
}
