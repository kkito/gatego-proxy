// Package util provides small shared helpers used across gatego-proxy.
package util

import (
	"net"
	"strings"
)

// NormalizeHost returns a lowercase, whitespace-trimmed host without a port.
// Bracketed IPv6 addresses with a port are handled with net.SplitHostPort.
// For other values, a port is stripped only when there is exactly one colon
// and the suffix is all digits, so bare IPv6 addresses stay intact.
func NormalizeHost(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))

	if host, _, err := net.SplitHostPort(s); err == nil {
		return host
	}

	if i := strings.IndexByte(s, ':'); i >= 0 && i == strings.LastIndexByte(s, ':') {
		port := s[i+1:]
		if port != "" && allDigits(port) {
			return s[:i]
		}
	}

	return s
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
