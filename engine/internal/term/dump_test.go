// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	xterm "github.com/gitpod-io/xterm-go"
)

// The screen test of the dump: a recording is written at 120×40, a driver
// resizes to 60×30, and the dump replayed in a clean 60×30 emulator shows
// the same screen, cell by cell (text, width, attributes), with the same
// cursor, screen, modes and history.

const (
	viewCols, viewRows = 60, 30
	readChunk          = readBuffer // one PTY read, as the pump feeds it
)

var recordingNames = []string{"tui.vt", "long.vt.gz", "progress.vt"}

// feed writes data in PTY-sized chunks.
func feed(s *screen, data []byte) {
	for len(data) > 0 {
		n := min(readChunk, len(data))
		s.write(data[:n])
		data = data[n:]
	}
}

// cellKey is a screen cell normalised so two emulators can be compared: a
// blank cell and a space look the same.
type cellKey struct {
	text   string
	width  int
	fg, bg uint32
	ext    uint32
}

// state is everything about a screen the dump must reproduce.
type state struct {
	cells      [][]cellKey
	x, y       int
	alt        bool
	hidden     bool
	top, bot   int
	attrs      cellKey
	modes      xterm.DecPrivateModes
	insert     bool
	normalX    int
	normalY    int
	normalRows []string // the main screen's text, when the alternate is active
}

func screenState(s *screen) state {
	t := s.t
	b := t.Buffer()
	c := xterm.NewCellData()
	st := state{x: b.X, y: b.Y, alt: t.IsAltBufferActive(), hidden: t.IsCursorHidden(), top: b.ScrollTop, bot: b.ScrollBottom, modes: t.DecPrivateModes(), insert: t.Modes().InsertMode}
	a := t.CurAttrData()
	st.attrs = cellKey{fg: a.Fg, bg: a.Bg, ext: extOf(&a)}
	for y := range t.Rows() {
		line := b.Lines.Get(b.YBase + y)
		row := make([]cellKey, t.Cols())
		for x := range row {
			line.LoadCell(x, c)
			k := cellKey{text: c.GetChars(), width: c.GetWidth(), fg: c.Fg, bg: c.Bg, ext: extOf(&c.AttributeData)}
			if k.text == "" && k.width == 1 {
				k.text = " "
			}
			if k.width == 0 {
				k.fg, k.bg, k.ext = 0, 0, 0 // the right half of a wide character
			}
			if k.width > 1 && x+k.width > len(row) {
				// A wide character cut by the right edge (a narrowed
				// alternate screen) cannot be drawn: a clean emulator
				// shows a blank there.
				k.text, k.width = " ", 1
			}
			row[x] = k
		}
		st.cells = append(st.cells, row)
	}
	if st.alt {
		n := t.NormalBuffer()
		st.normalX, st.normalY = n.X, n.Y
		for y := range t.Rows() {
			st.normalRows = append(st.normalRows, rowText(n.Lines.Get(n.YBase+y), t.Cols(), c))
		}
	}
	return st
}

