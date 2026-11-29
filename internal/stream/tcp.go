package stream

import (
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
)

// TCPDemux dispatches accepted connections to raw stream backends by SNI.
// Connections that do not match a rule are passed to Fallback.
type TCPDemux struct {
	lookup   func(string) (*config.StreamRule, bool)
	dialer   *net.Dialer
	Fallback func(net.Conn)
}

// NewTCPDemux returns a demux using lookup for rule resolution. A nil dialer
// uses a 5-second connect timeout.
func NewTCPDemux(lookup func(string) (*config.StreamRule, bool), dialer *net.Dialer) *TCPDemux {
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 5 * time.Second}
	}
	return &TCPDemux{lookup: lookup, dialer: dialer}
}

// Serve accepts connections until the listener is closed.
func (d *TCPDemux) Serve(listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go d.handle(conn)
	}
}

func (d *TCPDemux) handle(conn net.Conn) {
	info, buffered, err := SniffClientHello(conn)
	if err != nil {
		slog.Debug("stream: ClientHello sniff failed", "error", err)
		if buffered == nil {
			buffered = conn
		}
		if d.Fallback != nil {
			d.Fallback(buffered)
		} else {
			_ = conn.Close()
		}
		return
	}
	rule, ok := d.lookup(info.SNI)
	if ok && !hasALPN(info.ALPN, "acme-tls/1") {
		backend, err := d.dialer.Dial("tcp", rule.Target)
		if err != nil {
			slog.Warn("stream: dial backend failed", "domain", info.SNI, "error", err)
			_ = conn.Close()
			return
		}
		_ = RelayTCP(backend, buffered)
		_ = backend.Close()
		_ = conn.Close()
		return
	}
	if d.Fallback != nil {
		d.Fallback(buffered)
		return
	}
	_ = conn.Close()
}

func hasALPN(protos []string, want string) bool {
	for _, proto := range protos {
		if proto == want {
			return true
		}
	}
	return false
}

// RelayTCP copies bytes in both directions until both directions finish,
// sending a half-close where the connection type supports it.
func RelayTCP(dst, src net.Conn) error {
	var wg sync.WaitGroup
	var firstErr error
	var mu sync.Mutex
	relay := func(to, from net.Conn) {
		defer wg.Done()
		_, err := io.Copy(to, from)
		if err != nil && !errors.Is(err, net.ErrClosed) {
			mu.Lock()
			if firstErr == nil {
				firstErr = err
			}
			mu.Unlock()
		}
		if c, ok := to.(interface{ CloseWrite() error }); ok {
			_ = c.CloseWrite()
		} else {
			_ = to.Close()
		}
	}
	wg.Add(2)
	go relay(dst, src)
	go relay(src, dst)
	wg.Wait()
	return firstErr
}

// ServeOneConn serves a single prepaid connection through srv. When srv has a
// TLSConfig, the TLS handshake is layered on top of conn.
func ServeOneConn(srv *http.Server, conn net.Conn) error {
	if srv.Handler == nil {
		srv.Handler = http.DefaultServeMux
	}
	addr := conn.LocalAddr()
	if srv.TLSConfig != nil {
		conn = tls.Server(conn, srv.TLSConfig)
	}
	one := &oneConnListener{ch: make(chan net.Conn, 1), addr: addr}
	conn = &closingConn{Conn: conn, listener: one}
	one.ch <- conn
	err := srv.Serve(one)
	if errors.Is(err, errOneConnClosed) {
		return nil
	}
	return err
}

var errOneConnClosed = errors.New("oneConnListener closed")

type oneConnListener struct {
	ch   chan net.Conn
	addr net.Addr
	once sync.Once
}

func (l *oneConnListener) Accept() (net.Conn, error) {
	conn, ok := <-l.ch
	if !ok {
		return nil, errOneConnClosed
	}
	return conn, nil
}

func (l *oneConnListener) Close() error {
	l.once.Do(func() { close(l.ch) })
	return nil
}

func (l *oneConnListener) Addr() net.Addr { return l.addr }

type closingConn struct {
	net.Conn
	listener *oneConnListener
	closed   bool
}

func (c *closingConn) Close() error {
	err := c.Conn.Close()
	if !c.closed {
		c.closed = true
		_ = c.listener.Close()
	}
	return err
}
