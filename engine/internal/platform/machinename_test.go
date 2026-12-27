// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestCleanMachineName(t *testing.T) {
	for in, want := range map[string]string{
		"MacBook Pro 16":          "MacBook Pro 16",
		"MacBook-Pro-16.local":    "MacBook-Pro-16",
		"MacBook-Pro-16.LOCAL.":   "MacBook-Pro-16",
		"build.example.com":       "build",
		"build.example.com.":      "build",
		"Mac 2.0":                 "Mac 2.0",
		"Estudio de diseño.local": "Estudio de diseño",
		"  ":                      "",
		".local":                  "",
	} {
		if got := CleanMachineName(in); got != want {
			t.Errorf("CleanMachineName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrettyHostname(t *testing.T) {
	for in, want := range map[string]string{
		"PRETTY_HOSTNAME=\"Koe's Laptop\"\nCHASSIS=laptop\n": "Koe's Laptop",
		"CHASSIS=laptop\nPRETTY_HOSTNAME=Studio\n":           "Studio",
		"PRETTY_HOSTNAME='Mesa \"2\"'\n":                     `Mesa "2"`,
		"CHASSIS=desktop\n":                                  "",
		"":                                                   "",
	} {
		if got := prettyHostname(in); got != want {
			t.Errorf("prettyHostname(%q) = %q, want %q", in, got, want)
		}
	}
}

// The machine's name is never a host name with its domain.
func TestMachineName(t *testing.T) {
	if n := MachineName(); n != CleanMachineName(n) {
		t.Fatalf("MachineName() = %q, not clean", n)
	}
}
