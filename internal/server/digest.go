package server

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/kkito/gatego-proxy/internal/config"
)

// digestState holds the process-lifetime nonce and per-nonce counters used to
// reject replayed requests.
type digestState struct {
	nonce  string
	opaque string
	mu     sync.Mutex
	counts map[string]int
}

func newDigestState() *digestState {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return &digestState{
		nonce:  hex.EncodeToString(b[:]),
		opaque: hex.EncodeToString(b[8:]),
		counts: make(map[string]int),
	}
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// digestAuth wraps next with HTTP Digest authentication when cfg().Enabled.
func digestAuth(cfg func() *config.AuthConfig) func(http.Handler) http.Handler {
	state := newDigestState()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := cfg()
			if auth == nil || !auth.Enabled {
				next.ServeHTTP(w, r)
				return
			}
			if validDigest(r, auth, state) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(
				`Digest realm="%s", nonce="%s", qop="auth", algorithm=MD5, opaque="%s"`,
				auth.Realm, state.nonce, state.opaque))
			writeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		})
	}
}

func validDigest(r *http.Request, cfg *config.AuthConfig, state *digestState) bool {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Digest ") {
		return false
	}
	fields := parseDigestHeader(header[len("Digest "):])
	if fields["username"] != cfg.Username || fields["realm"] != cfg.Realm ||
		fields["nonce"] != state.nonce || fields["opaque"] != state.opaque ||
		fields["qop"] != "auth" || fields["uri"] == "" {
		return false
	}
	nc, err := strconv.ParseInt(fields["nc"], 16, 64)
	if err != nil || nc < 1 {
		return false
	}
	state.mu.Lock()
	last := state.counts[fields["nonce"]]
	if nc <= int64(last) {
		state.mu.Unlock()
		return false
	}
	state.counts[fields["nonce"]] = int(nc)
	state.mu.Unlock()

	ha2 := md5hex(r.Method + ":" + fields["uri"])
	want := md5hex(cfg.HA1 + ":" + fields["nonce"] + ":" + fields["nc"] + ":" + fields["cnonce"] + ":auth:" + ha2)
	return want == fields["response"]
}

func parseDigestHeader(raw string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.Split(raw, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		out[strings.TrimSpace(kv[0])] = strings.Trim(kv[1], `"`)
	}
	return out
}
