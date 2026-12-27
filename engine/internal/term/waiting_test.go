// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// The contract of a terminal that waits for its process (NewWaiting): it
// shows its text, drops input, keeps the driver's size, gets its process at
// most once at that size, and ends for its viewers when closed first.

const waitingText = "The terminal opens later.\r\n"

func newWaiting(t *testing.T, w Waiting) *Terminal {
	t.Helper()
	if w.Text == nil {
		w.Text = []byte(waitingText)
	}
	term := NewWaiting(SlotAgent, w, Options{})
	t.Cleanup(func() { _ = term.Close() })
	return term
}

func shSpec(script string) Spec {
	return Spec{Path: "/bin/sh", Args: []string{"-c", script}, Grace: 500 * time.Millisecond}
}

// screenHas reports whether a screen row contains want.
func screenHas(term *Terminal, want string) bool {
	for _, row := range term.ScreenText() {
		if strings.Contains(row, want) {
			return true
		}
	}
	return false
}

// A waiting terminal can be subscribed to like any other: the dump shows
// the text, the viewer gets the driver, and nothing runs.
func TestWaitingTerminalShowsItsText(t *testing.T) {
	term := newWaiting(t, Waiting{Cols: 90, Rows: 20})
	if !term.Waiting() || term.Process() != nil || term.Ended() || term.Closed() {
		t.Fatalf("Waiting %v, Process %v, Ended %v, Closed %v: want a waiting terminal with no process",
			term.Waiting(), term.Process(), term.Ended(), term.Closed())
	}
	if term.Canonical() {
		t.Fatal("Canonical is true with no process")
	}
	v, dump := subscribe(t, term, SubscribeOptions{ID: "phone"})
	if !strings.Contains(string(dump), "The terminal opens later.") {
		t.Fatalf("dump %q lacks the waiting text", dump)
	}
	if !screenHas(term, "The terminal opens later.") {
		t.Fatalf("screen %q lacks the waiting text", term.ScreenText())
	}
	if len(term.Scrollback()) != 0 {
		t.Fatalf("Scrollback %q: the text is not a process's output", term.Scrollback())
	}
	waitDriver(t, v, "phone", 90, 20)
	if term.Viewers() != 1 {
		t.Fatalf("Viewers = %d, want 1", term.Viewers())
	}
}

// What is typed while the terminal waits is dropped, not delivered to the
// process once it starts; WriteWait, which needs the process, fails.
func TestWaitingTerminalDropsInput(t *testing.T) {
	needsSh(t)
	term := newWaiting(t, Waiting{})
	v, _ := subscribe(t, term, SubscribeOptions{ID: "phone"})
	if err := v.Input([]byte("typed-blind\n")); err != nil {
		t.Fatalf("Input err = %v, want the input dropped", err)
	}
	if err := term.Write([]byte("written-blind\n")); err != nil {
		t.Fatalf("Write err = %v, want the input dropped", err)
	}
	if err := term.WriteWait(context.Background(), []byte("x")); !errors.Is(err, ErrWaiting) {
		t.Fatalf("WriteWait err = %v, want ErrWaiting", err)
	}

	if err := term.StartProcess(shSpec(`cat`)); err != nil {
		t.Fatal(err)
	}
	if err := term.Write([]byte("after-start\n")); err != nil {
		t.Fatal(err)
	}
	// The PTY echoes in order: anything kept from the wait would come first.
	out := readOutputUntil(t, v, "after-start")
	if strings.Contains(out, "blind") {
		t.Fatalf("output %q has input typed before the process started", out)
	}
}

