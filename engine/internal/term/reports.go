// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"strings"
)

// A client's terminal emulator writes to the PTY things nobody typed: its
// reports. It answers the program's queries (device attributes, a mode's
// state, its version, its colours) and tells it of the focus when focus
// reports are on, also each time DECSET 1004 is set again, as it is by
// every dump (dump.go) a viewer gets on subscribing and on repainting.
// Each viewer's emulator sends them, whether it drives or only watches.
// They reach the program as anything else written, but they are not the
// user typing: they take no driver role (Viewer.Input), and the session
// layer does not take them for a line typed in its terminal.

// IsReport reports whether data is made only of terminal reports: focus
// in or out (CSI I, CSI O); a CSI whose parameters start with a private
// marker, ? or > (the answers to DA1, DA2, DECRQM, DSR with ?, the kitty
// keyboard flags, the colour scheme); and a whole OSC, DCS or APC string
// (colour answers, XTVERSION, DECRQSS, XTGETTCAP); and the window reports
// that answer XTWINOPS (CSI 4;h;w t, CSI 6;h;w t, CSI 8;rows;cols t…),
// which Claude Code asks for at start (CSI 16 t, the cell size). No key,
// paste or mouse event is one of them: keys use no private marker and no
// key ends in t, a paste is bracketed by CSI 200~ and CSI 201~, and SGR
// mouse reports use <. A cursor position
// report (CSI row;col R) is left out, as it reads the same as a function
// key with modifiers; a viewer's emulator only sends one when the program
// asks.
func IsReport(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	for len(data) > 0 {
		n := reportLen(data)
		if n <= 0 {
			return false
		}
		data = data[n:]
	}
	return true
}

// ClientKeys follows one input stream across writes. The PTY still gets
// the original bytes. Mouse events can take the driver role, so only this
// typing check, not IsReport, skips them.
type ClientKeys struct {
	prefix []byte
}

// Pending means a possible report has reached the PTY only in part.
func (c *ClientKeys) Pending() bool { return len(c.prefix) != 0 }

// Feed returns only the bytes that may edit the input box.
func (c *ClientKeys) Feed(data []byte) []byte {
	return c.feed(data, false)
}

// LineKeys omits an isolated Escape before a report. Otherwise removing
// the report would join Escape to the next character as an Alt shortcut.
func (c *ClientKeys) LineKeys(data []byte) []byte {
	return c.feed(data, true)
}

// LoneEscape may be a key or the start of a split report.
func (c *ClientKeys) LoneEscape() bool { return len(c.prefix) == 1 }

// DoubleEscape lets the line tracker show a cleared line immediately
// without discarding the draft until the second Escape is unambiguous.
func (c *ClientKeys) DoubleEscape() bool { return string(c.prefix) == "\x1b\x1b" }

func (c *ClientKeys) feed(data []byte, line bool) []byte {
	if c.Pending() {
		data = append(c.prefix, data...)
		c.prefix = nil
	}
	var keys []byte
	for len(data) > 0 {
		i := bytes.IndexByte(data, 0x1b)
		if i < 0 {
			if keys == nil {
				return data
			}
			return append(keys, data...)
		}
		keys = append(keys, data[:i]...)
		data = data[i:]
		// The second Escape may start a report, even when it is
		// the last byte in this write. Resolve the pair together.
		pair := len(data) > 1 && data[1] == 0x1b
		candidate := data
		if pair {
			candidate = data[1:]
			if !line {
				keys = append(keys, 0x1b)
				data = candidate
				continue
			}
		}
		n := reportLen(candidate)
		if n == 0 {
			n = mouseLen(candidate)
		}
		// Bound unfinished control strings from an untrusted client.
		if n < 0 && len(data) <= 4096 {
			c.prefix = bytes.Clone(data)
			break
		}
		if n <= 0 {
			n = 1
			if pair {
				n++
			}
			keys = append(keys, data[:n]...)
		} else if pair {
			n++
		}
		data = data[n:]
	}
	return keys
}

// Both length functions return -1 for a possible prefix, 0 for keys.
func mouseLen(b []byte) int {
	if len(b) < 3 || b[1] != '[' {
		return 0
	}
	switch b[2] {
	case 'M': // Default X10/VT200: button and two coordinates, offset by 32.
		for i := 3; i < 6; i++ {
			if i == len(b) {
				return -1
			}
			if b[i] < 32 || (i > 3 && b[i] == 32) {
				return 0
			}
		}
		return 6
	case '<': // SGR and SGR pixels: Cb ; Cx ; Cy M (or m on release).
		i := 3
		for field := 0; field < 3; field++ {
			start := i
			for i < len(b) && b[i] >= '0' && b[i] <= '9' {
				i++
			}
			if i == len(b) {
				return -1
			}
			if i == start {
				return 0
			}
			if field == 2 && (b[i] == 'M' || b[i] == 'm') {
				return i + 1
			}
			if b[i] != ';' {
				return 0
			}
			i++
		}
	}
	return 0
}

func reportLen(b []byte) int {
	if b[0] != 0x1b {
		return 0
	}
	if len(b) == 1 || len(b) == 2 && b[1] == '[' {
		return -1
	}
	switch b[1] {
	case '[':
		if b[2] == 'I' || b[2] == 'O' {
			return 3
		}
		if b[2] != '?' && b[2] != '>' {
			return windowReportLen(b)
		}
		i := 3
		for i < len(b) && b[i] >= 0x30 && b[i] <= 0x3f { // parameters
			i++
		}
		for i < len(b) && b[i] >= 0x20 && b[i] <= 0x2f { // intermediates
			i++
		}
		if i == len(b) {
			return -1
		}
		if b[i] >= 0x40 && b[i] <= 0x7e { // final
			return i + 1
		}
	case ']', 'P', '_':
		// Up to its string terminator, ESC \, or BEL for an OSC.
		for i := 2; i < len(b); i++ {
			switch {
			case b[i] == 0x07 && b[1] == ']':
				return i + 1
			case b[i] == 0x1b:
				if i+1 == len(b) {
					return -1
				}
				if b[i+1] == '\\' {
					return i + 2
				}
				return 0
			}
		}
		return -1
	}
	return 0
}

// windowReportLen is the length of the XTWINOPS answer b starts with (CSI
// Ps ; … t with Ps one of the codes of a report: 1 or 2, the window's
// state; 3, its position; 4, 5 and 6, sizes in pixels; 8 and 9, sizes in
// characters), 0 when it does not start with one.
func windowReportLen(b []byte) int {
	i := 2
	for i < len(b) && (b[i] >= '0' && b[i] <= '9' || b[i] == ';') {
		i++
	}
	if i == 2 || i < len(b) && b[i] != 't' {
		return 0
	}
	code, _, _ := strings.Cut(string(b[2:i]), ";")
	switch code {
	case "1", "2", "3", "4", "5", "6", "8", "9":
		if i == len(b) {
			return -1
		}
		return i + 1
	}
	return 0
}
