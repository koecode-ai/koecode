// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import "testing"

// The tag is the engine's name made safe for an address, with no id: the
// engines of a machine have different names by default.
func TestEngineTagAndNativeAddress(t *testing.T) {
	for name, want := range map[string]string{
		"MacBook Pro 16":           "macbook-pro-16",
		"Café's MacBook Pro":       "caf-s-macbook-pro",
		"MacBook Pro 16 (koe-dev)": "macbook-pro-16-koe-dev",
		"mac":                      "mac",
		"  ":                       "",
	} {
		if got := EngineTag(name); got != want {
			t.Errorf("EngineTag(%q) = %q, want %q", name, got, want)
		}
	}
	if got := NativeAddress(" Koe ", "macbook-pro-16"); got != "Koe@macbook-pro-16" {
		t.Fatalf("address %q", got)
	}
	if got := NativeAddress("Koe", ""); got != "Koe" {
		t.Fatalf("address without tag %q", got)
	}
}

// The tag of before, with the start of the engine's id, is still known.
func TestLegacyEngineTag(t *testing.T) {
	const id = "3F2A9C10-0000-8000-8000-000000000001"
	for _, c := range []struct{ name, id, want string }{
		{"MacBook-Pro-16.local", id, "macbook-pro-16-local-3f2a"},
		{"mac", id, "mac-3f2a"},
		{"", id, "3f2a"},
		{"mac", "", "mac"},
		{"  ", "", ""},
	} {
		if got := LegacyEngineTag(c.name, c.id); got != c.want {
			t.Errorf("LegacyEngineTag(%q, %q) = %q, want %q", c.name, c.id, got, c.want)
		}
	}
}
