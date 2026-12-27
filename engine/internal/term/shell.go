// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"errors"
	"strings"
	"unicode"
)

// AfterProfile is what UserCommand sets once the user's profile ran, so
// that neither the profile nor macOS's path_helper undoes it.
type AfterProfile struct {
	// Env are NAME=value pairs, each exported as given; a pair whose name
	// is not a variable's name is skipped.
	Env []string
	// PathPrepend are folders put first in PATH, in order.
	PathPrepend []string
}

// SingleQuote wraps s in POSIX single quotes for a shell line, each quote
// inside closing the quoted text, escaped, and opening it again.
func SingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// validEnvName: letters, digits and underscores, not starting with a digit.
func validEnvName(name string) bool {
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		return false
	}
	for _, c := range name {
		if c != '_' && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// PastedFiles is what a terminal sends its program when the files at paths
// are dropped on it: each path as one word of the system's shell
// (droppedPath), a space between two, and each one a bracketed paste of its
// own when the program asked for them, as an agent takes a paste that is one
// image's path for the image.
func (t *Terminal) PastedFiles(paths []string) ([]byte, error) {
	start, end := "", ""
	if bracketed, _ := t.PasteMode(); bracketed {
		start, end = "\x1b[200~", "\x1b[201~"
	}
	words := make([]string, len(paths))
	for i, path := range paths {
		// No quoting makes a control character safe to type.
		if path == "" || strings.ContainsFunc(path, unicode.IsControl) {
			return nil, errors.New("term: a path that cannot be typed")
		}
		words[i] = start + droppedPath(path) + end
	}
	return []byte(strings.Join(words, " ")), nil
}

// plainPath reports whether r means itself to every shell.
func plainPath(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("/._-+:", r)
}
