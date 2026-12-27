// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"strconv"

	xterm "github.com/gitpod-io/xterm-go"
)

// The dump is the engine's only terminal serializer: what Subscribe and
// EventResync hand a viewer. Written to an empty terminal of the terminal's
// size it gives, cell by cell, the same screen, followed by the state that
// changes what comes next or what the client sends:
//
//  1. the main screen's history rows in order (up to DefaultScrollback); rows
//     continued by a soft wrap are joined into one logical line, so a client
//     of another width wraps them again at its own;
//  2. the main screen;
//  3. when it is active, the alternate screen and what it shows;
//  4. origin mode, the scroll region (DECSTBM), the cursor position, the
//     current SGR, insert and wraparound modes, the cursor's visibility;
//  5. the modes that change what the client sends: application cursor keys
//     (DECCKM), application keypad (DECKPAM), bracketed paste (2004), mouse
//     tracking (9, 1000, 1002, 1003) and its encoding (1006, 1016), focus
//     reports (1004).
//
// An empty terminal gives an empty dump. gitpod-io/xterm-go's SerializeAddon
// is not used: it gets screens with SGR 22 and colored blank rows wrong.
//
// A dump sent to a client must fit in a frame (dumpWithin): the oldest
// history lines are left out until it fits, and in the extreme case (a
// screen alone larger than the frame) the top rows of the screen too.
//
// Known limitations: the dump does not carry the character sets (G0–G3,
// DEC special graphics selected with ESC ( 0), the cursor saved with DECSC,
// the tab stops or OSC 8 hyperlinks. A client that joins while a program
// relies on one of them sees it as a new terminal would until the program
// sets it again.

// sgrReset ends a row whose attributes are not the default ones, so the
// line feed after it does not scroll in a row of its background.
const sgrReset = "\x1b[0m"

// cutKind is what a dump that starts at a cut needs written before it.
type cutKind uint8

const (
	cutLine  cutKind = iota // a history line: nothing
	cutMain                 // a row of the main screen: the cursor on it
	cutAlt                  // a row of the alternate screen: 1049, the cursor on it
	cutState                // the modes after the screens: 1049 if active
)

// dumpCut is a place where a dump can start and still give the screen from
// there on: the start of a history line or of a screen row, or the modes.
type dumpCut struct {
	off  int
	kind cutKind
	y    int // the screen row of cutMain and cutAlt
}

// prefix is what a dump starting at c writes first.
func (c dumpCut) prefix(alt bool) []byte {
	switch c.kind {
	case cutMain:
		return appendCUP(nil, c.y, 0)
	case cutAlt:
		return appendCUP([]byte("\x1b[?1049h"), c.y, 0)
	case cutState:
		if alt {
			return []byte("\x1b[?1049h")
		}
	}
	return nil
}

// dumpWithin is the dump in at most limit bytes (the whole one when limit
// is not positive): it starts at the first cut from which what follows,
// with the cut's prefix, fits. The history lines left out are the oldest;
// only when the screens and modes alone do not fit are the top rows of the
// screen left out too (they show blank), and as a last resort the dump is
// only the modes. It never ends a client's terminal in another state than
// the whole dump would, but for the rows it leaves out.
func dumpWithin(s *screen, limit int) []byte {
	out, cuts := dumpCuts(s)
	if limit <= 0 || len(out) <= limit {
		return out
	}
	alt := s.t.IsAltBufferActive()
	for i, c := range cuts {
		p := c.prefix(alt)
		if len(p)+len(out)-c.off <= limit || i == len(cuts)-1 {
			// A new array: the whole dump, larger than a frame, is not
			// kept alive by the part that is sent.
			return append(append(make([]byte, 0, len(p)+len(out)-c.off), p...), out[c.off:]...)
		}
	}
	return nil // not reached: the modes are always a cut
}

