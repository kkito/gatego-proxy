package stream

import (
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
)

const udpSessionIdle = 30 * time.Second

// UDPDemux relays QUIC SNI-matched datagrams to hy2 backends.
type UDPDemux struct {
	lookup   func(string) (*config.StreamRule, bool)
	mu       sync.Mutex
	sessions map[string]*udpSession
	closed   bool
	stop     chan struct{}
	once     sync.Once
}

type udpSession struct {
	backend  *net.UDPConn
	client   *net.UDPAddr
	lastSeen time.Time
}

// NewUDPDemux returns a demux using lookup for rule resolution.
func NewUDPDemux(lookup func(string) (*config.StreamRule, bool)) *UDPDemux {
	return &UDPDemux{
		lookup:   lookup,
		sessions: make(map[string]*udpSession),
		stop:     make(chan struct{}),
	}
}

// Serve reads datagrams until Close is called or the socket fails.
func (d *UDPDemux) Serve(pc *net.UDPConn) error {
	go d.expireLoop()
	buf := make([]byte, 64<<10)
	for {
		n, client, err := pc.ReadFromUDP(buf)
		if err != nil {
			return err
		}
		info, err := ParseQUICClientHello(buf[:n])
		if err != nil {
			continue
		}
		rule, ok := d.lookup(info.SNI)
		if !ok || rule.Protocol != "hy2" {
			continue
		}
		d.forward(pc, client, rule, buf[:n])
	}
}

func (d *UDPDemux) forward(pc *net.UDPConn, client *net.UDPAddr, rule *config.StreamRule, packet []byte) {
	key := client.String() + "|" + rule.ID
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	session := d.sessions[key]
	if session == nil {
		addr, err := net.ResolveUDPAddr("udp", rule.Target)
		if err != nil {
			d.mu.Unlock()
			slog.Warn("stream: resolve hy2 backend failed", "error", err)
			return
		}
		backend, err := net.DialUDP("udp", nil, addr)
		if err != nil {
			d.mu.Unlock()
			slog.Warn("stream: dial hy2 backend failed", "error", err)
			return
		}
		session = &udpSession{backend: backend, client: client, lastSeen: time.Now()}
		d.sessions[key] = session
		go d.relayBack(pc, key, session)
	}
	session.lastSeen = time.Now()
	d.mu.Unlock()
	if _, err := session.backend.Write(packet); err != nil {
		slog.Warn("stream: write hy2 backend failed", "error", err)
	}
}

func (d *UDPDemux) relayBack(pc *net.UDPConn, key string, session *udpSession) {
	buf := make([]byte, 64<<10)
	for {
		n, err := session.backend.Read(buf)
		if err != nil {
			return
		}
		_, _ = pc.WriteToUDP(buf[:n], session.client)
		d.mu.Lock()
		session.lastSeen = time.Now()
		d.mu.Unlock()
	}
}

func (d *UDPDemux) expireLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-d.stop:
			return
		case <-ticker.C:
			d.mu.Lock()
			for key, session := range d.sessions {
				if time.Since(session.lastSeen) > udpSessionIdle {
					_ = session.backend.Close()
					delete(d.sessions, key)
				}
			}
			d.mu.Unlock()
		}
	}
}

// Close stops the expiry loop and closes all backend sockets.
func (d *UDPDemux) Close() error {
	d.once.Do(func() {
		close(d.stop)
		d.mu.Lock()
		d.closed = true
		for key, session := range d.sessions {
			_ = session.backend.Close()
			delete(d.sessions, key)
		}
		d.mu.Unlock()
	})
	return nil
}
