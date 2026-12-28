// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/term"
)

// maxTypedLine bounds the line followed for one terminal; a longer one is
// not recorded.
const maxTypedLine = 64 << 10

// typedLine follows the keystrokes a client sends to an agent terminal and
// returns the lines it submits with Enter (\r), so they can be recorded as
// typed on that device (their provenance). It understands what a terminal
// sends for editing a line: printable text, Ctrl+J (\n, the CLI's new line
// inside a prompt), backspace, Ctrl-U, Ctrl-C and Escape twice (clear),
// other escape sequences (ignored) and bracketed paste, inside which a
// newline is part of the text and not a submit. It is a best effort: a prompt edited
// with the cursor keys is not followed, and then the agent's prompt hook
// simply finds no origin for it.
type typedLine struct {
	submitted string // prompt waiting for the CLI to acknowledge this line
	keys      term.ClientKeys
	buf       []byte
	overflow  bool
	paste     bool
	esc       []byte // an escape sequence being read, from ESC
}

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// feed takes the next input and returns the lines submitted in it.
func (l *typedLine) feed(data []byte) []string {
	var lines []string
	for _, b := range data {
		if l.esc != nil {
			l.esc = append(l.esc, b)
			if l.escapeDone() {
				switch string(l.esc) {
				case pasteStart:
					l.paste = true
				case pasteEnd:
					l.paste = false
				case "\x1b\x1b":
					// Escape twice empties the CLI's input box.
					l.reset()
				}
				l.esc = nil
			}
			continue
		}
		switch {
		case b == 0x1b:
			l.esc = []byte{b}
		case b == '\n':
			// Ctrl+J: the CLI's new line inside a prompt, not a submit.
			l.add('\n')
		case b == '\r':
			if l.paste {
				l.add('\n')
				continue
			}
			if line := strings.TrimSpace(string(l.buf)); line != "" && !l.overflow {
				lines = append(lines, line)
			}
			l.reset()
		case b == 0x7f || b == 0x08:
			if _, n := utf8.DecodeLastRune(l.buf); n > 0 {
				l.buf = l.buf[:len(l.buf)-n]
			}
		case b == 0x15 || b == 0x03:
			l.reset()
		case b == '\t' || b >= 0x20:
			l.add(b)
		}
	}
	return lines
}

// pending reports whether a line is being typed: text not submitted yet.
func (l *typedLine) pending() bool {
	return !l.keys.DoubleEscape() && (len(l.buf) > 0 || l.overflow)
}

// escapeDone reports whether l.esc holds a whole escape sequence: CSI
// (ESC [ … final byte), SS3 (ESC O x), or ESC and one character (Alt).
func (l *typedLine) escapeDone() bool {
	e := l.esc
	if len(e) < 2 {
		return false
	}
	switch e[1] {
	case '[':
		if len(e) < 3 {
			return false
		}
		last := e[len(e)-1]
		return (last >= 0x40 && last <= 0x7e) || len(e) > 32
	case 'O':
		return len(e) >= 3
	default:
		return true
	}
}

func (l *typedLine) add(b byte) {
	if len(l.buf) >= maxTypedLine {
		l.overflow = true
		return
	}
	l.buf = append(l.buf, b)
}

func (l *typedLine) reset() {
	l.buf = l.buf[:0]
	l.overflow = false
}

// maxShapeParts bounds the parts inputShape names.
const maxShapeParts = 12

// inputShape describes what a client typed without its text, for the log:
// runs of text by their length, the editing keys by name, and escape
// sequences as they are (CSI with its parameters, which are numbers; OSC,
// DCS and APC by their introducer and, for an OSC, its number).
func inputShape(data []byte) string {
	var parts []string
	add := func(p string) { parts = append(parts, p) }
	for i := 0; i < len(data) && len(parts) < maxShapeParts; {
		b := data[i]
		switch {
		case b == 0x1b:
			n, part := escapeShape(data[i:])
			add(part)
			i += n
			continue
		case b == '\r':
			add("enter")
		case b == '\n':
			add("newline")
		case b == 0x7f || b == 0x08:
			add("backspace")
		case b == '\t':
			add("tab")
		case b < 0x20:
			add(fmt.Sprintf("ctrl-%c", b+'@'))
		default:
			j := i
			for j < len(data) && (data[j] >= 0x20 && data[j] != 0x7f || data[j] >= 0x80) {
				j++
			}
			add(fmt.Sprintf("text(%d)", j-i))
			i = j
			continue
		}
		i++
	}
	if len(parts) == maxShapeParts {
		add("…")
	}
	return strings.Join(parts, " ")
}

// escapeShape is the length and the description of the escape sequence data
// starts with (data[0] is ESC).
func escapeShape(data []byte) (int, string) {
	if len(data) < 2 {
		return len(data), "ESC"
	}
	switch data[1] {
	case '[':
		i := 2
		for i < len(data) && data[i] >= 0x20 && data[i] <= 0x3f {
			i++
		}
		if i < len(data) && data[i] >= 0x40 && data[i] <= 0x7e {
			i++
		}
		return i, "CSI " + strconv.QuoteToASCII(string(data[2:i]))
	case ']', 'P', '_':
		end := len(data)
		for i := 2; i < len(data); i++ {
			if data[i] == 0x07 {
				end = i + 1
				break
			}
			if data[i] == 0x1b && i+1 < len(data) && data[i+1] == '\\' {
				end = i + 2
				break
			}
		}
		name := map[byte]string{']': "OSC", 'P': "DCS", '_': "APC"}[data[1]]
		if data[1] == ']' {
			j := 2
			for j < end && data[j] >= '0' && data[j] <= '9' {
				j++
			}
			name += " " + string(data[2:j])
		}
		return end, name
	}
	return 2, "ESC " + strconv.QuoteToASCII(string(data[1:2]))
}