func dumpCuts(s *screen) (out []byte, cuts []dumpCut) {
	t := s.t
	normal := t.NormalBuffer()
	cols, rows := t.Cols(), t.Rows()
	alt := t.IsAltBufferActive()
	cell := s.cell

	// History: compacted rows, then the rows still in cells. A history that
	// starts in the middle of a line (its start fell off the cap) starts at
	// the next whole line.
	rowsOut := 0
	sep := func(wrapped bool) bool {
		if rowsOut == 0 && wrapped {
			return false
		}
		if rowsOut > 0 && !wrapped {
			out = append(out, '\r', '\n')
		}
		if !wrapped {
			cuts = append(cuts, dumpCut{off: len(out), kind: cutLine})
		}
		rowsOut++
		return true
	}
	for _, r := range s.history {
		if sep(r.wrapped) {
			out = append(out, r.ansi...)
		}
	}
	for i := range normal.YBase {
		line := normal.Lines.Get(i)
		if sep(line.IsWrapped) {
			out = appendRow(out, line, cols, normal.Lines.Get(i+1).IsWrapped, cell)
		}
	}
	// The main screen. With history before it every row is written, so the
	// screen ends on the last row; without, the rows after the last one that
	// shows something are left out.
	last := rows - 1
	if rowsOut == 0 {
		last = lastShown(normal, rows, cell)
	}
	for y := 0; y <= last; y++ {
		line := normal.Lines.Get(normal.YBase + y)
		if rowsOut > 0 && !line.IsWrapped {
			out = append(out, '\r', '\n')
		}
		cuts = append(cuts, dumpCut{off: len(out), kind: cutMain, y: y})
		rowsOut++
		next := y+1 < rows && normal.Lines.Get(normal.YBase+y+1).IsWrapped
		out = appendRow(out, line, cols, next, cell)
	}

	if alt {
		// The cursor of the main screen, which leaving the alternate one
		// restores (1049 saves it on entering).
		out = appendCUP(out, normal.Y, min(normal.X, cols-1))
		out = append(out, "\x1b[?1049h\x1b[H"...)
		b := t.AltBuffer()
		last := lastShown(b, rows, cell)
		for y := 0; y <= last; y++ {
			if y > 0 {
				out = append(out, '\r', '\n')
			}
			cuts = append(cuts, dumpCut{off: len(out), kind: cutAlt, y: y})
			next := y+1 < rows && b.Lines.Get(b.YBase+y+1).IsWrapped
			out = appendRow(out, b.Lines.Get(b.YBase+y), cols, next, cell)
		}
	}

	b := t.Buffer()
	modes := t.DecPrivateModes()
	attrs := t.CurAttrData()
	if len(out) == 0 && b.X == 0 && b.Y == 0 && b.ScrollTop == 0 && b.ScrollBottom == rows-1 &&
		!t.IsCursorHidden() && attrs.IsAttributeDefault() && modesDefault(modes) && !t.Modes().InsertMode {
		return nil, nil
	}
	cuts = append(cuts, dumpCut{off: len(out), kind: cutState})

	if modes.Origin {
		out = append(out, "\x1b[?6h"...)
	}
	if b.ScrollTop != 0 || b.ScrollBottom != rows-1 {
		out = append(out, "\x1b["...)
		out = strconv.AppendInt(out, int64(b.ScrollTop+1), 10)
		out = append(out, ';')
		out = strconv.AppendInt(out, int64(b.ScrollBottom+1), 10)
		out = append(out, 'r')
	}
	out = appendCursor(out, b, cols, modes.Origin, cell)
	if !attrs.IsAttributeDefault() {
		out = appendSGR(out, &attrs)
	}
	if t.Modes().InsertMode {
		out = append(out, "\x1b[4h"...)
	}
	if !modes.Wraparound {
		out = append(out, "\x1b[?7l"...)
	}
	if t.IsCursorHidden() {
		out = append(out, "\x1b[?25l"...)
	}
	if modes.ApplicationCursorKeys {
		out = append(out, "\x1b[?1h"...)
	}
	if modes.ApplicationKeypad {
		out = append(out, "\x1b="...)
	}
	if modes.BracketedPasteMode {
		out = append(out, "\x1b[?2004h"...)
	}
	if modes.SendFocus {
		out = append(out, "\x1b[?1004h"...)
	}
	switch modes.MouseTrackingMode {
	case "X10":
		out = append(out, "\x1b[?9h"...)
	case "VT200":
		out = append(out, "\x1b[?1000h"...)
	case "DRAG":
		out = append(out, "\x1b[?1002h"...)
	case "ANY":
		out = append(out, "\x1b[?1003h"...)
	}
	switch modes.MouseEncoding {
	case "SGR":
		out = append(out, "\x1b[?1006h"...)
	case "SGR_PIXELS":
		out = append(out, "\x1b[?1016h"...)
	}
	return out, cuts
}

// modesDefault reports whether the modes the dump writes are as in a new
// terminal (the mouse modes start empty and read NONE and DEFAULT once reset).
func modesDefault(m xterm.DecPrivateModes) bool {
	return !m.ApplicationCursorKeys && !m.ApplicationKeypad && !m.BracketedPasteMode && !m.SendFocus && !m.Origin && m.Wraparound &&
		(m.MouseTrackingMode == "" || m.MouseTrackingMode == "NONE") && (m.MouseEncoding == "" || m.MouseEncoding == "DEFAULT")
}