// rowText is the text a row of cols columns shows, without trailing blanks. A
// wide character cut by the right edge shows as a blank, as in screenState.
func rowText(line *xterm.BufferLine, cols int, c *xterm.CellData) string {
	var b strings.Builder
	for x := range min(cols, line.Len) {
		line.LoadCell(x, c)
		switch w := c.GetWidth(); {
		case w == 0:
		case w > 1 && x+w > cols, c.GetChars() == "":
			b.WriteByte(' ')
		default:
			b.WriteString(c.GetChars())
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// diffStates lists how two screens differ (empty when they do not).
func diffStates(want, got state) []string {
	var out []string
	if len(want.cells) != len(got.cells) || len(want.cells[0]) != len(got.cells[0]) {
		return []string{fmt.Sprintf("size %dx%d ≠ %dx%d", len(want.cells[0]), len(want.cells), len(got.cells[0]), len(got.cells))}
	}
	cells := 0
	for y := range want.cells {
		for x := range want.cells[y] {
			if want.cells[y][x] != got.cells[y][x] {
				if cells < 5 {
					out = append(out, fmt.Sprintf("cell (%d,%d) %+v ≠ %+v", x, y, want.cells[y][x], got.cells[y][x]))
				}
				cells++
			}
		}
	}
	if cells > 0 {
		out = append(out, fmt.Sprintf("%d cells differ", cells))
	}
	if want.x != got.x || want.y != got.y {
		out = append(out, fmt.Sprintf("cursor (%d,%d) ≠ (%d,%d)", want.x, want.y, got.x, got.y))
	}
	for _, f := range []struct {
		name string
		a, b any
	}{
		{"alternate screen", want.alt, got.alt},
		{"cursor hidden", want.hidden, got.hidden},
		{"scroll region", [2]int{want.top, want.bot}, [2]int{got.top, got.bot}},
		{"SGR", want.attrs, got.attrs},
		{"modes", want.modes, got.modes},
		{"insert mode", want.insert, got.insert},
		{"main cursor", [2]int{want.normalX, want.normalY}, [2]int{got.normalX, got.normalY}},
		{"main screen", strings.Join(want.normalRows, "\n"), strings.Join(got.normalRows, "\n")},
	} {
		if fmt.Sprint(f.a) != fmt.Sprint(f.b) {
			out = append(out, fmt.Sprintf("%s %v ≠ %v", f.name, f.a, f.b))
		}
	}
	return out
}

var csiRE = regexp.MustCompile("\x1b\\[[0-9;:?]*[A-Za-z]")

// historyLines is the main screen's history as logical lines (soft-wrapped
// rows joined), oldest first, without trailing blanks.
func historyLines(s *screen) []string {
	var out []string
	add := func(text string, wrapped bool) {
		if wrapped && len(out) > 0 {
			out[len(out)-1] += text
			return
		}
		out = append(out, text)
	}
	for _, r := range s.history {
		add(csiRE.ReplaceAllString(string(r.ansi), ""), r.wrapped)
	}
	b := s.t.NormalBuffer()
	c := xterm.NewCellData()
	for i := range b.YBase {
		line := b.Lines.Get(i)
		text := line.TranslateToString(false, 0, -1)
		// A wide character that did not fit at the end of a row wrapped to
		// the next one and left a blank cell behind: padding of that width,
		// not part of the line.
		if next := b.Lines.Get(i + 1); next.IsWrapped && next.GetWidth(0) == 2 && line.Len > 0 {
			if line.LoadCell(line.Len-1, c); c.GetChars() == "" {
				text = strings.TrimSuffix(text, " ")
			}
		}
		add(text, line.IsWrapped)
	}
	for i := range out {
		out[i] = strings.TrimRight(out[i], " ")
	}
	return out
}

// replay writes a dump to a clean emulator of the given size. Its history
// holds more rows than the terminal's: a narrower client wraps the same
// lines into more rows.
func replay(dump []byte, cols, rows int) *screen {
	r := newScreen(cols, rows, 10*DefaultScrollback, nil)
	feed(r, dump)
	return r
}

func TestDumpScreenMatchesRecordings(t *testing.T) {
	for _, name := range recordingNames {
		t.Run(name, func(t *testing.T) {
			s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
			feed(s, readRecording(t, name))
			s.resize(viewCols, viewRows)
			r := replay(s.dump(), viewCols, viewRows)
			if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
				t.Fatalf("the dump replayed at %dx%d shows another screen:\n%s", viewCols, viewRows, strings.Join(diff, "\n"))
			}
			want, got := historyLines(s), historyLines(r)
			if len(want) != len(got) {
				t.Fatalf("history: %d lines ≠ %d", len(want), len(got))
			}
			for i := range want {
				if want[i] != got[i] {
					t.Fatalf("history line %d:\n%q\n≠\n%q", i, want[i], got[i])
				}
			}
		})
	}
}

// The same recordings without resizing: the dump at the terminal's own size.
func TestDumpScreenAtTheSameSize(t *testing.T) {
	for _, name := range recordingNames {
		t.Run(name, func(t *testing.T) {
			s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
			feed(s, readRecording(t, name))
			r := replay(s.dump(), recordingCols, recordingRows)
			if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
				t.Fatalf("the dump replayed shows another screen:\n%s", strings.Join(diff, "\n"))
			}
		})
	}
}

// checkDumpAt resizes a terminal that was written at 120×40 to cols×rows and
// checks that its dump, replayed in a clean emulator of that size, shows the
// same screen and history.
func checkDumpAt(t *testing.T, data []byte, cols, rows int) {
	t.Helper()
	s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
	feed(s, data)
	s.resize(cols, rows)
	r := replay(s.dump(), cols, rows)
	if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
		t.Fatalf("the dump replayed at %dx%d shows another screen:\n%s", cols, rows, strings.Join(diff, "\n"))
	}
	want, got := historyLines(s), historyLines(r)
	if len(want) != len(got) {
		t.Fatalf("%dx%d history: %d lines ≠ %d", cols, rows, len(want), len(got))
	}
	for i := range want {
		if want[i] != got[i] {
			t.Fatalf("%dx%d history line %d:\n%q\n≠\n%q", cols, rows, i, want[i], got[i])
		}
	}
}

