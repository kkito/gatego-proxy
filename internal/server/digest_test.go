package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
)

var digestOnce sync.Once

func digestAuthFor(cfg *config.AuthConfig) http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return digestAuth(func() *config.AuthConfig { return cfg })(h)
}

func parseChallenge(t *testing.T, header string) map[string]string {
	t.Helper()
	if !strings.HasPrefix(header, "Digest ") {
		t.Fatalf("challenge = %q, want Digest prefix", header)
	}
	out := map[string]string{}
	for _, part := range strings.Split(header[len("Digest "):], ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		out[kv[0]] = strings.Trim(kv[1], `"`)
	}
	return out
}

func digestResponse(t *testing.T, cfg *config.AuthConfig, challenge map[string]string, method, uri, nc, cnonce string) string {
	t.Helper()
	ha2 := md5hex(method + ":" + uri)
	return md5hex(cfg.HA1 + ":" + challenge["nonce"] + ":" + nc + ":" + cnonce + ":" + challenge["qop"] + ":" + ha2)
}

func TestDigestDisabledPassesThrough(t *testing.T) {
	h := digestAuthFor(&config.AuthConfig{Enabled: false})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/routes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("WWW-Authenticate") != "" {
		t.Fatal("disabled digest still challenged")
	}
}

func TestDigestChallengeAndValidCredentials(t *testing.T) {
	cfg := &config.AuthConfig{Enabled: true, Username: "u", Realm: "r", HA1: config.HashHA1("u", "r", "p")}
	h := digestAuthFor(cfg)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/routes", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	ch := parseChallenge(t, rec.Header().Get("WWW-Authenticate"))
	if ch["realm"] != "r" || ch["qop"] != "auth" || ch["algorithm"] != "MD5" || ch["nonce"] == "" || ch["opaque"] == "" {
		t.Fatalf("challenge = %+v, want realm/qop/algorithm/nonce/opaque", ch)
	}

	uri := "/api/routes"
	nc, cnonce := "00000001", "abc123"
	resp := digestResponse(t, cfg, ch, http.MethodGet, uri, nc, cnonce)
	auth := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s", qop=%s, nc=%s, cnonce="%s", opaque="%s"`,
		cfg.Username, ch["realm"], ch["nonce"], uri, resp, ch["qop"], nc, cnonce, ch["opaque"])
	req := httptest.NewRequest(http.MethodGet, uri, nil)
	req.Header.Set("Authorization", auth)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("valid digest status = %d, want 200; body=%s", rec2.Code, rec2.Body.String())
	}

	badReq := httptest.NewRequest(http.MethodGet, uri, nil)
	badReq.Header.Set("Authorization", strings.Replace(auth, `response="`+resp+`"`, `response="deadbeef"`, 1))
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, badReq)
	if rec3.Code != http.StatusUnauthorized {
		t.Fatalf("bad digest status = %d, want 401", rec3.Code)
	}
}

func TestDigestRejectsReplayedNonce(t *testing.T) {
	cfg := &config.AuthConfig{Enabled: true, Username: "u", Realm: "r", HA1: config.HashHA1("u", "r", "p")}
	h := digestAuthFor(cfg)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	ch := parseChallenge(t, rec.Header().Get("WWW-Authenticate"))
	uri, nc, cnonce := "/", "00000001", "c"
	resp := digestResponse(t, cfg, ch, http.MethodGet, uri, nc, cnonce)
	auth := fmt.Sprintf(`Digest username="u", realm="r", nonce="%s", uri="%s", response="%s", qop=auth, nc=%s, cnonce="%s", opaque="%s"`,
		ch["nonce"], uri, resp, nc, cnonce, ch["opaque"])
	for i, want := range []int{http.StatusOK, http.StatusUnauthorized} {
		req := httptest.NewRequest(http.MethodGet, uri, nil)
		req.Header.Set("Authorization", auth)
		got := httptest.NewRecorder()
		h.ServeHTTP(got, req)
		if got.Code != want {
			t.Fatalf("request %d status = %d, want %d", i+1, got.Code, want)
		}
	}
}
