package stream

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
)

func udpTestDemux(t *testing.T, domain string) (*UDPDemux, *net.UDPConn, <-chan []byte) {
	t.Helper()
	backend, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan []byte, 4)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := backend.ReadFromUDP(buf)
			if err != nil {
				return
			}
			packet := append([]byte(nil), buf[:n]...)
			got <- packet
			_, _ = backend.WriteToUDP([]byte("UDP-ECHO"), addr)
		}
	}()
	r := NewRouter()
	r.Replace([]*config.StreamRule{{ID: "s1", Domain: domain, Protocol: "hy2", Target: backend.LocalAddr().String(), Enabled: true}})
	d := NewUDPDemux(r.Lookup)
	front, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = d.Serve(front) }()
	t.Cleanup(func() { _ = d.Close(); _ = front.Close(); _ = backend.Close() })
	return d, front, got
}

func TestUDPDemuxForwardsHY2Datagram(t *testing.T) {
	_, front, got := udpTestDemux(t, "hy2.test")
	packet := buildQUICInitial(t, "hy2.test", []byte{0, 0, 0, 1})
	client, err := net.DialUDP("udp", nil, front.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Write(packet); err != nil {
		t.Fatal(err)
	}
	select {
	case data := <-got:
		if !bytes.Equal(data, packet) {
			t.Fatalf("backend got %d bytes, want %d", len(data), len(packet))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backend received nothing")
	}
	reply := make([]byte, 64)
	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := client.Read(reply)
	if err != nil || string(reply[:n]) != "UDP-ECHO" {
		t.Fatalf("reply = %q, err = %v", reply[:n], err)
	}
}

func TestUDPDemuxDropsUnknownSNI(t *testing.T) {
	_, front, got := udpTestDemux(t, "hy2.test")
	packet := buildQUICInitial(t, "unknown.test", []byte{0, 0, 0, 1})
	client, err := net.DialUDP("udp", nil, front.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, _ = client.Write(packet)
	select {
	case data := <-got:
		t.Fatalf("unexpected backend datagram: %d bytes", len(data))
	case <-time.After(200 * time.Millisecond):
	}
}

func TestUDPDemuxDropsUnsupportedQUICVersion(t *testing.T) {
	_, front, got := udpTestDemux(t, "hy2.test")
	packet := buildQUICInitial(t, "hy2.test", []byte{0, 0, 0, 2})
	client, err := net.DialUDP("udp", nil, front.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, _ = client.Write(packet)
	select {
	case data := <-got:
		t.Fatalf("unexpected backend datagram: %d bytes", len(data))
	case <-time.After(200 * time.Millisecond):
	}
}
