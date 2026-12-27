// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// The contract project processes use: the screen outlives the
// process, a terminal can continue another's screen, and an output observer
// gets every byte.

func waitDone(t *testing.T, term *Terminal) {
	t.Helper()
	select {
	case <-term.Done():
	case <-time.After(eventTimeout):
		t.Fatal("terminal not done")
	}
}

// fullText is what a screen shows, history then screen, as text.
func fullText(s *screen) string {
	return strings.Join(historyLines(s), "\n") + "\n" + screenText(s)
}

// A terminal whose process ended still gives its last screen through the
// optional subscription, followed only by EventExit; the plain subscription
// still answers ErrClosed.
func TestSubscribeToAnEndedTerminal(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `printf '\033[1;32mlast screen\033[0m\n'; exit 3`)
	waitDone(t, term)

	if _, _, err := term.Subscribe(SubscribeOptions{ID: "session"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Subscribe err = %v, want ErrClosed", err)
	}
	v, dump, err := term.Subscribe(SubscribeOptions{ID: "process", Cols: 60, Rows: 30, Drive: true, AllowEnded: true})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dump, term.Dump()) || !strings.Contains(string(dump), "last screen") {
		t.Fatalf("dump %q, want the last screen (Dump %q)", dump, term.Dump())
	}
	if ev := next(t, v); ev.Kind != EventExit || ev.ExitCode != 3 {
		t.Fatalf("event %+v, want EventExit 3", ev)
	}
	if _, err := v.Next(context.Background()); err != io.EOF {
		t.Fatalf("Next after exit err = %v", err)
	}
	if err := v.Input([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Input err = %v", err)
	}
	if err := v.Drive(80, 24); !errors.Is(err, ErrClosed) {
		t.Fatalf("Drive err = %v", err)
	}
	if _, err := v.Resize(80, 24); !errors.Is(err, ErrClosed) {
		t.Fatalf("Resize err = %v", err)
	}
	v.Close()
	if c, r := term.Size(); c != 80 || r != 24 {
		t.Fatalf("an ended terminal changed size to %dx%d", c, r)
	}

	// On a live terminal the option changes nothing.
	live := startTerm(t, `cat`)
	lv, _ := subscribe(t, live, SubscribeOptions{ID: "a", AllowEnded: true})
	if ev := next(t, lv); ev.Kind != EventDriver {
		t.Fatalf("event %+v, want EventDriver", ev)
	}
	if err := live.Write([]byte("hola\n")); err != nil {
		t.Fatal(err)
	}
	readOutputUntil(t, lv, "hola")
}

