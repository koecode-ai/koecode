// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const eventTimeout = 10 * time.Second

func startTerm(t *testing.T, script string) *Terminal {
	t.Helper()
	term, err := StartTerminal(SlotAgent, Spec{
		Path:  "/bin/sh",
		Args:  []string{"-c", script},
		Grace: 500 * time.Millisecond,
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	return term
}

func subscribe(t *testing.T, term *Terminal, opts SubscribeOptions) (*Viewer, []byte) {
	t.Helper()
	v, snap, err := term.Subscribe(opts)
	if err != nil {
		t.Fatalf("Subscribe(%+v): %v", opts, err)
	}
	return v, snap
}

// next reads one event or fails the test.
func next(t *testing.T, v *Viewer) Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), eventTimeout)
	defer cancel()
	ev, err := v.Next(ctx)
	if err != nil {
		t.Fatalf("viewer %q: Next: %v", v.ID(), err)
	}
	return ev
}

// readOutputUntil gathers output events until the text contains want.
func readOutputUntil(t *testing.T, v *Viewer, want string) string {
	t.Helper()
	var out strings.Builder
	for !strings.Contains(out.String(), want) {
		ev := next(t, v)
		switch ev.Kind {
		case EventOutput:
			out.Write(ev.Data)
		case EventDriver:
		default:
			t.Fatalf("viewer %q: unexpected event %d while waiting for %q (got %q)", v.ID(), ev.Kind, want, out.String())
		}
	}
	return out.String()
}

// waitDriver skips events until a driver event with the given state.
func waitDriver(t *testing.T, v *Viewer, id string, cols, rows uint16) {
	t.Helper()
	for {
		ev := next(t, v)
		if ev.Kind == EventDriver && ev.DriverID == id && ev.Cols == cols && ev.Rows == rows {
			return
		}
		if ev.Kind == EventExit {
			t.Fatalf("viewer %q: final event %d while waiting for driver %q %dx%d", v.ID(), ev.Kind, id, cols, rows)
		}
	}
}

func assertPTYSize(t *testing.T, term *Terminal, cols, rows uint16) {
	t.Helper()
	c, r, err := term.Process().Size()
	if err != nil || c != cols || r != rows {
		t.Fatalf("PTY size %dx%d (%v), want %dx%d", c, r, err, cols, rows)
	}
	if c, r := term.Size(); c != cols || r != rows {
		t.Fatalf("Terminal.Size %dx%d, want %dx%d", c, r, cols, rows)
	}
}

func TestEveryViewerGetsTheOutput(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `while read line; do echo "out:$line"; done`)
	var viewers []*Viewer
	for i := 0; i < 3; i++ {
		v, _ := subscribe(t, term, SubscribeOptions{ID: fmt.Sprint("v", i)})
		viewers = append(viewers, v)
	}
	if err := term.Write([]byte("hola\n")); err != nil {
		t.Fatal(err)
	}
	for _, v := range viewers {
		readOutputUntil(t, v, "out:hola")
	}

	// A late viewer gets it in the scrollback, and only what follows as
	// events: nothing lost or repeated between the two.
	late, snap := subscribe(t, term, SubscribeOptions{ID: "late"})
	if !strings.Contains(string(snap), "out:hola") {
		t.Fatalf("scrollback %q lacks earlier output", snap)
	}
	if err := term.Write([]byte("adios\n")); err != nil {
		t.Fatal(err)
	}
	got := readOutputUntil(t, late, "out:adios")
	if strings.Contains(got, "hola") {
		t.Fatalf("late viewer got earlier output again: %q", got)
	}
	if term.Viewers() != 4 {
		t.Fatalf("Viewers = %d", term.Viewers())
	}
	late.Close()
	if term.Viewers() != 3 {
		t.Fatalf("Viewers after Close = %d", term.Viewers())
	}
	if _, err := late.Next(context.Background()); err != io.EOF {
		t.Fatalf("Next after Close err = %v", err)
	}
}

