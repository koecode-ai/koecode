// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"fmt"
	"log/slog"

	xterm "github.com/gitpod-io/xterm-go"
)

// DefaultScrollback is how many history rows a terminal keeps.
const DefaultScrollback = 10_000

// hotRows is how many of the newest history rows stay as emulator cells.
// Older rows no longer change and are kept serialised: a history row in
// cells costs ~1.6 KiB at 120 columns, its ANSI a tenth.
const hotRows = 256

// compactBatch is how many rows over hotRows wait before they are compacted
// together: compacting reallocates the emulator's line list.
const compactBatch = 512

// maxHistoryBytes bounds the compacted history's ANSI: past it the oldest
// rows are dropped, however few the history has. A row's ANSI grows with
// its columns and with every change of attributes, so the row cap alone
// does not bound the memory: a truecolor background and foreground on every
// cell of 10,000×120 took 42 MiB, 10,000×1000 colored by word 33 MiB. The
// history of the benchmark (10,000×120, a color per word) takes about 2 MiB
// and is kept whole.
const maxHistoryBytes = 4 << 20

// screen is a terminal's VT emulator: what the terminal shows, kept up to date
// with its output, and its history. Its dump is what a viewer gets on
// subscribing. It is not safe for concurrent use; Terminal guards it.
type screen struct {
	t          *xterm.Terminal
	cols, rows int
	max        int       // history rows kept
	history    []histRow // compacted history rows, oldest first
	histBytes  int       // the ANSI of history, at most maxHistoryBytes
	cell       *xterm.CellData
	scratch    []byte // where a row is serialised before it is copied
	marks      markFilter
	log        *slog.Logger
}

// histRow is a history row kept serialised.
type histRow struct {
	ansi    []byte
	wrapped bool // continues the previous row (soft wrap)
}

func newScreen(cols, rows, scrollback int, log *slog.Logger) *screen {
	if scrollback <= 0 {
		scrollback = DefaultScrollback
	}
	if log == nil {
		log = slog.Default()
	}
	s := &screen{cols: cols, rows: rows, max: scrollback, cell: xterm.NewCellData(), log: log}
	s.t = s.newEmulator()
	return s
}

func (s *screen) newEmulator() *xterm.Terminal {
	// Replies to queries (DA, DSR) come out of OnData, which is left
	// unconnected: the driving client's terminal already answers them.
	return xterm.New(xterm.WithCols(s.cols), xterm.WithRows(s.rows), xterm.WithScrollback(s.max))
}

// guard runs fn on the emulator; a panic in the library is logged and the
// emulator restarted empty instead of taking the engine down.
//
// Third-party defect: github.com/gitpod-io/xterm-go, pinned in go.mod at
// v0.0.0-20260907130418-dae5128cb6b3 (upstream's latest commit in
// November 2026), panics on some inputs it should take. The known one is
// Buffer.reflowSmaller's «index out of range [-1]» when a narrowed
// buffer's reflowed lines exceed its capacity:
// https://github.com/gitpod-io/xterm-go/issues/61 (open). resize compacts
// the history before narrowing to dodge it, but the library is a port of
// xterm.js that a program's output drives at will, so other panics of the
// same kind are expected.
//
// This catch-all recover is kept on purpose, by the user's decision,
// until the defect is fixed upstream or in a fork: the input is any
// program's output, and one bad sequence must cost that terminal's
// screen, never the engine with every session in it. The panic is logged
// with the operation, never hidden. What removes it: a release of xterm-go
// (or a fork) whose Write and Resize do not panic on any input, #61
// fixed, and a fuzz test of write/resize over that release; then guard
// becomes a plain call.
func (s *screen) guard(what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("terminal emulator failed, restarted empty", "op", what, "panic", fmt.Sprint(r))
			s.history, s.histBytes = nil, 0
			s.t = s.newEmulator()
		}
	}()
	fn()
}

// write feeds output to the emulator, without the combining marks it could
// not take (markFilter).
func (s *screen) write(p []byte) {
	p = s.marks.filter(p)
	s.guard("write", func() {
		_, _ = s.t.Write(p)
		if s.t.NormalBuffer().YBase > hotRows+compactBatch {
			s.compact(hotRows)
		}
		s.trim()
	})
}

// scrollOut moves the screen's rows, down to the cursor's, into the
// history, and leaves the screen blank with the cursor home: what it
// showed stays above what comes next, whatever that paints. It scrolls,
// as so many new lines would, from the bottom row.
func (s *screen) scrollOut() {
	b := s.t.NormalBuffer()
	n := b.Y
	if b.X > 0 {
		n++
	}
	if n == 0 {
		return
	}
	s.write([]byte(fmt.Sprintf("\x1b[%d;1H%s\x1b[H", s.rows, bytes.Repeat([]byte("\n"), n))))
}