// A narrower driver is the usual iPhone case, and a wider one a Mac window:
// the dump holds at every width, not only at 60×30.
func TestDumpScreenAtOtherSizes(t *testing.T) {
	type size struct{ cols, rows int }
	widen := []size{{121, 40}, {140, 45}, {200, 50}}
	sizes := map[string][]size{
		// Every width from 20 to 119: where a wide character or a box
		// border falls changes with each one.
		"tui.vt":      nil,
		"progress.vt": nil,
		// The long recording is slow to feed: a sample of widths.
		"long.vt.gz": {{20, 30}, {33, 30}, {47, 30}, {80, 24}, {119, 30}},
	}
	for w := 20; w < recordingCols; w++ {
		sizes["tui.vt"] = append(sizes["tui.vt"], size{w, 30})
		sizes["progress.vt"] = append(sizes["progress.vt"], size{w, 30})
	}
	for _, name := range recordingNames {
		data := readRecording(t, name)
		for _, sz := range append(sizes[name], widen...) {
			t.Run(fmt.Sprintf("%s/%dx%d", name, sz.cols, sz.rows), func(t *testing.T) {
				t.Parallel()
				checkDumpAt(t, data, sz.cols, sz.rows)
			})
		}
	}
}

// A wide character whose right half falls past the edge of a narrowed
// alternate screen (it is not reflowed) is a blank in the dump: written
// whole it would wrap and push every row after it down.
func TestDumpOfAWideCharacterCutByTheEdge(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  string
	}{
		{"mid screen", "\x1b[?1049h\x1b[H0123456789日本\r\nnext line"},
		{"pending wrap", "\x1b[?1049h\x1b[H0123456789日"},
		{"with a background", "\x1b[?1049h\x1b[H0123456789\x1b[44m日\x1b[0m\r\nnext line"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScreen(12, 5, 0, nil)
			feed(s, []byte(tc.out))
			s.resize(11, 5)
			r := replay(s.dump(), 11, 5)
			if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
				t.Fatalf("dump %q:\n%s", s.dump(), strings.Join(diff, "\n"))
			}
			if got := r.t.Buffer().Lines.Get(1).TranslateToString(true, 0, -1); strings.HasPrefix(got, "日") {
				t.Fatalf("the wide character wrapped to the next row: %q", got)
			}
		})
	}
}

// A row whose background run was erased to the edge (EL) keeps that run
// where it ended after the terminal is widened: the dump does not paint the
// new columns.
func TestDumpOfABackgroundAfterWidening(t *testing.T) {
	for _, out := range []string{
		"abc\x1b[44m\x1b[K\x1b[0m\r\nde",
		"\x1b[?1049h\x1b[Hxy\x1b[41m\x1b[K\x1b[0m",
	} {
		s := newScreen(20, 5, 0, nil)
		feed(s, []byte(out))
		s.resize(30, 6)
		d := s.dump()
		r := replay(d, 30, 6)
		if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
			t.Fatalf("%q: dump %q:\n%s", out, d, strings.Join(diff, "\n"))
		}
	}
	// At its own width the erase is kept.
	s := newScreen(20, 5, 0, nil)
	feed(s, []byte("abc\x1b[44m\x1b[K\x1b[0m"))
	if d := s.dump(); !strings.Contains(string(d), "\x1b[K") {
		t.Fatalf("dump %q does not erase to the edge", d)
	}
}

var lineNumber = regexp.MustCompile(`^(\d{6}) `)