func TestDriverSetsTheSize(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)

	a, _ := subscribe(t, term, SubscribeOptions{ID: "a", Cols: 100, Rows: 30})
	waitDriver(t, a, "a", 100, 30) // nobody drove: the first viewer drives
	assertPTYSize(t, term, 100, 30)

	b, _ := subscribe(t, term, SubscribeOptions{ID: "b", Cols: 80, Rows: 24})
	waitDriver(t, b, "a", 100, 30) // b watches at a's size
	assertPTYSize(t, term, 100, 30)

	if applied, err := b.Resize(70, 20); err != nil || applied {
		t.Fatalf("non-driver Resize applied=%v err=%v", applied, err)
	}
	assertPTYSize(t, term, 100, 30)

	if err := b.Drive(90, 25); err != nil {
		t.Fatal(err)
	}
	waitDriver(t, a, "b", 90, 25)
	waitDriver(t, b, "b", 90, 25)
	assertPTYSize(t, term, 90, 25)

	if applied, err := b.Resize(91, 26); err != nil || !applied {
		t.Fatalf("driver Resize applied=%v err=%v", applied, err)
	}
	waitDriver(t, a, "b", 91, 26)
	assertPTYSize(t, term, 91, 26)

	// Typing takes the driver role back, at the typist's size.
	if err := a.Input([]byte("x")); err != nil {
		t.Fatal(err)
	}
	waitDriver(t, b, "a", 100, 30)
	assertPTYSize(t, term, 100, 30)
	if id, _, _ := term.Driver(); id != "a" {
		t.Fatalf("Driver = %q", id)
	}

	// The driver leaves: nobody drives, and the next subscriber does.
	a.Close()
	waitDriver(t, b, "", 100, 30)
	c, _ := subscribe(t, term, SubscribeOptions{ID: "c", Cols: 60, Rows: 20})
	waitDriver(t, b, "c", 60, 20)
	waitDriver(t, c, "c", 60, 20)
	assertPTYSize(t, term, 60, 20)

	// A subscriber that asks to drive takes it.
	d, _ := subscribe(t, term, SubscribeOptions{ID: "d", Cols: 120, Rows: 40, Drive: true})
	waitDriver(t, c, "d", 120, 40)
	waitDriver(t, d, "d", 120, 40)
	assertPTYSize(t, term, 120, 40)
}

