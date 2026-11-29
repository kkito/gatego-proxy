package stream

import (
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
)

func TestTCPDemuxRoutesPassthrough(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("backend listen: %v", err)
	}
	defer backend.Close()

	got := make(chan []byte, 1)
	go func() {
		conn, err := backend.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		data, _ := io.ReadAll(conn)
		got <- data
		_, _ = conn.Write([]byte("ECHO"))
	}()

	front, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("front listen: %v", err)
	}
	defer front.Close()
	r := NewRouter()
	r.Replace([]*config.StreamRule{{ID: "s1", Domain: "trojan.test", Protocol: "trojan", Target: backend.Addr().String(), Enabled: true}})
	demux := NewTCPDemux(r.Lookup, nil)
	go func() { _ = demux.Serve(front) }()

	wire := captureClientHello(t, "trojan.test", []string{"h2"}, []byte("PAYLOAD"))
	client, err := net.Dial("tcp", front.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	if _, err := client.Write(wire); err != nil {
		t.Fatalf("write: %v", err)
	}
	if tcp, ok := client.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
	}
	reply := make([]byte, 4)
	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(client, reply); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(reply) != "ECHO" {
		t.Fatalf("reply = %q", reply)
	}
	select {
	case data := <-got:
		if !strings.HasPrefix(string(data), string(wire[:10])) || !strings.HasSuffix(string(data), "PAYLOAD") {
			t.Fatalf("backend got %d bytes, want wire prefix + PAYLOAD", len(data))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("backend received nothing")
	}
}

func TestTCPDemuxSkipsACMEALPN(t *testing.T) {
	front, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("front listen: %v", err)
	}
	defer front.Close()
	r := NewRouter()
	r.Replace([]*config.StreamRule{{ID: "s1", Domain: "site.test", Protocol: "trojan", Target: "127.0.0.1:1", Enabled: true}})
	demux := NewTCPDemux(r.Lookup, nil)
	var called atomic.Bool
	demux.Fallback = func(conn net.Conn) {
		called.Store(true)
		_ = conn.Close()
	}
	go func() { _ = demux.Serve(front) }()

	wire := captureClientHello(t, "site.test", []string{"acme-tls/1"}, nil)
	client, err := net.Dial("tcp", front.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	_, _ = client.Write(wire)
	deadline := time.Now().Add(2 * time.Second)
	for !called.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !called.Load() {
		t.Fatal("fallback was not called for acme-tls/1")
	}
}

func TestRelayTCPHalfClose(t *testing.T) {
	left, leftPeer := net.Pipe()
	right, rightPeer := net.Pipe()
	go func() { _ = RelayTCP(left, right) }()
	if tcp, ok := leftPeer.(interface{ CloseWrite() error }); ok {
		_ = tcp.CloseWrite()
	} else {
		_ = leftPeer.Close()
	}
	buf := make([]byte, 1)
	_ = rightPeer.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := rightPeer.Read(buf); err == nil {
		t.Fatal("expected EOF after half-close")
	}
	_ = left.Close()
	_ = right.Close()
	_ = leftPeer.Close()
	_ = rightPeer.Close()
}
