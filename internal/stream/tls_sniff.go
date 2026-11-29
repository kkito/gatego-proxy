package stream

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	tlsHandshakeRecord   = 22
	maxClientHelloRecord = 64 << 10
	sniffTimeout         = 5 * time.Second
)

// ClientHelloInfo is the data extracted from a TLS ClientHello without
// terminating the TLS handshake.
type ClientHelloInfo struct {
	SNI  string
	ALPN []string
}

// ParseClientHello parses one TLS record containing a ClientHello handshake.
func ParseClientHello(record []byte) (ClientHelloInfo, error) {
	var info ClientHelloInfo
	if len(record) < 5 {
		return info, errors.New("tls record header truncated")
	}
	if record[0] != tlsHandshakeRecord {
		return info, fmt.Errorf("unexpected TLS record type %d", record[0])
	}
	if record[1] != 0x03 || record[2] > 0x04 {
		return info, fmt.Errorf("unsupported TLS version %d.%d", record[1], record[2])
	}
	recordLen := int(binary.BigEndian.Uint16(record[3:5]))
	if recordLen > maxClientHelloRecord || len(record)-5 < recordLen {
		return info, errors.New("tls record body truncated")
	}
	body := record[5 : 5+recordLen]
	if len(body) < 4 || body[0] != 1 {
		return info, errors.New("not a ClientHello handshake")
	}
	helloLen := int(body[1])<<16 | int(body[2])<<8 | int(body[3])
	if helloLen > len(body)-4 {
		return info, errors.New("ClientHello body truncated")
	}
	hello := body[4 : 4+helloLen]

	read := func(n int) ([]byte, error) {
		if n < 0 || n > len(hello) {
			return nil, errors.New("ClientHello field truncated")
		}
		part := hello[:n]
		hello = hello[n:]
		return part, nil
	}

	ver, err := read(2)
	if err != nil {
		return info, err
	}
	_ = ver // client version is informational only
	random, err := read(32)
	if err != nil {
		return info, err
	}
	_ = random
	sessionLenByte, err := read(1)
	if err != nil {
		return info, err
	}
	session, err := read(int(sessionLenByte[0]))
	if err != nil {
		return info, err
	}
	_ = session
	cipherLenBytes, err := read(2)
	if err != nil {
		return info, err
	}
	cipherLen := int(binary.BigEndian.Uint16(cipherLenBytes))
	if cipherLen%2 != 0 {
		return info, errors.New("invalid cipher suites length")
	}
	if _, err := read(cipherLen); err != nil {
		return info, err
	}
	compressionLenByte, err := read(1)
	if err != nil {
		return info, err
	}
	if _, err := read(int(compressionLenByte[0])); err != nil {
		return info, err
	}

	if len(hello) == 0 {
		return info, nil // no extensions
	}
	extLenBytes, err := read(2)
	if err != nil {
		return info, err
	}
	extLen := int(binary.BigEndian.Uint16(extLenBytes))
	if extLen > len(hello) {
		return info, errors.New("extensions length exceeds ClientHello")
	}
	extensions, err := read(extLen)
	if err != nil {
		return info, err
	}
	for len(extensions) >= 4 {
		typ := binary.BigEndian.Uint16(extensions[:2])
		length := int(binary.BigEndian.Uint16(extensions[2:4]))
		extensions = extensions[4:]
		if length > len(extensions) {
			return info, errors.New("extension length exceeds ClientHello")
		}
		data := extensions[:length]
		extensions = extensions[length:]
		switch typ {
		case 0: // server_name
			if len(data) < 2 {
				return info, errors.New("SNI extension truncated")
			}
			listLen := int(binary.BigEndian.Uint16(data[:2]))
			data = data[2:]
			if listLen > len(data) {
				return info, errors.New("SNI list truncated")
			}
			for len(data) >= 3 {
				nameType := data[0]
				nameLen := int(binary.BigEndian.Uint16(data[1:3]))
				data = data[3:]
				if nameLen > len(data) {
					return info, errors.New("SNI name truncated")
				}
				if nameType == 0 && info.SNI == "" {
					info.SNI = string(data[:nameLen])
				}
				data = data[nameLen:]
			}
		case 16: // application_layer_protocol_negotiation
			if len(data) < 2 {
				return info, errors.New("ALPN extension truncated")
			}
			listLen := int(binary.BigEndian.Uint16(data[:2]))
			data = data[2:]
			if listLen > len(data) {
				return info, errors.New("ALPN list truncated")
			}
			for len(data) >= 1 {
				protoLen := int(data[0])
				data = data[1:]
				if protoLen == 0 || protoLen > len(data) {
					break
				}
				info.ALPN = append(info.ALPN, string(data[:protoLen]))
				data = data[protoLen:]
			}
		}
	}
	return info, nil
}

// SniffClientHello reads a single TLS ClientHello from conn and returns a
// connection that replays every byte read, so the caller can hand it to a
// standard TLS server unchanged.
func SniffClientHello(conn net.Conn) (ClientHelloInfo, net.Conn, error) {
	var info ClientHelloInfo
	header := make([]byte, 5)
	if err := conn.SetReadDeadline(time.Now().Add(sniffTimeout)); err != nil {
		return info, nil, err
	}
	if _, err := io.ReadFull(conn, header); err != nil {
		return info, nil, err
	}
	length := int(binary.BigEndian.Uint16(header[3:5]))
	if length > maxClientHelloRecord {
		return info, nil, errors.New("TLS record too large")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(conn, body); err != nil {
		return info, nil, err
	}
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return info, nil, err
	}
	prefix := make([]byte, 0, 5+length)
	prefix = append(prefix, header...)
	prefix = append(prefix, body...)
	info, err := ParseClientHello(prefix)
	if err != nil {
		return info, NewBufferedConn(conn, prefix), err
	}
	return info, NewBufferedConn(conn, prefix), nil
}