// A terminal that continues an ended one's screen, after a separator
// written to the screen, shows the old output, the separator and the new
// output, in that order, also across a size change.
func TestTerminalContinuesAnotherScreen(t *testing.T) {
	needsSh(t)
	first := startTerm(t, `i=1; while [ $i -le 60 ]; do printf 'run-one %d\n' $i; i=$((i+1)); done; printf '\033[33mone done\033[0m\n'`)
	waitDone(t, first)
	before := first.Dump()

	const separator = "\r\n\033[2m--- restarted ---\033[0m\r\n"
	second, err := StartTerminal(Slot("web"), Spec{
		Path:     "/bin/sh",
		Args:     []string{"-c", `printf 'run-two\n'`},
		Grace:    500 * time.Millisecond,
		Cols:     100,
		Rows:     30,
		Continue: first,
		Preface:  []byte(separator),
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	waitDone(t, second)

	if !bytes.Equal(first.Dump(), before) {
		t.Fatal("continuing a terminal changed its screen")
	}
	if strings.Contains(string(second.Scrollback()), "restarted") {
		t.Fatal("the separator went to the output")
	}
	text := fullText(replay(second.Dump(), 100, 30))
	want := []string{"run-one 1\n", "run-one 60\n", "one done", "--- restarted ---", "run-two"}
	at := 0
	for _, w := range want {
		i := strings.Index(text[at:], w)
		if i < 0 {
			t.Fatalf("the dump lacks %q after offset %d:\n%s", w, at, text)
		}
		at += i + len(w)
	}

	// Without a size it takes the one of the terminal it continues.
	third, err := StartTerminal(Slot("web"), Spec{Path: "/bin/sh", Args: []string{"-c", "exit 0"}, Continue: second}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = third.Close() })
	if c, r := third.Size(); c != 100 || r != 30 {
		t.Fatalf("continued terminal size %dx%d, want 100x30", c, r)
	}
}

// The output observer gets every byte, in order, while a viewer that never
// reads falls behind and loses output. The shell turns off the tty's output
// processing (stty -opost): with ONLCR, macOS's tty, when its output queue
// fills between the \r and the \n of a line, emits the \r again on the
// retry (GitHub's macOS runner got "\r\r\n"), and that is the kernel's
// translation, not the observer.
func TestOutputObserverGetsEveryByte(t *testing.T) {
	needsSh(t)
	const lines = 50_000
	var (
		mu  sync.Mutex
		got bytes.Buffer
	)
	term, err := StartTerminal(Slot("web"), Spec{
		Path:  "/bin/sh",
		Args:  []string{"-c", fmt.Sprintf(`stty -opost; sleep 0.2; i=1; while [ $i -le %d ]; do echo "line $i"; i=$((i+1)); done`, lines)},
		Grace: 500 * time.Millisecond,
		Observer: func(chunk []byte) {
			mu.Lock()
			got.Write(chunk)
			mu.Unlock()
		},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	slow, _ := subscribe(t, term, SubscribeOptions{ID: "slow", MaxQueued: 4 << 10})
	waitDone(t, term)

	var want strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&want, "line %d\n", i)
	}
	mu.Lock()
	defer mu.Unlock()
	if got.String() != want.String() {
		at := firstDiff(got.String(), want.String())
		t.Fatalf("the observer got %d bytes, want %d (first difference at %d: got %q, want %q)",
			got.Len(), want.Len(), at, around(got.String(), at), around(want.String(), at))
	}
	if slow.Dropped() == 0 {
		t.Fatal("the slow viewer lost nothing: the test did not test a slow viewer")
	}
}

// around is the text of s near i, to show a difference.
func around(s string, i int) string {
	return s[max(0, i-24):min(len(s), i+24)]
}

func firstDiff(a, b string) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// A session terminal (agent, shell) and a process terminal give their dump
// with the same code: the same output gives the same bytes, whether a
// viewer subscribes, repaints or joins once ended.
func TestEverySlotDumpsTheSameWay(t *testing.T) {
	needsSh(t)
	tui := readRecording(t, "tui.vt")
	slots := []Slot{SlotAgent, SlotShell, Slot("web")}
	var dumps, ended [][]byte
	for _, slot := range slots {
		term, err := StartTerminal(slot, Spec{
			Path:  "/bin/sh",
			Args:  []string{"-c", "stty raw -echo; cat; exit 0"},
			Cols:  recordingCols,
			Rows:  recordingRows,
			Grace: 500 * time.Millisecond,
		}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = term.Close() })
		// Fed straight to the terminal's output, as the PTY would.
		term.output(append([]byte(nil), tui...))

		// A viewer that may hold one byte of output repaints on the next.
		v, dump := subscribe(t, term, SubscribeOptions{ID: "phone", Cols: viewCols, Rows: viewRows, Drive: true, MaxQueued: 1})
		if !bytes.Equal(term.Dump(), dump) {
			t.Fatalf("%s: Dump differs from the subscription's dump", slot)
		}
		term.output([]byte("\r\nmore"))
		var ev Event
		for ev = next(t, v); ev.Kind == EventDriver || ev.Kind == EventDropped; ev = next(t, v) {
		}
		if ev.Kind != EventResync || !bytes.Equal(ev.Data, term.Dump()) {
			t.Fatalf("%s: the repaint differs from the terminal's dump", slot)
		}
		dumps = append(dumps, dump)
		v.Close()

		if err := term.Close(); err != nil {
			t.Fatal(err)
		}
		_, last, err := term.Subscribe(SubscribeOptions{ID: "late", AllowEnded: true})
		if err != nil {
			t.Fatal(err)
		}
		ended = append(ended, last)
	}
	for i := 1; i < len(slots); i++ {
		if !bytes.Equal(dumps[i], dumps[0]) {
			t.Fatalf("the %s dump differs from the %s one", slots[i], slots[0])
		}
		if !bytes.Equal(ended[i], ended[0]) {
			t.Fatalf("the ended %s dump differs from the %s one", slots[i], slots[0])
		}
	}
	// And it is the screen the recording leaves.
	want := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
	feed(want, tui)
	want.resize(viewCols, viewRows)
	if diff := diffStates(screenState(want), screenState(replay(dumps[0], viewCols, viewRows))); len(diff) > 0 {
		t.Fatalf("the dump is not the recording's screen:\n%s", strings.Join(diff, "\n"))
	}
}