// trim drops the oldest compacted rows over the history caps: rows (max)
// and bytes (maxHistoryBytes).
func (s *screen) trim() {
	over := max(min(len(s.history)+s.t.NormalBuffer().YBase-s.max, len(s.history)), 0)
	for _, r := range s.history[:over] {
		s.histBytes -= len(r.ansi)
	}
	for over < len(s.history) && s.histBytes > maxHistoryBytes {
		s.histBytes -= len(s.history[over].ansi)
		over++
	}
	if over == 0 {
		return
	}
	clear(s.history[:over])
	s.history = s.history[over:]
}

// resize sets the emulator's size. Narrowing reflows the history rows in
// cells, which panics when they no longer fit in the line list
// (https://github.com/gitpod-io/xterm-go/issues/61, see guard): every
// history row is compacted first.
func (s *screen) resize(cols, rows int) {
	if cols == s.cols && rows == s.rows {
		return
	}
	s.guard("resize", func() {
		if cols < s.cols {
			s.compact(0)
		}
		s.cols, s.rows = cols, rows
		s.t.Resize(cols, rows)
		if s.t.NormalBuffer().YBase > hotRows+compactBatch {
			s.compact(hotRows)
		}
		s.trim()
	})
}

// compact serialises the history rows of the main screen but the newest keep,
// moves them out of the emulator and trims the history to max rows.
func (s *screen) compact(keep int) {
	b := s.t.NormalBuffer()
	n := b.YBase - keep
	if n <= 0 {
		return
	}
	for i := range n {
		line := b.Lines.Get(i)
		next := b.Lines.Get(i + 1).IsWrapped
		s.scratch = appendRow(s.scratch[:0], line, s.t.Cols(), next, s.cell)
		s.history = append(s.history, histRow{ansi: bytes.Clone(s.scratch), wrapped: line.IsWrapped})
		s.histBytes += len(s.scratch)
	}
	b.Lines.TrimStart(n)
	b.YBase -= n
	b.YDisp = max(0, b.YDisp-n)
	// Third-party defect: xterm-go's CircularList.TrimStart (pinned in
	// go.mod at v0.0.0-20260907130418-dae5128cb6b3) only moves its start
	// index, so the trimmed rows stay referenced by the list's array until
	// the list wraps around over them, and the GC cannot free them. Not
	// reported upstream. SetMaxLength copies the live rows into a new array
	// when the length changes, so going to m+1 and back drops the old one.
	// What removes it: a TrimStart that clears the slots it drops (sets
	// them to the zero value) in a release this module pins; then these
	// three lines go.
	m := b.Lines.MaxLength()
	b.Lines.SetMaxLength(m + 1)
	b.Lines.SetMaxLength(m)
	s.trim()
	if cap(s.history)-len(s.history) < compactBatch {
		// Rows were dropped from the front: start a new array so the old
		// one, with its dropped part, can be freed.
		s.history = append(make([]histRow, 0, len(s.history)+2*compactBatch), s.history...)
	}
}

// dump re-serialises what the emulator shows as ANSI: written to an empty
// terminal of the same size it gives the same screen. See dump in dump.go.
func (s *screen) dump() []byte { return s.dumpWithin(0) }

// dumpWithin is dump in at most limit bytes, without the oldest history
// lines that do not fit (no limit when it is not positive). See dumpWithin
// in dump.go.
func (s *screen) dumpWithin(limit int) []byte {
	var out []byte
	s.guard("dump", func() { out = dumpWithin(s, limit) })
	return out
}

// text is the screen's rows as plain text, trailing spaces removed; faint
// (dim) cells, as a CLI's placeholders and hints, read as spaces.
func (s *screen) text() []string { return s.plainRows(false) }

// For diagnostics include history and dim output and undo soft wrapping
// before redaction. A value may straddle several terminal rows.
func (s *screen) plainRows(history bool) []string {
	var rows []string
	s.guard("text", func() {
		b := s.t.Buffer()
		cell := s.cell
		start := b.YBase
		if history {
			start = 0
		}
		var sb bytes.Buffer
		for y := start; y < b.YBase+s.t.Rows(); y++ {
			line := b.Lines.Get(y)
			if line == nil {
				rows = append(rows, "")
				continue
			}
			for x := 0; x < line.Len; x++ {
				line.LoadCell(x, cell)
				if cell.GetWidth() == 0 {
					continue
				}
				ch := cell.GetChars()
				if ch == "" || (!history && cell.IsDim() != 0) {
					ch = " "
				}
				sb.WriteString(ch)
			}
			if history && y+1 < b.YBase+s.t.Rows() && b.Lines.Get(y+1).IsWrapped {
				continue
			}
			rows = append(rows, string(bytes.TrimRight(sb.Bytes(), " ")))
			sb.Reset()
		}
	})
	return rows
}
