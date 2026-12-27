// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"
	"strings"
	"testing"
)

func TestTypedLine(t *testing.T) {
	cases := []struct {
		name   string
		inputs []string
		want   []string
	}{
		{"one line", []string{"hola\r"}, []string{"hola"}},
		{"key by key", []string{"h", "o", "l", "a", "\r"}, []string{"hola"}},
		{"two lines at once", []string{"uno\rdos\r"}, []string{"uno", "dos"}},
		// Ctrl+J is the CLI's new line inside a prompt, not a submit.
		{"ctrl-j is a new line", []string{"uno\ndos", "\r"}, []string{"uno\ndos"}},
		{"escape twice clears", []string{"basura\x1b\x1bbien\r"}, []string{"bien"}},
		{"backspace by rune", []string{"añox\x7f\x7f\x7fño\r"}, []string{"año"}},
		{"ctrl-u and ctrl-c clear", []string{"basura\x15bien\r", "otra\x03\r"}, []string{"bien"}},
		{"arrow keys ignored", []string{"ab\x1b[D\x1bOAc\r"}, []string{"abc"}},
		{"escape split across messages", []string{"x\x1b[", "1;5", "Cy\r"}, []string{"xy"}},
		{"bracketed paste keeps newlines", []string{"\x1b[200~uno\ndos\x1b[201~\r"}, []string{"uno\ndos"}},
		{"empty lines are not prompts", []string{"\r", "   \r"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var l typedLine
			var got []string
			for _, in := range tc.inputs {
				got = append(got, l.feed([]byte(in))...)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("lines %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTypedLineTooLong(t *testing.T) {
	var l typedLine
	if got := l.feed([]byte(strings.Repeat("x", maxTypedLine+10) + "\r")); len(got) != 0 {
		t.Fatalf("a line over the limit was recorded (%d bytes)", len(got[0]))
	}
	if got := l.feed([]byte("corta\r")); !slices.Equal(got, []string{"corta"}) {
		t.Fatalf("after an overflow: %q", got)
	}
}

// inputShape names what a client typed without its text: the log says
// what opened a session's typing window, never what the user wrote.
func TestInputShape(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"hola mundo\r", "text(10) enter"},
		{"\x1b[I", `CSI "I"`},
		{"\x1b[12;40R", `CSI "12;40R"`},
		{"\x1b]7501;?\x07\x1bP>|SwiftTerm\x1b\\", "OSC 7501 DCS"},
		{"\x1b[200~secreto\x1b[201~", `CSI "200~" text(7) CSI "201~"`},
		{"ñ\x7f\x03\x1bb", `text(2) backspace ctrl-C ESC "b"`},
	} {
		if got := inputShape([]byte(c.in)); got != c.want {
			t.Errorf("inputShape(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := inputShape([]byte(strings.Repeat("a\r", 20))); !strings.HasSuffix(got, "…") || strings.Count(got, " ") != maxShapeParts {
		t.Errorf("a long input: %q", got)
	}
}