// The driver's size is kept while waiting, and the process starts at it.
func TestWaitingTerminalStartsAtTheDriversSize(t *testing.T) {
	needsSh(t)
	term := newWaiting(t, Waiting{})
	if c, r := term.Size(); c != 80 || r != 24 {
		t.Fatalf("default size %dx%d, want 80x24", c, r)
	}
	v, _ := subscribe(t, term, SubscribeOptions{ID: "phone", Cols: 100, Rows: 30, Drive: true})
	waitDriver(t, v, "phone", 100, 30)
	if applied, err := v.Resize(120, 40); err != nil || !applied {
		t.Fatalf("Resize = %v, %v", applied, err)
	}
	waitDriver(t, v, "phone", 120, 40)
	if err := term.Resize(900, 900); err != nil {
		t.Fatal(err)
	}
	waitDriver(t, v, "phone", MaxCols, MaxRows)
	if err := v.Drive(120, 40); err != nil {
		t.Fatal(err)
	}
	waitDriver(t, v, "phone", 120, 40)

	spec := shSpec(`stty size; cat`)
	spec.Cols, spec.Rows = 10, 5 // ignored: the terminal's size wins
	if err := term.StartProcess(spec); err != nil {
		t.Fatal(err)
	}
	readOutputUntil(t, v, "40 120")
	assertPTYSize(t, term, 120, 40)
}

