// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package loopback

import (
	"errors"
	"testing"
)

func TestIsLiteral(t *testing.T) {
	for _, h := range []string{"localhost", "LOCALHOST", "LocalHost", "127.0.0.1", "::1", "[::1]", "0.0.0.0"} {
		if !IsLiteral(h) {
			t.Errorf("IsLiteral(%q) = false", h)
		}
	}
	for _, h := range []string{
		"", "evil.com", "localhost.evil.com", "localhost.", "192.168.1.10", "::ffff:10.0.0.1",
		"::ffff:127.0.0.1", "127.0.0.2", "127.1", "2130706433", "0x7f.0.0.1", "::", "0:0:0:0:0:0:0:1",
		"e-abc.localhost", "mac.local",
	} {
		if IsLiteral(h) {
			t.Errorf("IsLiteral(%q) = true", h)
		}
	}
}

func TestIsLiteralURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://localhost:5173":         true,
		"http://LOCALHOST:5173/x":       true,
		"https://127.0.0.1/":            true,
		"http://[::1]:3000":             true,
		"http://0.0.0.0:8080":           true,
		"http://mac.local:5173":         false,
		"http://192.168.1.10:5173":      false,
		"https://example.com":           false,
		"http://localhost.evil.com:80/": false,
		"localhost:5173":                false, // no scheme: not a URL with a host
		"":                              false,
	} {
		if got := IsLiteralURL(raw); got != want {
			t.Errorf("IsLiteralURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

// TestParseTarget covers every target of the tunnel's request line: the
// four literals (any case), the spellings of loopback that are not on the
// list, names (a DNS-rebound one included: nothing is resolved) and the
// malformed ones.
func TestParseTarget(t *testing.T) {
	for target, port := range map[string]int{
		"localhost:5173": 5173, "LOCALHOST:5173": 5173, "127.0.0.1:1": 1, "[::1]:65535": 65535, "0.0.0.0:8080": 8080,
	} {
		got, err := ParseTarget(target)
		if err != nil || got != port {
			t.Errorf("ParseTarget(%q) = %d, %v; want %d", target, got, err, port)
		}
	}
	for _, target := range []string{
		"evil.com:5173", "localhost.evil.com:5173", "localhost.:5173", "192.168.1.10:5173",
		"[::ffff:10.0.0.1]:5173", "[::ffff:127.0.0.1]:5173", "127.0.0.2:5173", "127.1:5173",
		"2130706433:5173", "0x7f.0.0.1:5173", "rebound.example:5173", "[::]:5173", "[localhost]:5173",
		"[127.0.0.1]:5173",
	} {
		if _, err := ParseTarget(target); !errors.Is(err, ErrNotLoopback) {
			t.Errorf("ParseTarget(%q) err = %v, want ErrNotLoopback", target, err)
		}
	}
	for _, target := range []string{
		"", "localhost", "localhost:", "localhost:0", "localhost:65536", "localhost:-1", "localhost:+80",
		"localhost:05173", "localhost:http", "/index.html", "http://localhost:5173/", "localhost:5173/x",
		"::1:5173", "[::1]", "user@localhost:5173", ":5173",
	} {
		if _, err := ParseTarget(target); !errors.Is(err, ErrMalformed) {
			t.Errorf("ParseTarget(%q) err = %v, want ErrMalformed", target, err)
		}
	}
}
