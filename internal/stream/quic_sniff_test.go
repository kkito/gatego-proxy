package stream

import (
	"strings"
	"testing"
)

func buildQUICInitial(t *testing.T, sni string, version []byte) []byte {
	t.Helper()
	// Build a TLS ClientHello record and strip its 5-byte record header for
	// the CRYPTO frame payload.
	record := captureClientHello(t, sni, []string{"h3"}, nil)
	hello := record[5:] // full handshake message: 0x01 + 3-byte length + body

	crypto := []byte{0x06, 0x00} // CRYPTO frame, offset 0
	crypto = appendVarint(crypto, uint64(len(hello)))
	crypto = append(crypto, hello...)

	// Long header Initial: 0xc0 | type 0 | reserved 0.
	packet := []byte{0xc0}
	packet = append(packet, version...)
	packet = append(packet, 0x04, 'd', 'c', 'i', 'd') // DCID
	packet = append(packet, 0x04, 's', 'c', 'i', 'd') // SCID
	packet = append(packet, 0x00)                    // token length varint
	packet = appendVarint(packet, uint64(len(crypto)))
	return append(packet, crypto...)
}

func appendVarint(b []byte, v uint64) []byte {
	switch {
	case v < 64:
		return append(b, byte(v))
	case v < 16384:
		return append(b, byte(0x40|(v>>8)), byte(v))
	default:
		return append(b, byte(0x80|(v>>24)), byte(v>>16), byte(v>>8), byte(v))
	}
}

func TestParseQUICClientHelloV1(t *testing.T) {
	packet := buildQUICInitial(t, "hy2.example.com", []byte{0, 0, 0, 1})
	info, err := ParseQUICClientHello(packet)
	if err != nil {
		t.Fatalf("ParseQUICClientHello: %v", err)
	}
	if info.SNI != "hy2.example.com" {
		t.Fatalf("SNI = %q", info.SNI)
	}
}

func TestParseQUICClientHelloUnsupportedVersion(t *testing.T) {
	packet := buildQUICInitial(t, "hy2.example.com", []byte{0, 0, 0, 2})
	_, err := ParseQUICClientHello(packet)
	if err == nil || !strings.Contains(err.Error(), "unsupported QUIC version") {
		t.Fatalf("error = %v", err)
	}
}

func TestParseQUICClientHelloErrors(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{"short header", []byte{0x40, 0, 0, 0, 1}},
		{"truncated", []byte{0xc0, 0, 0}},
		{"no crypto frame", func() []byte {
			p := buildQUICInitial(t, "x.test", []byte{0, 0, 0, 1})
			p[10] = 0x00 // token length stays; corrupt crypto type byte below
			for i := 11; i < len(p); i++ {
				if p[i] == 0x06 {
					p[i] = 0x01 // PADDING frame instead
					break
				}
			}
			return p
		}()},
		{"crypto payload not client hello", []byte{
			0xc0, 0, 0, 0, 1, 0x01, 'd', 0x01, 's', 0x00, 0x04,
			0x06, 0x00, 0x02, 0x02, 0x02,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseQUICClientHello(tc.data); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