// Closing a waiting terminal ends it for its viewers, starts nothing and
// refuses a later start.
func TestWaitingTerminalClosedBeforeStart(t *testing.T) {
	term := newWaiting(t, Waiting{})
	v, _ := subscribe(t, term, SubscribeOptions{ID: "phone"})
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	waitDone(t, term)
	for {
		ev := next(t, v)
		if ev.Kind == EventDriver {
			continue
		}
		if ev.Kind != EventExit || ev.ExitCode != -1 {
			t.Fatalf("event %+v, want EventExit -1", ev)
		}
		break
	}
	if _, err := v.Next(context.Background()); err != io.EOF {
		t.Fatalf("Next after exit err = %v", err)
	}
	if !term.Closed() || term.Waiting() || term.ExitCode() != -1 {
		t.Fatalf("Closed %v, Waiting %v, ExitCode %d: want closed, not waiting, -1", term.Closed(), term.Waiting(), term.ExitCode())
	}
	if err := term.StartProcess(shSpec(`exit 0`)); !errors.Is(err, ErrClosed) {
		t.Fatalf("StartProcess after Close err = %v, want ErrClosed", err)
	}
	if term.Process() != nil {
		t.Fatal("a closed waiting terminal got a process")
	}
	if _, _, err := term.Subscribe(SubscribeOptions{ID: "late"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Subscribe err = %v, want ErrClosed", err)
	}
	if err := term.Write([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Write err = %v, want ErrClosed", err)
	}
	if err := term.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

// A waiting terminal gets its process once: the viewer that watched it
// wait sees the process's output after the text without subscribing again,
// and a second start is refused.
func TestWaitingTerminalStartsOnce(t *testing.T) {
	needsSh(t)
	term := newWaiting(t, Waiting{})
	v, _ := subscribe(t, term, SubscribeOptions{ID: "phone"})
	spec := shSpec(`printf 'process-started\n'; cat`)
	spec.Preface = []byte("\r\n")
	if err := term.StartProcess(spec); err != nil {
		t.Fatal(err)
	}
	if term.Waiting() || term.Process() == nil {
		t.Fatal("the terminal still waits after StartProcess")
	}
	readOutputUntil(t, v, "process-started")
	if !screenHas(term, "The terminal opens later.") || !screenHas(term, "process-started") {
		t.Fatalf("screen %q: want the text, then the process's output", term.ScreenText())
	}
	first := term.Process()
	if err := term.StartProcess(shSpec(`exit 0`)); !errors.Is(err, ErrStarted) {
		t.Fatalf("second StartProcess err = %v, want ErrStarted", err)
	}
	if term.Process() != first {
		t.Fatal("a second start replaced the process")
	}
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	if !term.Closed() {
		t.Fatal("Closed is false after closing the started terminal")
	}
	if err := term.StartProcess(shSpec(`exit 0`)); !errors.Is(err, ErrClosed) {
		t.Fatalf("StartProcess after Close err = %v, want ErrClosed", err)
	}
}

// A process that ends by itself ends the terminal with its status, as for
// StartTerminal.
func TestWaitingTerminalProcessExits(t *testing.T) {
	needsSh(t)
	term := newWaiting(t, Waiting{})
	v, _ := subscribe(t, term, SubscribeOptions{ID: "phone"})
	if err := term.StartProcess(shSpec(`exit 4`)); err != nil {
		t.Fatal(err)
	}
	waitDone(t, term)
	if term.ExitCode() != 4 || term.Closed() {
		t.Fatalf("ExitCode %d, Closed %v: want 4, not closed", term.ExitCode(), term.Closed())
	}
	for {
		ev := next(t, v)
		if ev.Kind == EventExit {
			if ev.ExitCode != 4 {
				t.Fatalf("EventExit %d, want 4", ev.ExitCode)
			}
			break
		}
	}
}

// Unwatched is called when the last viewer of a waiting terminal leaves,
// and the start's spec may replace it.
func TestWaitingTerminalUnwatched(t *testing.T) {
	needsSh(t)
	waiting := make(chan struct{}, 1)
	term := newWaiting(t, Waiting{Unwatched: func() { waiting <- struct{}{} }})
	v, _ := subscribe(t, term, SubscribeOptions{ID: "phone"})
	v.Close()
	select {
	case <-waiting:
	case <-time.After(eventTimeout):
		t.Fatal("Unwatched not called for the waiting terminal")
	}

	running := make(chan struct{}, 1)
	spec := shSpec(`cat`)
	spec.Unwatched = func() { running <- struct{}{} }
	if err := term.StartProcess(spec); err != nil {
		t.Fatal(err)
	}
	v, _ = subscribe(t, term, SubscribeOptions{ID: "phone"})
	v.Close()
	select {
	case <-running:
	case <-waiting:
		t.Fatal("the waiting Unwatched was called after the start replaced it")
	case <-time.After(eventTimeout):
		t.Fatal("Unwatched not called for the started terminal")
	}
}

// A start and a close that race leave either a closed terminal that never
// ran or a started one that Close ended; never a process outliving Close.
func TestWaitingTerminalStartRacesClose(t *testing.T) {
	needsSh(t)
	for range 20 {
		term := NewWaiting(SlotAgent, Waiting{Text: []byte(waitingText)}, Options{})
		var wg sync.WaitGroup
		var startErr error
		wg.Go(func() { startErr = term.StartProcess(shSpec(`cat`)) })
		wg.Go(func() { _ = term.Close() })
		wg.Wait()
		_ = term.Close()
		waitDone(t, term)
		switch {
		case startErr == nil:
			select {
			case <-term.Process().Done():
			case <-time.After(eventTimeout):
				t.Fatal("the process outlived Close")
			}
		case errors.Is(startErr, ErrClosed):
			if term.Process() != nil {
				t.Fatal("a refused start left a process")
			}
		default:
			t.Fatalf("StartProcess err = %v", startErr)
		}
	}
}

// A start that fails leaves the terminal waiting, so that it can be closed
// or started again.
func TestWaitingTerminalFailedStart(t *testing.T) {
	needsSh(t)
	term := newWaiting(t, Waiting{})
	if err := term.StartProcess(Spec{Path: "/nonexistent/program"}); err == nil {
		t.Fatal("StartProcess of a missing program succeeded")
	}
	if !term.Waiting() {
		t.Fatal("a failed start ended the waiting terminal")
	}
	if err := term.StartProcess(Spec{Path: "/bin/sh", Continue: term}); err == nil {
		t.Fatal("StartProcess with Continue succeeded")
	}
	if err := term.StartProcess(shSpec(`exit 0`)); err != nil {
		t.Fatal(err)
	}
	waitDone(t, term)
}