func TestDumpHistoryInOrder(t *testing.T) {
	s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
	feed(s, readRecording(t, "long.vt.gz"))
	if n := s.historyLen(); n != DefaultScrollback {
		t.Fatalf("history has %d rows, want %d", n, DefaultScrollback)
	}
	if len(s.history) == 0 {
		t.Fatal("no history row was compacted")
	}
	s.resize(viewCols, viewRows)
	r := replay(s.dump(), viewCols, viewRows)
	lines := historyLines(r)
	// Every line of the history is a whole numbered line, in order, and
	// the screen goes on from the last one.
	prev := 0
	for i, l := range lines {
		m := lineNumber.FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("history line %d is not a whole line: %q", i, l)
		}
		n, _ := strconv.Atoi(m[1])
		if prev > 0 && n != prev+1 {
			t.Fatalf("history line %d is %06d after %06d", i, n, prev)
		}
		prev = n
	}
	b := r.t.Buffer()
	first := b.Lines.Get(b.YBase).TranslateToString(true, 0, -1)
	if m := lineNumber.FindStringSubmatch(first); m == nil || m[1] != fmt.Sprintf("%06d", prev+1) {
		t.Fatalf("the screen starts with %q after line %06d", first, prev)
	}
	// 10,000 rows at 120 columns, from the end of the output.
	if longLines-prev > recordingRows+DefaultScrollback || prev < longLines-recordingRows-DefaultScrollback/2 {
		t.Fatalf("history ends at line %d of %d", prev, longLines)
	}
}

func TestDumpOfAnEmptyTerminalIsEmpty(t *testing.T) {
	s := newScreen(80, 24, 0, nil)
	if d := s.dump(); len(d) != 0 {
		t.Fatalf("dump = %q, want empty", d)
	}
	s.resize(60, 30)
	if d := s.dump(); len(d) != 0 {
		t.Fatalf("dump after resize = %q, want empty", d)
	}
}

func TestDumpModesAndCursor(t *testing.T) {
	s := newScreen(40, 10, 0, nil)
	feed(s, []byte("$ \x1b[?1h\x1b=\x1b[?2004h\x1b[?1003h\x1b[?1006h\x1b[?1004h\x1b[?25l\x1b[3;8r\x1b[5;7H\x1b[1;38;5;200;48;2;1;2;3m"))
	r := replay(s.dump(), 40, 10)
	if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
		t.Fatalf("modes and cursor not reproduced:\n%s", strings.Join(diff, "\n"))
	}
	// A cursor waiting to wrap at the last column.
	s = newScreen(10, 3, 0, nil)
	feed(s, []byte("0123456789"))
	r = replay(s.dump(), 10, 3)
	feed(s, []byte("X"))
	feed(r, []byte("X"))
	if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
		t.Fatalf("pending wrap not reproduced:\n%s", strings.Join(diff, "\n"))
	}
}

// A shell that just printed its prompt: the dump is the prompt once, with the
// cursor after it (edge case: no duplicated prompt).
func TestDumpOfAFreshPrompt(t *testing.T) {
	s := newScreen(80, 24, 0, nil)
	feed(s, []byte("\x1b[1muser@host\x1b[0m:~$ "))
	d := string(s.dump())
	if strings.Count(d, "user@host") != 1 {
		t.Fatalf("dump %q has the prompt %d times", d, strings.Count(d, "user@host"))
	}
	if strings.Contains(d, "\n") {
		t.Fatalf("dump %q writes rows below the prompt", d)
	}
	r := replay([]byte(d), 80, 24)
	if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
		t.Fatalf("prompt not reproduced:\n%s", strings.Join(diff, "\n"))
	}
}

// A panic in the emulator restarts it empty instead of taking the engine down.
func TestScreenSurvivesAnEmulatorPanic(t *testing.T) {
	s := newScreen(80, 24, 0, nil)
	feed(s, []byte("before"))
	s.guard("test", func() { panic("boom") })
	if d := s.dump(); len(d) != 0 {
		t.Fatalf("dump after the restart = %q", d)
	}
	feed(s, []byte("after"))
	if !strings.Contains(string(s.dump()), "after") {
		t.Fatal("the restarted emulator takes no output")
	}
}