// A size larger than MaxCols×MaxRows, from any entry point, is cut to it:
// the emulator allocates its whole screen, and 65535×65535 would not fit in
// memory.
func TestSizeIsCappedAtEveryEntryPoint(t *testing.T) {
	needsSh(t)
	huge := uint16(65535)
	term, err := StartTerminal(SlotAgent, Spec{Path: "/bin/sh", Args: []string{"-c", "cat"}, Cols: huge, Rows: huge,
		Grace: 500 * time.Millisecond}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	assertPTYSize(t, term, MaxCols, MaxRows)

	if err := term.Resize(80, 24); err != nil {
		t.Fatal(err)
	}
	a, _ := subscribe(t, term, SubscribeOptions{ID: "a", Cols: huge, Rows: 30, Drive: true})
	waitDriver(t, a, "a", MaxCols, 30)
	assertPTYSize(t, term, MaxCols, 30)

	if applied, err := a.Resize(100, huge); err != nil || !applied {
		t.Fatalf("Resize applied=%v err=%v", applied, err)
	}
	waitDriver(t, a, "a", 100, MaxRows)
	assertPTYSize(t, term, 100, MaxRows)

	if err := a.Drive(huge, huge); err != nil {
		t.Fatal(err)
	}
	waitDriver(t, a, "a", MaxCols, MaxRows)
	assertPTYSize(t, term, MaxCols, MaxRows)

	if err := term.Resize(huge, 50); err != nil {
		t.Fatal(err)
	}
	waitDriver(t, a, "a", MaxCols, 50)
	assertPTYSize(t, term, MaxCols, 50)
	if cols, rows := term.screen.t.Cols(), term.screen.t.Rows(); cols != MaxCols || rows != 50 {
		t.Fatalf("emulator is %d×%d, want %d×50", cols, rows, MaxCols)
	}
}

func TestSlowViewerDoesNotBlockTheOthers(t *testing.T) {
	needsSh(t)
	const lines = 3000
	script := fmt.Sprintf(`read go
i=0
while [ $i -lt %d ]; do echo "line $i ......................................................................."; i=$((i+1)); done
echo END
while read line; do echo "again:$line"; done`, lines)
	term := startTerm(t, script)

	slow, _ := subscribe(t, term, SubscribeOptions{ID: "slow", MaxQueued: 4 << 10})
	fast, _ := subscribe(t, term, SubscribeOptions{ID: "fast"})
	if err := term.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}

	// The fast viewer gets every line, in order, while the slow one reads
	// nothing.
	out := readOutputUntil(t, fast, "END")
	for i := 0; i < lines; i++ {
		if !strings.Contains(out, fmt.Sprintf("line %d .", i)) {
			t.Fatalf("fast viewer lacks line %d", i)
		}
	}
	if slow.Dropped() == 0 {
		t.Fatal("slow viewer dropped nothing")
	}

	// The slow viewer finds what fit, the notice, then the scrollback to
	// repaint from.
	var sawDropped bool
	for {
		ev := next(t, slow)
		if ev.Kind == EventDropped {
			sawDropped = true
			continue
		}
		if ev.Kind == EventResync {
			if !sawDropped {
				t.Fatal("resync without a dropped notice")
			}
			if !strings.Contains(string(ev.Data), "END") {
				t.Fatalf("resync scrollback lacks the latest output (%d bytes)", len(ev.Data))
			}
			break
		}
		if ev.Kind != EventOutput && ev.Kind != EventDriver {
			t.Fatalf("unexpected event %d", ev.Kind)
		}
	}

	// After the resync it gets output again, without repeats.
	if err := term.Write([]byte("more\n")); err != nil {
		t.Fatal(err)
	}
	got := readOutputUntil(t, slow, "again:more")
	if strings.Contains(got, "END") {
		t.Fatalf("output after resync repeats the scrollback: %q", got)
	}
	readOutputUntil(t, fast, "again:more")
}

func TestExitEndsEveryViewer(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `read x; echo bye; exit 7`)
	a, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	b, _ := subscribe(t, term, SubscribeOptions{ID: "b"})
	if err := term.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	for _, v := range []*Viewer{a, b} {
		readOutputUntil(t, v, "bye")
		for {
			ev := next(t, v)
			if ev.Kind == EventExit {
				if ev.ExitCode != 7 {
					t.Fatalf("exit code %d", ev.ExitCode)
				}
				break
			}
		}
		if _, err := v.Next(context.Background()); err != io.EOF {
			t.Fatalf("Next after exit err = %v", err)
		}
	}
	select {
	case <-term.Done():
	case <-time.After(eventTimeout):
		t.Fatal("terminal not done")
	}
	if term.ExitCode() != 7 || !term.Ended() {
		t.Fatalf("ExitCode %d Ended %v", term.ExitCode(), term.Ended())
	}
	if _, _, err := term.Subscribe(SubscribeOptions{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Subscribe after exit err = %v", err)
	}
	if err := term.Write([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Write after exit err = %v", err)
	}
}

func TestCloseTellsViewers(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	v, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	for {
		ev := next(t, v)
		if ev.Kind == EventExit {
			break
		}
	}
	if _, err := v.Next(context.Background()); err != io.EOF {
		t.Fatalf("Next after close err = %v", err)
	}
}

func TestNextHonoursContext(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	v, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	next(t, v) // driver
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := v.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Next err = %v", err)
	}
}

