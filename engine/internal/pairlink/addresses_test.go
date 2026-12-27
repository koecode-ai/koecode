// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pairlink

import (
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

func TestAddressesOrderAndDedup(t *testing.T) {
	h := LinkHosts{Hostname: "Box.corp.example", IPs: []string{"fd00::2", "100.64.0.1", "10.0.0.10", "10.0.0.2", "::ffff:10.0.0.2", "fd00:0::2", "2001:db8::1"}}
	want := []koewire.DirectAddress{
		{Kind: "local_name", Host: "box.local", Port: 9000}, {Kind: "short_name", Host: "box", Port: 9000},
		{Kind: "additional", Host: "box.example", Port: 9000},
		{Kind: "ip", Host: "10.0.0.2", Port: 9000}, {Kind: "ip", Host: "10.0.0.10", Port: 9000}, {Kind: "ip", Host: "100.64.0.1", Port: 9000},
		{Kind: "ip", Host: "2001:db8::1", Port: 9000}, {Kind: "ip", Host: "fd00::2", Port: 9000},
	}
	if got := h.Addresses(true, 9000, "BOX.Example"); !slices.Equal(got, want) {
		t.Fatalf("addresses %v", got)
	}
	slices.Reverse(h.IPs)
	h.Hostname = "box.LOCAL"
	withoutExtra := slices.Delete(slices.Clone(want), 2, 3)
	for _, extra := range []string{"BOX:9000", "BOX.local", ""} {
		if got := h.Addresses(true, 9000, extra); !slices.Equal(got, withoutExtra) {
			t.Errorf("%q: %v", extra, got)
		}
	}
	got := h.Addresses(true, 9000, "[fd00:0::2]:9000")
	if len(got) != 7 || got[2] != (koewire.DirectAddress{Kind: "additional", Host: "fd00::2", Port: 9000}) {
		t.Errorf("additional IP %v", got)
	}
}

func TestAddressesLimitAndListener(t *testing.T) {
	h := LinkHosts{Hostname: "box", IPs: []string{"10.0.0.9", "10.0.0.8", "10.0.0.7", "10.0.0.6", "10.0.0.5", "10.0.0.4", "10.0.0.3", "10.0.0.2", "10.0.0.1"}}
	for _, a := range [][]koewire.DirectAddress{h.Addresses(false, 8765, "gw"), h.Addresses(true, 0, "gw"), h.Addresses(true, 65536, "gw")} {
		if a == nil || len(a) != 0 {
			t.Errorf("want empty list, got %#v", a)
		}
	}
	a := h.Addresses(true, 8765, "box:443")
	if len(a) != 8 || a[2] != (koewire.DirectAddress{Kind: "additional", Host: "box", Port: 443}) || a[7].Host != "10.0.0.5" {
		t.Fatalf("capped addresses %v", a)
	}
	if got := HostsForLink(a, 8765); !slices.Equal(got, []string{"box.local", "box", "10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5"}) {
		t.Errorf("hosts %v", got)
	}
}

func TestAddressesInvalidMachineNames(t *testing.T) {
	for _, name := range []string{"", "localhost", "LOCALHOST.local", "localhost.localdomain", "ip6-localhost", "127.0.0.1",
		"123.local", "box..local", "-box", "box-", "box bad",
		"box.bad_name", "box.local/", "bøx", "K", "box:99", strings.Repeat("x", 64)} {
		h := LinkHosts{Hostname: name, IPs: []string{"192.0.2.1"}}
		if got := h.Addresses(true, 8765, "gw"); !slices.Equal(got, []koewire.DirectAddress{{Kind: "additional", Host: "gw", Port: 8765}, {Kind: "ip", Host: "192.0.2.1", Port: 8765}}) {
			t.Errorf("%q: %v", name, got)
		}
	}
}

func TestAddressesExcludedIPs(t *testing.T) {
	h := LinkHosts{IPs: []string{"127.0.0.2", "::1", "::ffff:127.0.0.1", "::ffff:7f00:1",
		"0.0.0.0", "::", "169.254.1.1", "fe80::1", "fd00::1%en0",
		"224.0.0.1", "ff02::1", "255.255.255.255", "garbage"}}
	if got := h.Addresses(true, 8765, ""); len(got) != 0 {
		t.Errorf("included %v", got)
	}
	for _, ip := range h.IPs[:len(h.IPs)-1] {
		if _, _, err := ParseAddress(ip); err == nil {
			t.Errorf("accepted %q", ip)
		}
	}
}

func TestParseAddress(t *testing.T) {
	maxName := strings.Repeat(strings.Repeat("a", 63)+".", 3) + strings.Repeat("b", 61)
	for _, tc := range []struct {
		raw, host string
		port      int
	}{
		{"", "", 0}, {"EX-1.dev", "ex-1.dev", 0}, {maxName + ":65535", maxName, 65535},
		{"[2001:DB8:0::1]:1", "2001:db8::1", 1}, {"fd00::1234", "fd00::1234", 0},
		{"::ffff:192.0.2.1", "192.0.2.1", 0}, {"192.0.2.1:00443", "192.0.2.1", 443},
	} {
		host, port, err := ParseAddress(tc.raw)
		if err != nil || host != tc.host || port != tc.port {
			t.Errorf("%q: %q %d %v", tc.raw, host, port, err)
		}
	}
	for _, raw := range []string{
		maxName + "x", maxName + ":655355", strings.Repeat("x", 64),
		" a", "a ", "a b", "a\x00", "a\n", "a\tb",
		"user@a", "a/b", "https://a", "a?b", "a#b",
		"a:1,evil", "a,evil:1", "a&t=x", "a%2cb",
		"a:0", "a:65536", "a:+1", "a:", "a:-1", ":1",
		"a..b", ".a", "a.", "a_.b", "ä", "a.-b", "a-.b",
		"[box]:9", "[192.0.2.1]:9", "[::1]:9", "[fd00::1]", "[fe80::1%en0]:9",
		"localhost:8765", "box.LOCALHOST", "localhost.localdomain", "ip6-loopback",
		"127.1", "2130706433", "0177.0.0.1", "0x7f.1",
		"0X7F000001", "256.0.0.1", "192.168.01.2",
	} {
		if _, _, err := ParseAddress(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}