// appendCursor positions the cursor. A cursor past the last column (a
// character was written there and the next one wraps) is put back by writing
// that character again.
func appendCursor(out []byte, b *xterm.Buffer, cols int, origin bool, cell *xterm.CellData) []byte {
	top := 0
	if origin {
		top = b.ScrollTop
	}
	if b.X < cols {
		return appendCUP(out, b.Y-top, b.X)
	}
	line := b.Lines.Get(b.YBase + b.Y)
	x := cols - 1
	if x > 0 && line.GetWidth(x) == 0 {
		x-- // the right half of a wide character
	}
	out = appendCUP(out, b.Y-top, x)
	line.LoadCell(x, cell)
	out = appendSGR(out, &cell.AttributeData)
	out = appendCell(out, cell, x, cols)
	return append(out, sgrReset...)
}

func appendCUP(out []byte, y, x int) []byte {
	out = append(out, "\x1b["...)
	out = strconv.AppendInt(out, int64(y+1), 10)
	out = append(out, ';')
	out = strconv.AppendInt(out, int64(x+1), 10)
	return append(out, 'H')
}

// lastShown is the last screen row of b that shows something (-1 when none
// does): a character, or a cell whose attributes are not the default ones.
func lastShown(b *xterm.Buffer, rows int, cell *xterm.CellData) int {
	for y := rows - 1; y >= 0; y-- {
		line := b.Lines.Get(b.YBase + y)
		if line.IsWrapped || rowEnd(line, line.Len, cell) > 0 {
			return y
		}
	}
	return -1
}

// rowEnd is how many cells of line, from the left, the dump writes: up to the
// last one that holds a character or has attributes that are not the
// default ones.
func rowEnd(line *xterm.BufferLine, cols int, cell *xterm.CellData) int {
	for x := min(cols, line.Len) - 1; x >= 0; x-- {
		line.LoadCell(x, cell)
		if cell.Content&xterm.ContentHasContentMask != 0 || !cell.IsAttributeDefault() {
			return x + 1
		}
	}
	return 0
}

// erasedFlags are the attribute bits an erase leaves in a blank cell: only
// the background color (xterm.js's eraseAttrData).
const erasedFlags = ^(xterm.AttrCMMask | xterm.AttrRGBMask)

// appendRow writes one row from a default SGR state and leaves the state
// default again. When the next row continues it (soft wrap) the row is
// written to its last column, so writing the next one wraps there too.
// Blank cells in the middle become spaces; a blank run at the end with only a
// background is written as an erase (EL), as the program most likely did,
// when it reaches the last column: a run that ends before it (the terminal
// was widened since) is written as spaces, or the erase would paint the new
// columns too. The row never takes more than cols columns: a wide character
// cut by the right edge (the alternate screen is not reflowed on narrowing)
// is written as a blank, as an emulator does when one does not fit.
func appendRow(out []byte, line *xterm.BufferLine, cols int, nextWrapped bool, cell *xterm.CellData) []byte {
	width := cols
	cols = min(cols, line.Len)
	end := rowEnd(line, cols, cell)
	tail := end // the cells from tail on are written with one EL
	if nextWrapped {
		end = cols
		tail = cols
	} else if end > 0 {
		line.LoadCell(end-1, cell)
		if cell.Content&xterm.ContentHasContentMask == 0 && cell.Fg == 0 && cell.Bg&erasedFlags == 0 {
			bg := cell.Bg
			tail = end - 1
			for tail > 0 {
				line.LoadCell(tail-1, cell)
				if cell.Content&xterm.ContentHasContentMask != 0 || cell.Fg != 0 || cell.Bg != bg {
					break
				}
				tail--
			}
			if end < width {
				tail = end // ends before the edge: spaces, not an erase
			}
		}
	}
	var cur xterm.AttributeData
	for x := 0; x < tail; x++ {
		line.LoadCell(x, cell)
		w := cell.GetWidth()
		if w == 0 {
			continue // the right half of a wide character
		}
		if !sameAttrs(&cur, &cell.AttributeData) {
			out = appendSGR(out, &cell.AttributeData)
			cur = cell.AttributeData
		}
		out = appendCell(out, cell, x, cols)
	}
	if tail < end {
		line.LoadCell(tail, cell)
		if !sameAttrs(&cur, &cell.AttributeData) {
			out = appendSGR(out, &cell.AttributeData)
			cur = cell.AttributeData
		}
		out = append(out, "\x1b[K"...)
	}
	if !cur.IsAttributeDefault() {
		out = append(out, sgrReset...)
	}
	return out
}

// appendCell writes the cell at column x of a row of cols columns: what it
// holds, or a blank when it is a wide character whose right half falls past
// the last column.
func appendCell(out []byte, cell *xterm.CellData, x, cols int) []byte {
	if cell.GetWidth() > 1 && x+cell.GetWidth() > cols {
		return append(out, ' ')
	}
	return appendChars(out, cell)
}