// Through a real PTY: a TUI written at 120×40, a viewer that subscribes as
// the driver at 60×30. The dump it gets, replayed in a clean 60×30
// emulator, shows the terminal's screen, and the output events after it
// keep it equal.
func TestSubscribeDumpsTheScreenAtTheDriversSize(t *testing.T) {
	needsSh(t)
	path, err := filepath.Abs(filepath.Join("testdata", "tui.vt"))
	if err != nil {
		t.Fatal(err)
	}
	rec := readRecording(t, "tui.vt")
	term, err := StartTerminal(SlotAgent, Spec{
		Path:  "/bin/sh",
		Args:  []string{"-c", `cat "$1"; IFS= read -r x; printf '\033[0mNEXT %s\r\n' "$x"; sleep 60`, "sh", path},
		Cols:  recordingCols,
		Rows:  recordingRows,
		Grace: 500 * time.Millisecond,
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	end := rec[len(rec)-40:]
	deadline := time.Now().Add(eventTimeout)
	for !bytes.HasSuffix(term.Scrollback(), end) {
		if time.Now().After(deadline) {
			t.Fatal("the recording was not written")
		}
		time.Sleep(10 * time.Millisecond)
	}

	v, dump := subscribe(t, term, SubscribeOptions{ID: "phone", Cols: viewCols, Rows: viewRows, Drive: true})
	if c, r := term.Size(); c != viewCols || r != viewRows {
		t.Fatalf("size %dx%d after the driver subscribed", c, r)
	}
	r := replay(dump, viewCols, viewRows)
	terminalState := func() state {
		term.mu.Lock()
		defer term.mu.Unlock()
		return screenState(term.screen)
	}
	if diff := diffStates(terminalState(), screenState(r)); len(diff) > 0 {
		t.Fatalf("the dump shows another screen:\n%s", strings.Join(diff, "\n"))
	}

	if err := term.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for !strings.Contains(out.String(), "NEXT go") {
		ev := next(t, v)
		switch ev.Kind {
		case EventOutput:
			out.Write(ev.Data)
			feed(r, ev.Data)
		case EventDriver:
		default:
			t.Fatalf("unexpected event %d", ev.Kind)
		}
	}
	if strings.Contains(out.String(), "Permission") {
		t.Fatal("the output after the dump repeats it")
	}
	if diff := diffStates(terminalState(), screenState(r)); len(diff) > 0 {
		t.Fatalf("the output after the dump does not continue it:\n%s", strings.Join(diff, "\n"))
	}
}

// screenText is the text of a screen's rows.
func screenText(s *screen) string {
	b := s.t.Buffer()
	var rows []string
	for y := range s.t.Rows() {
		rows = append(rows, strings.TrimRight(b.Lines.Get(b.YBase+y).TranslateToString(true, 0, -1), " "))
	}
	return strings.Join(rows, "\n")
}

// A shell that just started and printed its prompt, joined by a driver of
// another size: the viewer shows the prompt once, also after what the shell
// writes when its size changes (edge case: no duplicated prompt).
func TestDumpOfAJustStartedShell(t *testing.T) {
	needsSh(t)
	const prompt = "koe-prompt> "
	term, err := StartTerminal(SlotShell, Spec{
		Path:  "/bin/sh",
		Args:  []string{"-i"},
		Env:   append(os.Environ(), "PS1="+prompt, "ENV=", "HISTFILE=/dev/null"),
		Grace: 500 * time.Millisecond,
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	deadline := time.Now().Add(eventTimeout)
	for !strings.Contains(string(term.Scrollback()), prompt) {
		if time.Now().After(deadline) {
			t.Fatalf("no prompt: %q", term.Scrollback())
		}
		time.Sleep(10 * time.Millisecond)
	}
	v, dump := subscribe(t, term, SubscribeOptions{ID: "phone", Cols: viewCols, Rows: viewRows, Drive: true})
	if n := strings.Count(string(dump), prompt); n != 1 {
		t.Fatalf("the dump has the prompt %d times: %q", n, dump)
	}
	r := replay(dump, viewCols, viewRows)
	// Whatever the shell writes on the new size follows the dump.
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	for {
		ev, err := v.Next(ctx)
		if err != nil {
			break
		}
		if ev.Kind == EventOutput {
			feed(r, ev.Data)
		}
	}
	term.mu.Lock()
	want := screenState(term.screen)
	wantText := screenText(term.screen)
	term.mu.Unlock()
	if diff := diffStates(want, screenState(r)); len(diff) > 0 {
		t.Fatalf("the viewer shows another screen:\n%s", strings.Join(diff, "\n"))
	}
	if n := strings.Count(screenText(r), strings.TrimSpace(prompt)); n != 1 {
		t.Fatalf("the viewer shows the prompt %d times:\n%s\n(terminal:\n%s)", n, screenText(r), wantText)
	}
}

// A dump cut to a frame (dumpWithin) leaves out the oldest history lines:
// replayed, it shows the same screen, and its history is the newest lines of
// the whole dump's, whole.
func TestDumpWithinKeepsTheScreenAndTheNewestHistory(t *testing.T) {
	for _, name := range recordingNames {
		t.Run(name, func(t *testing.T) {
			s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
			feed(s, readRecording(t, name))
			s.resize(viewCols, viewRows)
			whole, cuts := dumpCuts(s)
			// What the screens and modes take: the dump from the main
			// screen's first row on, with its prefix.
			screens := 0
			for _, c := range cuts {
				if c.kind == cutMain {
					screens = len(c.prefix(false)) + len(whole) - c.off
					break
				}
			}
			for _, limit := range []int{len(whole), (len(whole) + screens) / 2, screens + 300, screens} {
				d := s.dumpWithin(limit)
				if len(d) > limit {
					t.Fatalf("limit %d: dump of %d bytes", limit, len(d))
				}
				if limit == len(whole) && !bytes.Equal(d, whole) {
					t.Fatalf("a dump that fits is not the whole dump")
				}
				r := replay(d, viewCols, viewRows)
				if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
					t.Fatalf("limit %d: the dump replayed shows another screen:\n%s", limit, strings.Join(diff, "\n"))
				}
				want, got := historyLines(s), historyLines(r)
				if len(got) > len(want) {
					t.Fatalf("limit %d: %d history lines, more than the %d of the whole", limit, len(got), len(want))
				}
				want = want[len(want)-len(got):]
				for i := range got {
					if want[i] != got[i] {
						t.Fatalf("limit %d: history line %d:\n%q\n≠\n%q", limit, i, want[i], got[i])
					}
				}
			}
		})
	}
}

// The full history of the benchmark (2.2 MiB) cut to what a KoeWire frame takes.
func TestDumpWithinAFrame(t *testing.T) {
	s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
	feed(s, fullHistory())
	const limit = 700 << 10
	d := s.dumpWithin(limit)
	if len(d) > limit || len(d) < limit-(4<<10) {
		t.Fatalf("dump of %d bytes for a limit of %d: it should fill it but for a line", len(d), limit)
	}
	r := replay(d, recordingCols, recordingRows)
	if diff := diffStates(screenState(s), screenState(r)); len(diff) > 0 {
		t.Fatalf("the dump replayed shows another screen:\n%s", strings.Join(diff, "\n"))
	}
	if n := r.historyLen(); n == 0 || n >= s.historyLen() {
		t.Fatalf("replayed history has %d rows (whole: %d)", n, s.historyLen())
	}
}

// When the screens alone do not fit, the top rows of the screen are left
// out and the rest stay where they were; the modes and the cursor, and the
// alternate screen when it is active, are kept.
func TestDumpWithinASmallerFrameThanTheScreen(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		fmt.Fprintf(&b, "\x1b[38;2;%d;9;9mrow %02d %s\x1b[0m\r\n", i, i, strings.Repeat("x", 30))
	}
	main := b.String()
	for _, alt := range []bool{false, true} {
		s := newScreen(40, 10, DefaultScrollback, nil)
		feed(s, []byte(main))
		if alt {
			feed(s, []byte("\x1b[?1049h\x1b[H"+strings.ReplaceAll(main[:len(main)/3], "\r\n", "\r\n")))
		}
		feed(s, []byte("\x1b[?2004h\x1b[5;3H"))
		const limit = 200
		d := s.dumpWithin(limit)
		if len(d) > limit {
			t.Fatalf("alt %v: dump of %d bytes", alt, len(d))
		}
		r := replay(d, 40, 10)
		want, got := screenState(s), screenState(r)
		if got.x != want.x || got.y != want.y || got.alt != want.alt || got.modes != want.modes {
			t.Fatalf("alt %v: cursor %d,%d alt %v modes %+v, want %d,%d alt %v modes %+v", alt,
				got.x, got.y, got.alt, got.modes, want.x, want.y, want.alt, want.modes)
		}
		// The rows that were sent are where they were.
		kept := 0
		for y := len(want.cells) - 1; y >= 0; y-- {
			if fmt.Sprint(got.cells[y]) != fmt.Sprint(want.cells[y]) {
				break
			}
			kept++
		}
		if kept == 0 || kept == len(want.cells) {
			t.Fatalf("alt %v: %d bottom rows as they were, of %d", alt, kept, len(want.cells))
		}
	}
}

// historyLen is how many history rows the main screen has.
func (s *screen) historyLen() int { return len(s.history) + s.t.NormalBuffer().YBase }
