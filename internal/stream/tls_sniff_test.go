package stream

import (
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"reflect"
	"testing"
	"time"
)

// captureClientHello writes a real TLS ClientHello from tls.Client and returns
// the exact bytes sent on the wire, followed by any extra payload bytes.
func captureClientHello(t *testing.T, serverName string, nextProtos []string, extra []byte) []byte {
	t.Helper()
	client, server := net.Pipe()
	cfg := &tls.Config{ServerName: serverName, NextProtos: nextProtos, InsecureSkipVerify: true}
	go func() { _ = tls.Client(client, cfg).Handshake() }()
	header := make([]byte, 5)
	if _, err := io.ReadFull(server, header); err != nil {
		t.Fatalf("read header: %v", err)
	}
	length := int(header[3])<<8 | int(header[4])
	record := make([]byte, 5+length)
	copy(record, header)
	if _, err := io.ReadFull(server, record[5:]); err != nil {
		t.Fatalf("read record: %v", err)
	}
	_ = client.Close()
	_ = server.Close()
	return append(record, extra...)
}

func TestParseClientHelloSNIAndALPN(t *testing.T) {
	record := captureClientHello(t, "trojan.example.com", []string{"h2", "http/1.1"}, nil)
	info, err := ParseClientHello(record)
	if err != nil {
		t.Fatalf("ParseClientHello: %v", err)
	}
	if info.SNI != "trojan.example.com" {
		t.Fatalf("SNI = %q", info.SNI)
	}
	if !reflect.DeepEqual(info.ALPN, []string{"h2", "http/1.1"}) {
		t.Fatalf("ALPN = %v", info.ALPN)
	}
}

func TestParseClientHelloWithoutSNI(t *testing.T) {
	// TLS clients require a SNI for a DNS name; use an IP literal to omit it.
	record := captureClientHello(t, "127.0.0.1", nil, nil)
	info, err := ParseClientHello(record)
	if err != nil {
		t.Fatalf("ParseClientHello: %v", err)
	}
	if info.SNI != "" {
		t.Fatalf("SNI = %q, want empty", info.SNI)
	}
}

func TestParseClientHelloErrors(t *testing.T) {
	valid := captureClientHello(t, "x.example.com", nil, nil)
	cases := []struct {
		name   string
		record []byte
	}{
		{"empty", nil},
		{"wrong content type", func() []byte {
			b := append([]byte(nil), valid...)
			b[0] = 0x17
			return b
		}()},
		{"truncated", valid[:5]},
		{"malformed extension length", func() []byte {
			// Handcrafted ClientHello with extensions length larger than body:
			// record header + handshake header + version/random/session/ciphers/
			// compression, then 0xffff extensions length with no extension data.
			hello := []byte{
				0x03, 0x03, // client version
			}
			hello = append(hello, make([]byte, 32)...) // random
			hello = append(hello, 0)                   // session id length
			hello = append(hello, 0, 2, 0x13, 0x01)    // one cipher suite
			hello = append(hello, 1, 0)                // one compression method
			hello = append(hello, 0xff, 0xff)          // impossible extensions length
			handshake := []byte{1, 0, 0, byte(len(hello))}
			handshake = append(handshake, hello...)
			record := []byte{22, 3, 3, byte(len(handshake) >> 8), byte(len(handshake))}
			return append(record, handshake...)
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseClientHello(tc.record); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestSniffClientHelloReplaysBytes(t *testing.T) {
	wire := captureClientHello(t, "trojan.example.com", []string{"h2"}, []byte("PAYLOAD"))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write(wire)
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
	}()
	server, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer server.Close()
	info, buffered, err := SniffClientHello(server)
	if err != nil {
		t.Fatalf("SniffClientHello: %v", err)
	}
	if info.SNI != "trojan.example.com" {
		t.Fatalf("SNI = %q", info.SNI)
	}
	_ = buffered.SetReadDeadline(time.Now().Add(2 * time.Second))
	rest, err := io.ReadAll(buffered)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(rest, wire) {
		t.Fatalf("replayed %d bytes, want %d", len(rest), len(wire))
	}
	<-done
}