// appendChars writes what a cell holds; a blank cell is a space.
func appendChars(out []byte, cell *xterm.CellData) []byte {
	if cell.Content&xterm.ContentIsCombinedMask != 0 {
		return append(out, cell.CombinedData...)
	}
	cp := cell.Content & xterm.ContentCodepointMask
	if cp == 0 {
		return append(out, ' ')
	}
	if cp < 0x80 {
		return append(out, byte(cp))
	}
	return append(out, string(rune(cp))...)
}

func sameAttrs(a, b *xterm.AttributeData) bool {
	if a.Fg != b.Fg || a.Bg != b.Bg {
		return false
	}
	return extOf(a) == extOf(b)
}

// extOf is the extended attributes (underline style and color) of a.
func extOf(a *xterm.AttributeData) uint32 {
	if a.Bg&xterm.BgFlagHasExtended == 0 || a.Extended == nil {
		return 0
	}
	return a.Extended.Ext()
}

// appendSGR sets the attributes a, from a reset.
func appendSGR(out []byte, a *xterm.AttributeData) []byte {
	out = append(out, "\x1b[0"...)
	if a.Fg&xterm.FgFlagBold != 0 {
		out = append(out, ";1"...)
	}
	if a.Bg&xterm.BgFlagDim != 0 {
		out = append(out, ";2"...)
	}
	if a.Bg&xterm.BgFlagItalic != 0 {
		out = append(out, ";3"...)
	}
	if style := underlineStyle(a); style > 1 {
		out = append(out, ";4:"...)
		out = strconv.AppendInt(out, int64(style), 10)
	} else if a.Fg&xterm.FgFlagUnderline != 0 {
		out = append(out, ";4"...)
	}
	if a.Fg&xterm.FgFlagBlink != 0 {
		out = append(out, ";5"...)
	}
	if a.Fg&xterm.FgFlagInverse != 0 {
		out = append(out, ";7"...)
	}
	if a.Fg&xterm.FgFlagInvisible != 0 {
		out = append(out, ";8"...)
	}
	if a.Fg&xterm.FgFlagStrikethrough != 0 {
		out = append(out, ";9"...)
	}
	if a.Bg&xterm.BgFlagOverline != 0 {
		out = append(out, ";53"...)
	}
	out = appendColor(out, a.Fg, 30, 90, 38)
	out = appendColor(out, a.Bg, 40, 100, 48)
	if a.Bg&xterm.BgFlagHasExtended != 0 && a.Extended != nil {
		switch c := a.Extended.UnderlineColor(); c & xterm.AttrCMMask {
		case xterm.AttrCMP16, xterm.AttrCMP256:
			out = append(out, ";58;5;"...)
			out = strconv.AppendInt(out, int64(c&xterm.AttrPColorMask), 10)
		case xterm.AttrCMRGB:
			out = appendRGB(append(out, ";58;2;"...), c)
		}
	}
	return append(out, 'm')
}

func underlineStyle(a *xterm.AttributeData) xterm.UnderlineStyle {
	if a.Bg&xterm.BgFlagHasExtended == 0 || a.Extended == nil {
		return 0
	}
	return a.Extended.UnderlineStyle()
}

// appendColor writes the color held in v (a fg or bg word): the 16-color
// palette as base+n or bright+n-8, 256 colors as ext;5;n, RGB as ext;2;r;g;b.
func appendColor(out []byte, v uint32, base, bright, ext int) []byte {
	switch v & xterm.AttrCMMask {
	case xterm.AttrCMP16:
		n := int(v & xterm.AttrPColorMask)
		out = append(out, ';')
		if n < 8 {
			return strconv.AppendInt(out, int64(base+n), 10)
		}
		return strconv.AppendInt(out, int64(bright+n-8), 10)
	case xterm.AttrCMP256:
		out = append(out, ';')
		out = strconv.AppendInt(out, int64(ext), 10)
		out = append(out, ";5;"...)
		return strconv.AppendInt(out, int64(v&xterm.AttrPColorMask), 10)
	case xterm.AttrCMRGB:
		out = append(out, ';')
		out = strconv.AppendInt(out, int64(ext), 10)
		return appendRGB(append(out, ";2;"...), v)
	}
	return out
}

func appendRGB(out []byte, v uint32) []byte {
	out = strconv.AppendInt(out, int64(v>>xterm.AttrRedShift&0xff), 10)
	out = append(out, ';')
	out = strconv.AppendInt(out, int64(v>>xterm.AttrGreenShift&0xff), 10)
	out = append(out, ';')
	return strconv.AppendInt(out, int64(v&0xff), 10)
}
