//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/kkito/gatego-proxy/internal/cert"
	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/server"
	"github.com/kkito/gatego-proxy/internal/stream"
)

func e2eQUICInitial(t *testing.T, sni string) []byte {
	t.Helper()
	// TLS ClientHello for h3, embedded in a QUIC v1 CRYPTO frame.
	cfg := &tls.Config{ServerName: sni, NextProtos: []string{"h3"}, InsecureSkipVerify: true}
	client, serverConn := net.Pipe()
	go func() { _ = tls.Client(client, cfg).Handshake() }()
	header := make([]byte, 5)
	if _, err := io.ReadFull(serverConn, header); err != nil {
		t.Fatal(err)
	}
	length := int(header[3])<<8 | int(header[4])
	record := make([]byte, 5+length)
	copy(record, header)
	if _, err := io.ReadFull(serverConn, record[5:]); err != nil {
		t.Fatal(err)
	}
	hello := record[5:] // full handshake: 0x01 + 3-byte length + body
	var varint func(uint64) []byte
	varint = func(v uint64) []byte {
		if v < 64 {
			return []byte{byte(v)}
		}
		return []byte{byte(0x40 | v>>8), byte(v)}
	}
	crypto := append([]byte{0x06, 0x00}, varint(uint64(len(hello)))...)
	crypto = append(crypto, hello...)
	packet := []byte{0xc0, 0, 0, 0, 1, 0x01, 'd', 0x01, 's', 0x00}
	packet = append(packet, varint(uint64(len(crypto)))...)
	return append(packet, crypto...)
}

func TestStreamPassthroughE2E(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "SITE-OK")
	}))
	defer upstream.Close()

	tcpBackend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpBackend.Close()
	tcpGot := make(chan []byte, 1)
	go func() {
		conn, err := tcpBackend.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		data, _ := io.ReadAll(conn)
		tcpGot <- data
	}()

	udpBackend, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer udpBackend.Close()
	udpGot := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 8192)
		n, _, err := udpBackend.ReadFromUDP(buf)
		if err == nil {
			udpGot <- append([]byte(nil), buf[:n]...)
		}
	}()

	dir := t.TempDir()
	r := router.New()
	sr := stream.NewRouter()
	cfg, err := config.NewManager(filepath.Join(dir, "config.json"), func(c *config.Config) {
		r.Replace(c.Routes)
		sr.Replace(c.StreamRules)
	})
	if err != nil {
		t.Fatal(err)
	}
	seed := config.DefaultConfig()
	seed.Listen = ""
	seed.Admin.Enabled = false
	seed.Routes = []*config.Route{{ID: "r1", Domain: "site.test", Target: upstream.Listener.Addr().String(), Scheme: "http", Enabled: true}}
	seed.StreamRules = []*config.StreamRule{
		{ID: "s1", Domain: "trojan.test", Protocol: "trojan", Target: tcpBackend.Addr().String(), Enabled: true},
		{ID: "s2", Domain: "hy2.test", Protocol: "hy2", Target: udpBackend.LocalAddr().String(), Enabled: true},
	}
	certPEM, keyPEM := writeSelfSigned(t)
	seed.Certificates = []*config.Certificate{{ID: "c1", Domains: []string{"site.test"}, Provider: "custom"}}
	if err := cfg.Apply(seed); err != nil {
		t.Fatal(err)
	}
	store, err := cert.NewStore(filepath.Join(dir, "certs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(seed.Certificates[0], certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	cm, err := cert.NewManager(cfg.Live, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := server.NewWithCert(cfg, r, cm).NewWithStreamRouter(sr)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	s.SetTLSListener(ln)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = s.RunWithTLS(ctx, cfg, cm, "", ln.Addr().String(), "") }()
	time.Sleep(50 * time.Millisecond)

	t.Run("HTTPS site", func(t *testing.T) {
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "site.test"}}, Timeout: 3 * time.Second}
		req, _ := http.NewRequest(http.MethodGet, "https://"+ln.Addr().String(), nil)
		req.Host = "site.test"
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if string(data) != "SITE-OK" {
			t.Fatalf("body = %q", data)
		}
	})

	t.Run("TCP passthrough", func(t *testing.T) {
		conn, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		clientTLS, peer := net.Pipe()
		defer clientTLS.Close()
		defer peer.Close()
		go func() { _ = tls.Client(clientTLS, &tls.Config{ServerName: "trojan.test", InsecureSkipVerify: true}).Handshake() }()
		hdr := make([]byte, 5)
		if _, err := io.ReadFull(peer, hdr); err != nil {
			t.Fatal(err)
		}
		l := int(hdr[3])<<8 | int(hdr[4])
		hello := make([]byte, 5+l)
		copy(hello, hdr)
		if _, err := io.ReadFull(peer, hello[5:]); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(append(hello, []byte("PAYLOAD")...)); err != nil {
			t.Fatal(err)
		}
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		select {
		case data := <-tcpGot:
			if !bytes.HasSuffix(data, []byte("PAYLOAD")) {
				t.Fatalf("backend got %d bytes", len(data))
			}
		case <-time.After(3 * time.Second):
			t.Fatal("TCP backend received nothing")
		}
	})

	t.Run("UDP passthrough", func(t *testing.T) {
		tcpAddr := ln.Addr().(*net.TCPAddr)
		client, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: tcpAddr.IP, Port: tcpAddr.Port})
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		// QUIC runs on the same numeric port over UDP.
		packet := e2eQUICInitial(t, "hy2.test")
		if _, err := client.Write(packet); err != nil {
			t.Fatal(err)
		}
		select {
		case data := <-udpGot:
			if !bytes.Equal(data, packet) {
				t.Fatalf("UDP backend got %d bytes, want %d", len(data), len(packet))
			}
		case <-time.After(3 * time.Second):
			t.Fatal("UDP backend received nothing")
		}
	})
}
