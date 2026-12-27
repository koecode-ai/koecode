// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"strings"
	"testing"
)

// A pipe's name comes from the socket's path: the same for the same
// folder whatever its case, another for another folder, and short.
func TestPipeName(t *testing.T) {
	a := PipeName(`C:\Users\Ana\AppData\Local\KoeCode\engine\engine.sock`)
	if !IsPipeName(a) || !strings.HasPrefix(a, `\\.\pipe\koecode-`) || len(a) != len(`\\.\pipe\koecode-`)+16 {
		t.Fatalf("PipeName = %q", a)
	}
	if b := PipeName(`c:\users\ana\appdata\local\koecode\engine\engine.sock`); b != a {
		t.Errorf("the same folder in another case gives %q, want %q", b, a)
	}
	if c := PipeName(`C:\Users\Bea\AppData\Local\KoeCode\engine\engine.sock`); c == a {
		t.Error("two folders give the same pipe")
	}
	// The values the desktop app derives too are the shared table's
	// (TestEnginePathsPipes).
}

func TestIsPipeName(t *testing.T) {
	for name, want := range map[string]bool{
		`\\.\pipe\koecode-x`: true,
		`\\.\PIPE\x`:         true,
		`\\.\pipe\`:          false,
		`C:\x\engine.sock`:   false,
		"/tmp/engine.sock":   false,
		"":                   false,
	} {
		if got := IsPipeName(name); got != want {
			t.Errorf("IsPipeName(%q) = %v, want %v", name, got, want)
		}
	}
}

// A path's separators are taken as Windows takes them, the same on every
// system: the desktop app's pipe_separators does the same.
func TestPipeSeparators(t *testing.T) {
	for in, want := range map[string]string{
		`C:\x\engine.sock`:     `C:\x\engine.sock`,
		`C:\x\\engine.sock`:    `C:\x\engine.sock`,
		`C:\x\engine.sock\`:    `C:\x\engine.sock`,
		`C:/x//engine.sock//`:  `C:\x\engine.sock`,
		`C:\`:                  `C:\`,
		`C:\\`:                 `C:\`,
		`\\server\share\\x\`:   `\\server\share\x`,
		`\\\server\share`:      `\\server\share`,
		`\`:                    `\`,
		`\\`:                   `\\`,
		`D:\Ana María\\engine`: `D:\Ana María\engine`,
	} {
		if got := pipeSeparators(in); got != want {
			t.Errorf("pipeSeparators(%q) = %q, want %q", in, got, want)
		}
	}
}
