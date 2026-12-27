// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import "testing"

// A prompt's control characters would be keys in the agent's terminal:
// only line breaks stay, and a tab becomes spaces.
func TestTypedText(t *testing.T) {
	for in, want := range map[string]string{
		"hola":                          "hola",
		"a\r\nb\rc\nd":                  "a\r\nb\rc\nd",
		"\x1b[31mrojo\x1b[0m":           "[31mrojo[0m",
		"para\x03 ya\x04\x15\x7f\u009b": "para ya",
		"func f() {\n\treturn\n}":       "func f() {\n    return\n}",
		"ñandú 👍🏽\x00":                  "ñandú 👍🏽",
	} {
		if got := TypedText(in); got != want {
			t.Errorf("TypedText(%q) = %q, want %q", in, got, want)
		}
	}
}
