package proxy

import (
	"bufio"
	"compress/gzip"
	"errors"
	"net"
	"net/http"
	"strings"
)

// gzipResponseWriter compresses responses on the fly when the upstream does
// not already encode them. Hijacked connections (WebSocket upgrades) are
// passed through to the underlying writer untouched.
type gzipResponseWriter struct {
	http.ResponseWriter
	minBytes  int
	gz        *gzip.Writer
	decided   bool
	compress  bool
	status    int
	baseFlush http.Flusher
	baseHijack http.Hijacker
}

func newGzipResponseWriter(w http.ResponseWriter, minBytes int) http.ResponseWriter {
	baseFlush, _ := w.(http.Flusher)
	baseHijack, _ := w.(http.Hijacker)
	return &gzipResponseWriter{
		ResponseWriter: w,
		minBytes:       minBytes,
		baseFlush:      baseFlush,
		baseHijack:     baseHijack,
	}
}

// Hijack passes upgraded connections (WebSocket) straight through.
func (w *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.baseHijack == nil {
		return nil, nil, errors.New("hijacking not supported")
	}
	return w.baseHijack.Hijack()
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	if w.decided {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.status = status
	w.decide()
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponseWriter) decide() {
	w.decided = true
	if w.status >= 100 && w.status < 200 || w.status == http.StatusNoContent || w.status == http.StatusNotModified {
		return
	}
	h := w.ResponseWriter.Header()
	if h.Get("Content-Encoding") != "" {
		return
	}
	if !compressibleType(h.Get("Content-Type")) {
		return
	}
	cl := h.Get("Content-Length")
	if w.minBytes > 0 && cl != "" {
		var n int
		if _, err := fmtSscan(cl, &n); err == nil && n < w.minBytes {
			return
		}
	}
	h.Set("Content-Encoding", "gzip")
	h.Set("Vary", "Accept-Encoding")
	h.Del("Content-Length")
	w.gz = gzip.NewWriter(w.ResponseWriter)
	w.compress = true
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if !w.decided {
		if w.status == 0 {
			w.status = http.StatusOK
		}
		w.decide()
	}
	if !w.compress {
		return w.ResponseWriter.Write(p)
	}
	return w.gz.Write(p)
}

func (w *gzipResponseWriter) Flush() {
	if w.compress && w.gz != nil {
		_ = w.gz.Flush()
	}
	if w.baseFlush != nil {
		w.baseFlush.Flush()
	}
}

// Hijack is deliberately not implemented on the gzip wrapper, so
// httputil.ReverseProxy detects a non-Hijacker and skips upgrade handling for
// compressed responses. 101 responses never reach this wrapper's Write in
// practice; WriteHeader short-circuits them above.

func compressibleType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	for _, prefix := range []string{"text/", "application/json", "application/javascript", "application/xml", "application/x-javascript"} {
		if strings.HasPrefix(ct, prefix) {
			return true
		}
	}
	return false
}

// fmtSscan parses a decimal Content-Length without pulling in fmt's heavier
// formatting paths.
func fmtSscan(s string, out *int) (int, error) {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errInvalidLength
		}
		n = n*10 + int(s[i]-'0')
	}
	*out = n
	return 1, nil
}

type lengthError string

func (e lengthError) Error() string { return string(e) }

const errInvalidLength = lengthError("invalid content length")
