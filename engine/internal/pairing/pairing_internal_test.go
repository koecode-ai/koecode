// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pairing

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/pairlink"
)

func TestPINAndTokenShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		pin, err := newPIN()
		if err != nil || len(pin) != 6 || strings.Trim(pin, "0123456789") != "" {
			t.Fatalf("pin %q %v", pin, err)
		}
		seen[pin] = true
		tok := ids.Token(16)
		if len(tok) != 22 || strings.ContainsAny(tok, "+/=") {
			t.Fatalf("token %q", tok)
		}
	}
	if len(seen) < 190 {
		t.Errorf("only %d distinct PINs in 200", len(seen))
	}
}

func TestDeviceName(t *testing.T) {
	if got := DeviceName("  Zoë's\x00 i\tPhone "); got != "Zoë's iPhone" {
		t.Errorf("%q", got)
	}
	if got := DeviceName(strings.Repeat("é", 300)); len([]rune(got)) != maxDeviceNameRunes {
		t.Errorf("not capped: %d", len([]rune(got)))
	}
	// No name stays no name: the client shows its own.
	for _, empty := range []string{"", "   ", "\x00\t\x7f", " \n "} {
		if got := DeviceName(empty); got != "" {
			t.Errorf("DeviceName(%q) = %q, want empty", empty, got)
		}
	}
}

func TestLinkHostsMatchAddresses(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := pairlink.LinkHosts{Hostname: "studio.local", IPs: []string{"127.0.0.1", "fd00::1", "192.0.2.1"}}
	const port = 28765
	for _, extra := range []string{"", "10.0.2.2:28765", "[fd00::1]:443", "studio:28765", "bad,other", "bad&tc=evil&t=other", "bad%2cother"} {
		p, err := New(Config{Identity: id, Devices: devices, Direct: func() (int, []string) { return port, pairlink.HostsForLink(found.Addresses(true, port, extra), port) }})
		if err != nil {
			t.Fatal(err)
		}
		w, err := p.Open(t.Context())
		p.Close()
		if err != nil {
			t.Fatal(err)
		}
		link, err := pairlink.ParseLink(w.Link)
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, a := range found.Addresses(true, port, extra) {
			if a.Port == port {
				want = append(want, a.Host)
			}
		}
		if !slices.Equal(link.Hosts, want) || link.Port != port || link.Token != w.Token {
			t.Errorf("%q: hosts %v, want %v on port %d with original token", extra, link.Hosts, want, port)
		}
		if strings.HasPrefix(extra, "bad") {
			u, err := url.Parse(w.Link)
			if err != nil || len(u.Query()) != 5 || u.Query().Get("h") != "studio.local,studio,192.0.2.1,fd00::1" {
				t.Errorf("injected address or parameter from %q", extra)
			}
		}
	}
}