// A viewer's dumps, the one Subscribe returns and each repaint's, fit in
// its MaxDump: the oldest history is left out, the newest output kept.
func TestViewerDumpsFitMaxDump(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `i=0; while [ $i -lt 2000 ]; do echo "line $i $(printf '%0100d' 0)"; i=$((i+1)); done; echo done; cat`)
	deadline := time.Now().Add(eventTimeout)
	for !strings.Contains(string(term.Scrollback()), "done") {
		if time.Now().After(deadline) {
			t.Fatal("no output")
		}
		time.Sleep(10 * time.Millisecond)
	}
	const maxDump = 32 << 10
	if whole := term.Dump(); len(whole) <= maxDump {
		t.Fatalf("the whole dump is %d bytes: it should not fit in %d", len(whole), maxDump)
	}
	// A viewer that may hold one byte of output repaints on the next.
	v, d := subscribe(t, term, SubscribeOptions{ID: "v", Cols: 120, Rows: 40, MaxDump: maxDump, MaxQueued: 1})
	if len(d) > maxDump || !strings.Contains(string(d), "line 1999 ") || strings.Contains(string(d), "line 0 ") {
		t.Fatalf("Subscribe's dump: %d bytes, newest line %v, oldest %v", len(d),
			strings.Contains(string(d), "line 1999 "), strings.Contains(string(d), "line 0 "))
	}
	if err := term.Write([]byte("more\n")); err != nil {
		t.Fatal(err)
	}
	var ev Event
	for ev = next(t, v); ev.Kind == EventDriver || ev.Kind == EventDropped; ev = next(t, v) {
	}
	if ev.Kind != EventResync || len(ev.Data) > maxDump || !strings.Contains(string(ev.Data), "line 1999 ") {
		t.Fatalf("event %d of %d bytes, want a resync within %d", ev.Kind, len(ev.Data), maxDump)
	}
}

// Spec.Unwatched is called each time the last viewer of the running
// terminal leaves, and not while another one watches (the on-demand
// OpenCode TUI stops then).
func TestUnwatchedWhenTheLastViewerLeaves(t *testing.T) {
	needsSh(t)
	calls := make(chan struct{}, 4)
	term, err := StartTerminal(SlotAgent, Spec{
		Path: "/bin/sh", Args: []string{"-c", "exec sleep 30"}, Grace: 500 * time.Millisecond,
		Unwatched: func() { calls <- struct{}{} },
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	noCall := func(what string) {
		t.Helper()
		select {
		case <-calls:
			t.Fatalf("Unwatched called %s", what)
		case <-time.After(100 * time.Millisecond):
		}
	}
	oneCall := func(what string) {
		t.Helper()
		select {
		case <-calls:
		case <-time.After(eventTimeout):
			t.Fatalf("Unwatched not called %s", what)
		}
	}
	a, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	b, _ := subscribe(t, term, SubscribeOptions{ID: "b"})
	a.Close()
	noCall("with a viewer left")
	b.Close()
	oneCall("when the last viewer left")
	b.Close()
	noCall("by a second Close of the same viewer")
	c, _ := subscribe(t, term, SubscribeOptions{ID: "c"})
	c.Close()
	oneCall("when the last viewer left again")
}

// TestClosedTellsWhoEndedIt: a process that exits by itself was not
// closed; one ended by Close was.
func TestClosedTellsWhoEndedIt(t *testing.T) {
	needsSh(t)
	self := startTerm(t, `exit 3`)
	select {
	case <-self.Done():
	case <-time.After(eventTimeout):
		t.Fatal("terminal not done")
	}
	if self.Closed() {
		t.Error("a process that exited by itself reports Closed")
	}
	asked := startTerm(t, `cat`)
	if err := asked.Close(); err != nil {
		t.Fatal(err)
	}
	if !asked.Closed() {
		t.Error("a closed process does not report Closed")
	}
}

// TestReleasedPTYIsNotClosed: a process that exits by itself while a
// process in another session still holds its PTY ends when the engine
// releases the PTY (reapPTY), and it still was not closed.
func TestReleasedPTYIsNotClosed(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl not installed")
	}
	term := startTerm(t, `perl -MPOSIX -e 'fork and exit; POSIX::setsid(); sleep 2' ; exit 3`)
	select {
	case <-term.Done():
	case <-time.After(eventTimeout):
		t.Fatal("terminal not done")
	}
	if term.Closed() {
		t.Error("a process that exited by itself reports Closed after its PTY was released")
	}
}
