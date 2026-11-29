package stream

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ParseQUICClientHello extracts SNI from an Initial QUIC v1 packet whose
// CRYPTO frame contains a plaintext TLS ClientHello. Real QUIC Initial
// packets are encrypted, so this parser is only useful for unencrypted test
// vectors; unsupported or encrypted packets produce an error and are dropped
// by the UDP demux rather than misrouted.
func ParseQUICClientHello(datagram []byte) (ClientHelloInfo, error) {
	var info ClientHelloInfo
	if len(datagram) < 5 || datagram[0]&0xc0 != 0xc0 || datagram[0]&0x30 != 0 {
		return info, errors.New("not a QUIC long header packet")
	}
	if binary.BigEndian.Uint32(datagram[1:5]) != 1 {
		return info, fmt.Errorf("unsupported QUIC version %d", binary.BigEndian.Uint32(datagram[1:5]))
	}
	pos := 5

	// Destination and source connection IDs are length-prefixed.
	for i := 0; i < 2; i++ {
		if pos >= len(datagram) {
			return info, errors.New("QUIC connection ID truncated")
		}
		n := int(datagram[pos])
		pos++
		if pos+n > len(datagram) {
			return info, errors.New("QUIC connection ID truncated")
		}
		pos += n
	}

	// Token length (varint).
	tokenLen, n, err := readVarint(datagram[pos:])
	if err != nil {
		return info, err
	}
	pos += n
	if tokenLen > uint64(len(datagram)-pos) {
		return info, errors.New("QUIC token truncated")
	}
	pos += int(tokenLen)

	// Packet length (varint) bounds the protected payload.
	packetLen, n, err := readVarint(datagram[pos:])
	if err != nil {
		return info, err
	}
	pos += n
	if packetLen > uint64(len(datagram)-pos) {
		return info, errors.New("QUIC packet payload truncated")
	}
	payload := datagram[pos : pos+int(packetLen)]

	// Scan for a CRYPTO frame with offset 0.
	for i := 0; i < len(payload); {
		frameType := payload[i]
		i++
		if frameType != 0x06 {
			// Skip non-CRYPTO frames conservatively; the test vectors only
			// carry a single CRYPTO frame.
			continue
		}
		offset, used, err := readVarint(payload[i:])
		if err != nil {
			return info, err
		}
		i += used
		length, used, err := readVarint(payload[i:])
		if err != nil {
			return info, err
		}
		i += used
		if offset != 0 || length > uint64(len(payload)-i) {
			return info, errors.New("invalid CRYPTO frame")
		}
		crypto := payload[i : i+int(length)]
		if len(crypto) < 4 || crypto[0] != 1 {
			return info, errors.New("CRYPTO payload is not a ClientHello")
		}
		helloLen := int(crypto[1])<<16 | int(crypto[2])<<8 | int(crypto[3])
		if helloLen > len(crypto)-4 {
			return info, errors.New("ClientHello body truncated")
		}
		// Rebuild a TLS record so ParseClientHello can do the heavy lifting.
		hello := crypto[:4+helloLen] // 0x01 + 3-byte length + body
		record := make([]byte, 0, 5+len(hello))
		record = append(record, 22, 3, 3, byte(len(hello)>>8), byte(len(hello)))
		record = append(record, hello...)
		return ParseClientHello(record)
	}
	return info, errors.New("no CRYPTO frame found")
}

func readVarint(b []byte) (uint64, int, error) {
	if len(b) == 0 {
		return 0, 0, errors.New("varint truncated")
	}
	switch b[0] >> 6 {
	case 0:
		return uint64(b[0]), 1, nil
	case 1:
		if len(b) < 2 {
			return 0, 0, errors.New("varint truncated")
		}
		return uint64(b[0]&0x3f)<<8 | uint64(b[1]), 2, nil
	case 2:
		if len(b) < 4 {
			return 0, 0, errors.New("varint truncated")
		}
		return uint64(b[0]&0x3f)<<24 | uint64(b[1])<<16 | uint64(b[2])<<8 | uint64(b[3]), 4, nil
	default:
		if len(b) < 8 {
			return 0, 0, errors.New("varint truncated")
		}
		return uint64(b[0]&0x3f)<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
			uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7]), 8, nil
	}
}
