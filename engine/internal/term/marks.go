// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"unicode/utf8"

	xterm "github.com/gitpod-io/xterm-go"
)

// maxMarks is how many zero-width code points (combining marks, joiners,
// variation selectors) in a row reach the emulator; the rest are dropped.
// xterm-go appends each one to its cell's string (BufferLine.AddCodepointToCell),
// which copies the string every time: "a" followed by 300,000 U+0301 took 7 s
// under the terminal's lock. Real text never stacks more than a few on one
// character, and Unicode's stream-safe format (UAX #15) allows 30 in a row
// for any text at all; 16 keeps every real case and bounds the cost of a cell.
const maxMarks = 16

// widths is xterm-go's own width table, so a code point is zero-width here
// exactly when the emulator would join it to the cell before.
var widths = xterm.NewUnicodeService()

// vtState is where markFilter believes xterm-go's parser is. It only tells
// apart what decides whether a code point is printed: the ground state, an
// escape or control sequence, and a string (OSC, DCS, SOS, PM, APC).
type vtState uint8

const (
	vtGround vtState = iota
	vtEscape
	vtEscapeIntermediate
	vtCSI
	vtOSC
	vtString // DCS, SOS, PM, APC: only ESC, CAN, SUB and ST end them
)

// markFilter drops the zero-width code points of a run beyond maxMarks, on
// the way to the emulator (the viewers get the output as it was).
//
// Third-party defect: in github.com/gitpod-io/xterm-go, pinned in go.mod at
// v0.0.0-20260907130418-dae5128cb6b3, BufferLine.AddCodepointToCell
// appends each combining code point to the cell's string with
// `combined[index] += string(rune(codePoint))`, which copies the whole
// string each time: a run of n marks on one cell costs O(n²), and the
// library has no cap of its own. Not reported upstream. markFilter tracks
// the VT parser's state only to know which code points the emulator would
// join to a cell. What removes it: a cap on the code points of a combined
// cell (or an append that does not copy) in a release this module pins;
// then markFilter, vtState and screen.marks go, and write feeds the
// emulator directly.
//
// A run is
// what follows the last character the emulator printed with a width: escape
// sequences, controls and strings in between do not end it. That may count
// a few marks the emulator would not have joined (after a cursor move), which
// only matters past maxMarks; what it must never do is believe the emulator
// printed a character it did not, so it leaves a sequence only where
// xterm-go's parser surely leaves it too, and a mark inside a sequence still
// counts.
type markFilter struct {
	state vtState
	marks int    // zero-width code points since the last printed character
	held  []byte // the start of a code point cut by the end of the last write
	out   []byte // where a write is copied when something is dropped
}

// filter returns p without the marks over maxMarks. The result may share
// p's array or the filter's, and is valid until the next call. A code point
// cut by the end of p is held back and goes with the next call.
func (f *markFilter) filter(p []byte) []byte {
	if len(f.held) > 0 {
		p = append(append(make([]byte, 0, len(f.held)+len(p)), f.held...), p...)
		f.held = f.held[:0]
	}
	dropped := false
	f.out = f.out[:0]
	last := 0 // the start of what has not been copied to f.out
	for i := 0; i < len(p); {
		c := p[i]
		if f.state == vtGround && c >= 0x20 && c < 0x7f {
			// The common case, plain text: skipped in a tight loop.
			for i++; i < len(p) && p[i] >= 0x20 && p[i] < 0x7f; i++ {
			}
			f.marks = 0
			continue
		}
		if c < utf8.RuneSelf {
			f.control(c)
			i++
			if f.state == vtCSI {
				// Parameters and intermediates, in a tight loop too.
				for i < len(p) && p[i] >= 0x20 && p[i] < 0x40 {
					i++
				}
			}
			continue
		}
		r, n := decodeRune(p[i:])
		if n == 0 {
			f.held = append(f.held, p[i:]...)
			if !dropped {
				return p[:i]
			}
			return append(f.out, p[last:i]...)
		}
		if r == utf8.RuneError && n == 1 {
			// Invalid UTF-8: the emulator's decoder may print it or skip
			// it, so it neither ends a run nor counts.
			i++
			continue
		}
		if !f.keep(r) {
			f.out = append(f.out, p[last:i]...)
			last = i + n
			dropped = true
		}
		i += n
	}
	if !dropped {
		return p
	}
	return append(f.out, p[last:]...)
}

// decodeRune is utf8.DecodeRune with the three-byte form (most of what is
// not ASCII in a terminal: box drawing, CJK, symbols) decoded inline, and n
// = 0 when p is the start of a code point cut by its end.
func decodeRune(p []byte) (r rune, n int) {
	if len(p) >= 3 && p[0]&0xf0 == 0xe0 && p[1]&0xc0 == 0x80 && p[2]&0xc0 == 0x80 {
		r = rune(p[0]&0x0f)<<12 | rune(p[1]&0x3f)<<6 | rune(p[2]&0x3f)
		if r >= 0x800 && (r < 0xd800 || r > 0xdfff) {
			return r, 3
		}
	}
	if !utf8.FullRune(p) {
		return 0, 0
	}
	return utf8.DecodeRune(p)
}

// control follows an ASCII byte through the parser's states (xterm-go's
// VT500 transition table).
func (f *markFilter) control(c byte) {
	switch c {
	case 0x18, 0x1a: // CAN, SUB: abort any sequence
		f.state = vtGround
		return
	case 0x1b:
		f.state = vtEscape
		return
	}
	switch f.state {
	case vtGround:
		if c >= 0x20 && c < 0x7f {
			f.marks = 0 // printed with a width of one
		}
	case vtEscape:
		switch {
		case c == '[':
			f.state = vtCSI
		case c == ']':
			f.state = vtOSC
		case c == 'P' || c == 'X' || c == '^' || c == '_':
			f.state = vtString
		case c >= 0x20 && c < 0x30:
			f.state = vtEscapeIntermediate
		case c >= 0x30 && c < 0x7f:
			f.state = vtGround // dispatched
		}
	case vtEscapeIntermediate:
		if c >= 0x30 && c < 0x7f {
			f.state = vtGround
		}
	case vtCSI:
		if c >= 0x40 && c < 0x7f {
			f.state = vtGround // dispatched, or ignored to the end
		}
	case vtOSC:
		if c == 0x07 {
			f.state = vtGround
		}
	}
}

// keep follows a code point from U+0080 on and reports whether it goes to
// the emulator.
func (f *markFilter) keep(r rune) bool {
	switch {
	case r == 0x9c: // ST
		f.state = vtGround
	case r == 0x9b:
		f.state = vtCSI
	case r == 0x9d:
		f.state = vtOSC
	case r == 0x90 || r == 0x98 || r == 0x9e || r == 0x9f:
		f.state = vtString
	case r < 0xa0:
		// Another C1 control.
	case r == 0xad:
		// The emulator skips a soft hyphen without printing it.
	case widths.Wcwidth(r) == 0:
		f.marks++
		return f.marks <= maxMarks
	case f.state == vtGround:
		f.marks = 0
	}
	return true
}
