// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MaxSessionName is the most runes a session's name has.
const MaxSessionName = 80

// The ways a name is refused (CheckName).
var (
	ErrNameTooLong  = errors.New("session: a session's name has at most 80 characters")
	ErrNameControls = errors.New("session: a session's name is one line, without control characters")
	ErrNameMarks    = errors.New("session: a session's name cannot contain ⟦ ⟧ 〚 〛 nor start with [KoeCode")
	ErrNameReserved = errors.New("session: the name Koe is reserved for Koe")
)

// engineTagStart is a name opening with the engine's tag, in any case and
// spacing.
var engineTagStart = regexp.MustCompile(`(?i)^\[\s*koecode`)

// CheckName is nil when name (trimmed) may be a session's: one line, no
// control or format characters, none of the data mark's brackets, not
// opening with [KoeCode, at most MaxSessionName runes and, unless
// orchestrator, not Koe's (IsKoeName). Other agents read names in the
// engine's own texts: a name must not pass for the engine nor for Koe.
func CheckName(name string, orchestrator bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrNoSessionName
	}
	if utf8.RuneCountInString(name) > MaxSessionName {
		return ErrNameTooLong
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ErrNameControls
		}
	}
	if strings.ContainsAny(name, "⟦⟧〚〛") || engineTagStart.MatchString(name) {
		return ErrNameMarks
	}
	if !orchestrator && IsKoeName(name) {
		return ErrNameReserved
	}
	return nil
}

// IsKoeName tells whether name reads as Koe's: compared by its letters and
// digits alone, case folded, compatibility forms and the Cyrillic and Greek
// look-alikes of k, o and e taken as those letters («K.O.E», «Kое»).
func IsKoeName(name string) bool {
	var b strings.Builder
	for _, r := range norm.NFKC.String(name) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		r = unicode.ToLower(r)
		if l, ok := koeLookalikes[r]; ok {
			r = l
		}
		b.WriteRune(r)
	}
	return b.String() == "koe"
}

// koeLookalikes are the letters that look like k, o or e.
var koeLookalikes = map[rune]rune{
	'к': 'k', 'κ': 'k', 'ķ': 'k', 'ќ': 'k',
	'о': 'o', 'ο': 'o', 'ө': 'o', 'օ': 'o', '0': 'o', 'ö': 'o', 'ó': 'o', 'ò': 'o', 'ô': 'o',
	'е': 'e', 'ε': 'e', 'ё': 'e', 'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e', 'є': 'e',
}

// folderName is the name of a session created without one: its folder's,
// made a valid name (CheckName) when the folder's is not.
func folderName(base string) string {
	if CheckName(base, false) == nil {
		return base
	}
	name := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
			return ' '
		case strings.ContainsRune("⟦⟧〚〛", r):
			return -1
		}
		return r
	}, base)
	name = strings.Join(strings.Fields(name), " ")
	name = engineTagStart.ReplaceAllStringFunc(name, func(m string) string { return strings.TrimPrefix(m, "[") })
	if utf8.RuneCountInString(name) > MaxSessionName {
		name = string([]rune(name)[:MaxSessionName])
	}
	if IsKoeName(name) {
		name += " (folder)"
	}
	if CheckName(name, false) != nil {
		return "session"
	}
	return name
}

// IsNameError tells whether err is a name CheckName refused.
func IsNameError(err error) bool {
	return errors.Is(err, ErrNameTooLong) || errors.Is(err, ErrNameControls) ||
		errors.Is(err, ErrNameMarks) || errors.Is(err, ErrNameReserved)
}
