// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package ids

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Clip is s cut to its first n characters (runes), as Swift's
// String.prefix(n): s itself when it is not longer.
func Clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// ClipEllipsis is s when it has at most n characters (runes). Otherwise it
// is its first n characters, without the white space they end in, and «…»:
// n+1 characters at most. Every clip of a text that marks its cut goes
// through it or ClipWithin, so none cuts a character in two.
func ClipEllipsis(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimRightFunc(Clip(s, n), unicode.IsSpace) + "…"
}

// ClipWithin is s when it has at most n characters (runes). Otherwise it is
// at most n characters with the «…» that marks the cut included: its first
// n-1, without the white space they end in, and «…». It is the clip for a
// limit the whole text must keep, so a text of exactly n characters stays
// whole. With n ≤ 0 it is empty.
func ClipWithin(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	return ClipEllipsis(s, n-1)
}
