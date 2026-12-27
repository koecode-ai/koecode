// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package ids

import (
	"regexp"
	"testing"
	"unicode/utf8"
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestUUID(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		id := UUID()
		if !uuidV4.MatchString(id) || seen[id] {
			t.Fatalf("UUID() = %q", id)
		}
		seen[id] = true
	}
	if id := UpperUUID(); !regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-4[0-9A-F]{3}-[89AB][0-9A-F]{3}-[0-9A-F]{12}$`).MatchString(id) {
		t.Fatalf("UpperUUID() = %q", id)
	}
}

func TestIsUUID(t *testing.T) {
	for _, s := range []string{UUID(), UpperUUID(), "00000000-0000-0000-0000-000000000000"} {
		if !IsUUID(s) {
			t.Errorf("IsUUID(%q) = false", s)
		}
	}
	for _, s := range []string{"", "proyecto", UUID()[:35], UUID() + "0", "0000000000000-0000-0000-000000000000", "g0000000-0000-0000-0000-000000000000"} {
		if IsUUID(s) {
			t.Errorf("IsUUID(%q) = true", s)
		}
	}
}

func TestNorm(t *testing.T) {
	for in, want := range map[string]string{
		"": "",
		"  ABCDEF01-2345-4678-89AB-CDEF01234567\n": "abcdef01-2345-4678-89ab-cdef01234567",
		"run/Plan-1": "run/plan-1",
	} {
		if got := Norm(in); got != want {
			t.Errorf("Norm(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClip(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"", 3, ""},
		{"abc", 3, "abc"},
		{"abcd", 3, "abc"},
		{"ñandú", 4, "ñand"},
		{"日本語", 0, ""},
	} {
		if got := Clip(c.s, c.n); got != c.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}

func TestClipEllipsis(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"", 3, ""},
		{"abc", 3, "abc"},
		{"abcd", 3, "abc…"},
		{"ab cd", 3, "ab…"},
		{"ñandú", 4, "ñand…"},
		{"a😀b", 1, "a…"},
		{"a😀b", 2, "a😀…"},
		{"日本語", 0, "…"},
	} {
		got := ClipEllipsis(c.s, c.n)
		if got != c.want || !utf8.ValidString(got) {
			t.Errorf("ClipEllipsis(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}

// A text of exactly the limit stays whole; one character more is cut to
// the limit, «…» included.
func TestClipWithin(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"", 3, ""},
		{"abc", 3, "abc"},
		{"abcd", 3, "ab…"},
		{"a cd", 3, "a…"},
		{"ñandú", 5, "ñandú"},
		{"ñandús", 5, "ñand…"},
		{"a😀b", 2, "a…"},
		{"日本語", 1, "…"},
		{"日本語", 0, ""},
	} {
		got := ClipWithin(c.s, c.n)
		if got != c.want || !utf8.ValidString(got) || utf8.RuneCountInString(got) > max(c.n, 0) {
			t.Errorf("ClipWithin(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}
