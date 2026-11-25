package util

import "testing"

func TestNormalizeHost(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "host with port", raw: "EXAMPLE.com:8080", want: "example.com"},
		{name: "surrounding whitespace", raw: " demo.local ", want: "demo.local"},
		{name: "ipv6 with port", raw: "[::1]:80", want: "::1"},
		{name: "empty", raw: "", want: ""},
		{name: "no port", raw: "no-port.example", want: "no-port.example"},
		{name: "invalid port is not stripped", raw: "a:b:c", want: "a:b:c"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeHost(tt.raw); got != tt.want {
				t.Errorf("NormalizeHost(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}
