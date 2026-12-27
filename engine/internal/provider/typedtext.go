// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"strings"
	"unicode"
)

// typedTab is what a tab becomes in a typed prompt.
const typedTab = "    "

// TypedText is text as it can be typed into an agent's terminal, where a
// control character is a key: Escape interrupts a turn, Ctrl+C clears the
// input box, Ctrl+D ends the CLI, Tab completes. The control characters
// that are not line breaks are dropped, and a tab becomes spaces; line
// breaks are the provider's to type. The engine compares the prompts it
// typed with the ones the agent reports, so it compares them as typed
// (provenance.Hash).
func TypedText(text string) string {
	if strings.IndexFunc(text, notTyped) < 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		switch {
		case r == '\t':
			b.WriteString(typedTab)
		case !notTyped(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// notTyped tells whether r cannot be typed as it is: a control character
// (C0, DEL, C1) other than a line break.
func notTyped(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\r'
}
