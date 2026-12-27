// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import "testing"

func TestUnwrapPasted(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"<pasted_content id=\"a1b2\">\nbody\nlines\n</pasted_content id=\"a1b2\">", "body\nlines"},
		{"before\n\n<pasted_content id=\"a1b2\">\nbody\n</pasted_content id=\"a1b2\">\n\nafter", "beforebodyafter"},
		// Several blocks, as a long prompt arrives in pieces.
		{"<pasted_content id=\"0001\">\none\n</pasted_content id=\"0001\">\n<pasted_content id=\"0002\">\ntwo\n</pasted_content id=\"0002\">", "onetwo"},
		// Mismatched id, upper-case hex or no closing tag: left as is.
		{"<pasted_content id=\"a1b2\">\nx\n</pasted_content id=\"ffff\">", "<pasted_content id=\"a1b2\">\nx\n</pasted_content id=\"ffff\">"},
		{"<pasted_content id=\"A1B2\">\nx\n</pasted_content id=\"A1B2\">", "<pasted_content id=\"A1B2\">\nx\n</pasted_content id=\"A1B2\">"},
		{"<pasted_content id=\"a1b2\">\nunterminated", "<pasted_content id=\"a1b2\">\nunterminated"},
		// Empty body.
		{"<pasted_content id=\"a1b2\">\n\n</pasted_content id=\"a1b2\">", ""},
	}
	for _, c := range cases {
		if got := UnwrapPasted(c.in); got != c.want {
			t.Errorf("UnwrapPasted(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A wrapped prompt is the text typed whatever line breaks each has beside
// the wrappers, and no other text: not one with a line break more or less
// elsewhere, another word, a part missing, more text or the parts in
// another order.
func TestPastedAs(t *testing.T) {
	const prompt = "one\ntwo\n\n<pasted_content id=\"a1b2\">\nthree\n\nfour\n</pasted_content id=\"a1b2\">\n\nfive\n\n<pasted_content id=\"0001\">\nsix\n\n</pasted_content id=\"0001\">"
	typed := pastedAs(prompt)
	if typed == nil {
		t.Fatal("the prompt reads as not wrapped")
	}
	for text, want := range map[string]bool{
		"one\ntwothree\n\nfourfivesix":           true,
		"one\ntwo\nthree\n\nfour\n\nfive\nsix":   true,
		"one\ntwo\nthree\n\nfour\n\nfive\nsix.":  false,
		"one\ntwo\nthree\nfour\n\nfive\nsix":     false,
		"one two\nthree\n\nfour\n\nfive\nsix":    false,
		"one\n\ntwo\nthree\n\nfour\n\nfive\nsix": false,
		"one\ntwo \nthree\n\nfour\n\nfive\nsix":  false,
		"one\ntwo\nthree\n\nfour\n\nsix":         false,
		"one\ntwo\nthree\n\nfour\n\nfive\n":      false,
		"three\n\nfour\none\ntwo\nfive\nsix":     false,
		"":                                       false,
	} {
		if got := typed(text); got != want {
			t.Errorf("typed(%q) = %v, want %v", text, got, want)
		}
	}
	// The whitespace around the whole text is not compared, also inside a
	// block.
	if typed := pastedAs("\n\n<pasted_content id=\"a1b2\">\n  body\n</pasted_content id=\"a1b2\">\n\n rest \n"); !typed("body rest") || !typed("body\n rest") {
		t.Error("the whitespace around the text is compared")
	}
	for _, text := range []string{"plain text", "<pasted_content id=\"a1b2\">\nunterminated"} {
		if pastedAs(text) != nil {
			t.Errorf("%q reads as wrapped", text)
		}
	}
}
