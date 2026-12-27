// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package enginename_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/enginename"
)

func TestClean(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		invalid  bool
	}{
		{in: "", want: ""},
		{in: "   ", want: ""},
		{in: "  MacBook-Pro-16 ", want: "MacBook-Pro-16"},
		{in: "Estudio de diseño", want: "Estudio de diseño"},
		{in: strings.Repeat("é", 64), want: strings.Repeat("é", 64)},
		{in: strings.Repeat("é", 65), invalid: true},
		{in: "two\nlines", invalid: true},
		{in: "tab\there", invalid: true},
		{in: "bell\x07", invalid: true},
		{in: "del\x7f", invalid: true},
		{in: "bad\xffutf8", invalid: true},
		{in: "\u200B", invalid: true},
		{in: "Studio\u202Etxt.exe", invalid: true},
		{in: "iso\u2066late", invalid: true},
		{in: "zero\u200Bwidth", invalid: true},
		{in: "line\u2028sep", invalid: true},
		{in: "private\uE000", invalid: true},
		{in: "\u0301\u0301", invalid: true},
		{in: "Family 👨\u200D👩\u200D👧", want: "Family 👨\u200D👩\u200D👧"},
		{in: "Café ☕️", want: "Café ☕️"},
	} {
		got, err := enginename.Clean(tc.in)
		if tc.invalid {
			if !errors.Is(err, enginename.ErrInvalid) {
				t.Errorf("Clean(%q) = %q, %v; want ErrInvalid", tc.in, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("Clean(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

// A name set is saved, wins over the default (`serve --name`) at the next
// open, and "" goes back to the default.
func TestSetPersistsAndResets(t *testing.T) {
	dir := t.TempDir()
	n, _, err := enginename.Open(dir, "host")
	if err != nil {
		t.Fatal(err)
	}
	if n.Name() != "host" {
		t.Fatalf("name = %q, want the default", n.Name())
	}
	if changed, err := n.Set("  Studio "); err != nil || !changed {
		t.Fatalf("Set = %v, %v; want changed", changed, err)
	}
	if changed, err := n.Set("Studio"); err != nil || changed {
		t.Fatalf("same name again = %v, %v; want unchanged", changed, err)
	}
	if _, err := n.Set("a\nb"); !errors.Is(err, enginename.ErrInvalid) {
		t.Fatalf("invalid name: %v", err)
	}
	if n.Name() != "Studio" {
		t.Fatalf("an invalid name changed it: %q", n.Name())
	}

	again, _, err := enginename.Open(dir, "from --name")
	if err != nil {
		t.Fatal(err)
	}
	if again.Name() != "Studio" {
		t.Fatalf("after reopening: %q, want the saved name", again.Name())
	}
	if changed, err := again.Set(""); err != nil || !changed {
		t.Fatalf("reset = %v, %v", changed, err)
	}
	if again.Name() != "from --name" {
		t.Fatalf("after reset: %q", again.Name())
	}
	third, _, err := enginename.Open(dir, "host")
	if err != nil {
		t.Fatal(err)
	}
	if third.Name() != "host" {
		t.Fatalf("the reset was not saved: %q", third.Name())
	}
	// Setting the default's own text explicitly is no change in force.
	if changed, err := third.Set("host"); err != nil || changed {
		t.Fatalf("the default's text = %v, %v; want unchanged", changed, err)
	}
}

// A saved name that is not valid (edited by hand) is ignored; an
// unreadable file is moved aside.
func TestOpenBadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, enginename.FileName)
	if err := os.WriteFile(path, []byte(`{"name":"a\u0000b"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	n, _, err := enginename.Open(dir, "host")
	if err != nil || n.Name() != "host" {
		t.Fatalf("invalid saved name: %q, %v", n.Name(), err)
	}
	if err := os.WriteFile(path, []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	n, recovered, err := enginename.Open(dir, "host")
	if err != nil || recovered == "" || n.Name() != "host" {
		t.Fatalf("unreadable file: %q, recovered %q, %v", n.Name(), recovered, err)
	}
}

// Setting the default name does not fix it in place: a later default
// still applies.
func TestSetDefaultKeepsItDefault(t *testing.T) {
	dir := t.TempDir()
	n, _, err := enginename.Open(dir, "host")
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := n.Set("host"); err != nil || changed {
		t.Fatalf("Set(default) = %v, %v; want unchanged", changed, err)
	}
	n2, _, err := enginename.Open(dir, "other-host")
	if err != nil {
		t.Fatal(err)
	}
	if n2.Name() != "other-host" {
		t.Fatalf("name = %q, want the new default", n2.Name())
	}
}

func TestInMemory(t *testing.T) {
	n := enginename.InMemory("host")
	if _, err := n.Set("Studio"); err != nil || n.Name() != "Studio" {
		t.Fatalf("in memory: %q, %v", n.Name(), err)
	}
}

// A colour chosen is saved next to the name, survives a rename and a
// reopening, and "" goes back to none; one outside the palette, saved or
// set, is refused.
func TestColor(t *testing.T) {
	dir := t.TempDir()
	n, _, err := enginename.Open(dir, "host")
	if err != nil {
		t.Fatal(err)
	}
	if n.Color() != "" {
		t.Fatalf("colour = %q, want none", n.Color())
	}
	if changed, err := n.SetColor("teal"); err != nil || !changed {
		t.Fatalf("SetColor = %v, %v; want changed", changed, err)
	}
	if changed, err := n.SetColor("teal"); err != nil || changed {
		t.Fatalf("same colour = %v, %v; want unchanged", changed, err)
	}
	if _, err := n.SetColor("red"); !errors.Is(err, enginename.ErrInvalidColor) {
		t.Fatalf("red: %v, want ErrInvalidColor", err)
	}
	if _, err := n.Set("Studio"); err != nil {
		t.Fatal(err)
	}
	again, _, err := enginename.Open(dir, "host")
	if err != nil {
		t.Fatal(err)
	}
	if again.Color() != "teal" || again.Name() != "Studio" {
		t.Fatalf("after reopening: %q, %q", again.Color(), again.Name())
	}
	if changed, err := again.SetColor(""); err != nil || !changed || again.Color() != "" {
		t.Fatalf("reset = %v, %v, %q", changed, err, again.Color())
	}
	if err := os.WriteFile(filepath.Join(dir, enginename.FileName), []byte(`{"color":"chartreuse"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	third, _, err := enginename.Open(dir, "host")
	if err != nil || third.Color() != "" {
		t.Fatalf("a saved colour outside the palette: %q, %v", third.Color(), err)
	}
}

// An engine's own colour comes from its id's first byte, the same every
// time, and is always one of the palette's.
func TestOwnColor(t *testing.T) {
	cases := map[string]string{
		"00000000-0000-0000-0000-000000000000": "blue",
		"01000000-0000-0000-0000-000000000000": "purple",
		"07000000-0000-0000-0000-000000000000": "brown",
		"08000000-0000-0000-0000-000000000000": "blue",
		"5d1c9a2e-7b3f-8c4d-9e5f-0a1b2c3d4e5f": "indigo", // 0x5d = 93; 93 % 8 = 5
		"FF000000-0000-0000-0000-000000000000": "brown",  // 255 % 8 = 7
		"":                                     "blue",
		"zz":                                   "blue",
	}
	for id, want := range cases {
		if got := enginename.OwnColor(id); got != want {
			t.Errorf("OwnColor(%q) = %q, want %q", id, got, want)
		}
	}
}
