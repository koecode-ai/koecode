// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
)

const (
	// OutputTailLines and OutputTailBytes bound the output of a command the
	// chat shows (OutputTail): its last lines.
	OutputTailLines = 40
	OutputTailBytes = 16 << 10
	// outputWindow is how much of the end of an output OutputTail reads
	// at most: far more than OutputTailBytes, so that escape sequences and
	// overwritten progress lines do not leave the tail short.
	outputWindow = 1 << 20
)

// Shown is the output a finished command shows in the chat: the tail of
// what it printed (OutputTail, the one place every provider's output is
// cut) with its exit status; an empty one when c is nil, the provider
// having given none. The live chat and a provider's history both publish
// a command's output with it.
func (c *CommandOutput) Shown() *koewire.ToolOutput {
	if c == nil {
		return &koewire.ToolOutput{Text: ""}
	}
	out := OutputTail(c.Text)
	out.Truncated = out.Truncated || c.Truncated
	if c.ExitCode != nil {
		out.ExitCode = new(*c.ExitCode)
	}
	if c.Signal != "" {
		out.Signal = new(c.Signal)
	}
	return &out
}

// OutputTail is the end of a command's raw output (any size, any bytes) as
// the chat shows it: a ToolOutput's text and truncated, its exit code and
// signal left for the caller. Every provider's output goes through it, so
// the text is the same whatever the agent.
//
// The text is the last OutputTailLines lines, within OutputTailBytes, joined
// by \n (a final line break ends the last line and adds none). Each line is
// what a terminal leaves of it: a \r goes back to the line's start, so only
// what follows the last one stays (a progress bar's last state; \r\n is a
// line break); the escape sequences (CSI, OSC, DCS and the rest of
// ECMA-48's, also as C1 characters) and every control character but \t
// are taken out; a byte that is not UTF-8 becomes U+FFFD, and the
// characters that reorder text (Unicode's bidirectional controls) are
// taken out too. The text is valid UTF-8 with no control character but \n
// and \t.
//
// Truncated is true when part of the output is not in the text: lines
// before the tail, or the start of a line longer than the bound. What a
// line loses to the rules above is not part of its output and does not
// count. Only the last MiB of raw is read, so the work is the same for
// any size, and raw is not copied but for that part.
func OutputTail[T string | []byte](raw T) koewire.ToolOutput {
	end := len(raw)
	if end > 0 && raw[end-1] == '\n' {
		end--
	}
	lo := max(0, end-outputWindow)
	truncated := lo > 0
	// cut is the first byte of the last OutputTailLines lines.
	cut := lo
	for n, pos := 0, end; ; n++ {
		i := lastNewline(raw[lo:pos])
		if i < 0 {
			break
		}
		if n+1 == OutputTailLines {
			cut, truncated = lo+i+1, true
			break
		}
		pos = lo + i
	}
	if cut == lo && lo > 0 {
		cut = partialStart(raw[lo:end]) + lo
	}
	lines := strings.Split(string(raw[cut:end]), "\n")
	if end == 0 {
		lines = nil
	}

	// From the last line back, as many as fit.
	kept := make([]string, 0, len(lines))
	size := 0
	for i := len(lines) - 1; i >= 0; i-- {
		line := cleanLine(lines[i])
		if len(kept) > 0 {
			size++ // the \n before the line after it
		}
		if size+len(line) > OutputTailBytes {
			truncated = true
			if len(kept) == 0 {
				kept = append(kept, lineEnd(line, OutputTailBytes))
			}
			break
		}
		size += len(line)
		kept = append(kept, line)
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return koewire.ToolOutput{Text: strings.Join(kept, "\n"), Truncated: truncated}
}

// lastNewline is the index of the last \n of s, -1 when it has none.
func lastNewline[T string | []byte](s T) int {
	switch v := any(s).(type) {
	case string:
		return strings.LastIndexByte(v, '\n')
	case []byte:
		return bytes.LastIndexByte(v, '\n')
	}
	return -1
}

// partialStart is where to start reading s, the end of a line cut at its
// first byte: the first escape, \r or \n in its first bytes, so that an
// escape sequence cut in two does not show its end; else its first
// character.
func partialStart[T string | []byte](s T) int {
	for i := 0; i < len(s) && i < 4096; i++ {
		if c := s[i]; c == 0x1b || c == '\r' || c == '\n' {
			return i
		}
	}
	i := 0
	for i < len(s) && i < utf8.UTFMax && !utf8.RuneStart(s[i]) {
		i++
	}
	return i
}

// lineEnd is the last n bytes of s at most, from a character's start.
func lineEnd(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// cleanLine is what a terminal shows of a line (OutputTail).
func cleanLine(s string) string {
	s = strings.TrimRight(s, "\r")
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	var b strings.Builder
	b.Grow(len(s))
	invalid := false // the last character written is a replaced byte
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch {
			case c == 0x1b:
				i = skipEscape(s, i+1)
			case c == '\t' || (c >= 0x20 && c != 0x7f):
				b.WriteByte(c)
				invalid = false
				i++
			default:
				i++
			}
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			if !invalid {
				b.WriteRune(utf8.RuneError)
				invalid = true
			}
			i++
			continue
		case r == 0x9b: // CSI
			i = skipCSI(s, i+n)
		case r == 0x90 || r == 0x98 || r == 0x9d || r == 0x9e || r == 0x9f: // DCS, SOS, OSC, PM, APC
			i = skipString(s, i+n)
		case r < 0xa0 || bidiControl(r):
			i += n
		default:
			b.WriteString(s[i : i+n])
			invalid = false
			i += n
		}
	}
	return b.String()
}

// skipEscape is the index after the escape sequence whose ESC is just
// before i: a CSI, a control string, or ESC with its intermediate and final
// bytes. A lone ESC takes nothing more.
func skipEscape(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch c := s[i]; {
	case c == '[':
		return skipCSI(s, i+1)
	case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
		return skipString(s, i+1)
	case c >= 0x20 && c <= 0x2f:
		for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
			i++
		}
		if i < len(s) && s[i] >= 0x30 && s[i] <= 0x7e {
			i++
		}
		return i
	case c >= 0x30 && c <= 0x7e:
		return i + 1
	}
	return i
}

// skipCSI is the index after a control sequence whose parameters start at
// i: parameter and intermediate bytes, then its final byte.
func skipCSI(s string, i int) int {
	for i < len(s) && s[i] >= 0x20 && s[i] <= 0x3f {
		i++
	}
	if i < len(s) && s[i] >= 0x40 && s[i] <= 0x7e {
		i++
	}
	return i
}

// skipString is the index after a control string (OSC, DCS…) that starts
// at i: its terminator is BEL, ESC \ or ST; without one it runs to the end
// of the line.
func skipString(s string, i int) int {
	for ; i < len(s); i++ {
		switch {
		case s[i] == 0x07:
			return i + 1
		case s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\':
			return i + 2
		case s[i] == 0xc2 && i+1 < len(s) && s[i+1] == 0x9c:
			return i + 2
		}
	}
	return i
}

// bidiControl tells whether r is one of Unicode's bidirectional formatting
// characters, which reorder the text around them.
func bidiControl(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}
