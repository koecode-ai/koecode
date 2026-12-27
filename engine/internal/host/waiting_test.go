// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
)

func waiting() term.Waiting {
	return term.Waiting{Text: []byte("waiting for the program\r\n")}
}

// A waiting terminal takes its owner's slot as a started one does: Get,
// Slots and Ensure see it, and the slot is not free for Start or Place.
func TestPlaceTakesTheSlot(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{})
	owner := SessionOwner("s1")
	if _, err := h.Place(owner, "agent", waiting()); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("Place before Open err = %v", err)
	}
	open(t, h, owner)
	if _, err := h.Place(owner, "", waiting()); err == nil {
		t.Fatal("Place in an empty slot name succeeded")
	}
	tm, err := h.Place(owner, "agent", waiting())
	if err != nil {
		t.Fatal(err)
	}
	if !tm.Waiting() || tm.Slot() != "agent" {
		t.Fatalf("Waiting %v, slot %q: want a waiting terminal in agent", tm.Waiting(), tm.Slot())
	}
	if h.Get(owner, "agent") != tm {
		t.Fatal("Get does not return the waiting terminal")
	}
	if got := strings.Join(h.Slots(owner), ","); got != "agent" {
		t.Fatalf("Slots = %q, want agent", got)
	}
	if again, err := h.Ensure(owner, "agent", sh("cat")); err != nil || again != tm {
		t.Fatalf("Ensure = %p, %v: want the waiting terminal", again, err)
	}
	if !tm.Waiting() {
		t.Fatal("Ensure started a process in the waiting terminal")
	}
	if _, err := h.Start(owner, "agent", sh("cat")); !errors.Is(err, term.ErrRunning) {
		t.Fatalf("Start over a waiting terminal err = %v", err)
	}
	if _, err := h.Place(owner, "agent", waiting()); !errors.Is(err, term.ErrRunning) {
		t.Fatalf("second Place err = %v", err)
	}
	// Over a started terminal, Place is refused too.
	shell, err := h.Start(owner, "shell", sh("cat"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Place(owner, "shell", waiting()); !errors.Is(err, term.ErrRunning) {
		t.Fatalf("Place over a started terminal err = %v", err)
	}
	if err := h.Close(owner, "shell"); err != nil {
		t.Fatal(err)
	}
	// An ended terminal's slot takes a waiting one.
	if !shell.Ended() {
		t.Fatal("Close left the shell running")
	}
	if _, err := h.Place(owner, "shell", waiting()); err != nil {
		t.Fatalf("Place after the slot's terminal ended: %v", err)
	}
}

// StartWaiting gives the waiting terminal its process with the host's
// defaults, recorded as Start records: OwnerOf and Processes know it, by its
// label, and it ends within the host's grace, not term's default.
func TestStartWaitingAppliesTheHostsDefaults(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{Grace: 200 * time.Millisecond})
	owner := SessionOwner("s1")
	open(t, h, owner)
	if _, err := h.StartWaiting(owner, "agent", sh("cat")); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("StartWaiting on an empty slot err = %v", err)
	}
	tm, err := h.Place(owner, "agent", waiting())
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := tm.Subscribe(term.SubscribeOptions{ID: "phone", Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()

	got, err := h.StartWaiting(owner, "agent", sh(`trap "" HUP TERM; stty size; echo ready; while :; do sleep 1; done`))
	if err != nil {
		t.Fatal(err)
	}
	if got != tm || tm.Waiting() || tm.Process() == nil {
		t.Fatal("StartWaiting did not start the placed terminal")
	}
	waitScrollback(t, tm, "ready")
	if !strings.Contains(string(tm.Scrollback()), "30 100") {
		t.Fatalf("output %q: want the process started at the viewer's 100x30", tm.Scrollback())
	}
	pid := tm.Process().Pid()
	if o, ok := h.OwnerOf(pid); !ok || o != owner {
		t.Fatalf("OwnerOf(%d) = %v %v, want %v", pid, o, ok, owner)
	}
	var label string
	for _, g := range h.Processes() {
		if g.PGID == pid {
			label = g.Label
		}
	}
	if label != "session/s1/agent" {
		t.Fatalf("recorded label %q, want session/s1/agent", label)
	}
	if _, err := h.StartWaiting(owner, "agent", sh("cat")); !errors.Is(err, term.ErrStarted) {
		t.Fatalf("second StartWaiting err = %v, want ErrStarted", err)
	}

	// The process ignores SIGTERM: only the host's grace ends it before
	// term.DefaultGrace.
	began := time.Now()
	if err := h.Close(owner, "agent"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took >= term.DefaultGrace {
		t.Fatalf("Close took %v: the host's grace was not applied", took)
	}
	if len(h.Processes()) != 0 {
		t.Fatalf("Processes after Close = %+v", h.Processes())
	}
}

// Close, Release and CloseOwner end a waiting terminal as any other: its
// viewers are told, and no process starts in it afterwards.
func TestWaitingTerminalEndsWithItsSlot(t *testing.T) {
	h := newHost(t, Config{})
	owner := SessionOwner("s1")
	open(t, h, owner)

	for _, end := range []struct {
		name string
		do   func()
	}{
		{"Close", func() {
			if err := h.Close(owner, "agent"); err != nil {
				t.Fatal(err)
			}
		}},
		{"Release", func() { h.Release(owner, "agent") }},
	} {
		tm, err := h.Place(owner, "agent", waiting())
		if err != nil {
			t.Fatal(err)
		}
		end.do()
		select {
		case <-tm.Done():
		case <-time.After(testTimeout):
			t.Fatalf("%s left the waiting terminal open", end.name)
		}
		if !tm.Closed() || h.Get(owner, "agent") != nil {
			t.Fatalf("%s: Closed %v, Get %v", end.name, tm.Closed(), h.Get(owner, "agent"))
		}
		if _, err := h.StartWaiting(owner, "agent", sh("cat")); !errors.Is(err, term.ErrClosed) {
			t.Fatalf("StartWaiting after %s err = %v", end.name, err)
		}
		if err := tm.StartProcess(sh("cat")); !errors.Is(err, term.ErrClosed) {
			t.Fatalf("StartProcess after %s err = %v", end.name, err)
		}
	}

	tm, err := h.Place(owner, "agent", waiting())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.CloseOwner(testutil.Context(t, testTimeout), owner); err != nil {
		t.Fatal(err)
	}
	if !tm.Ended() || !tm.Closed() {
		t.Fatal("CloseOwner left the waiting terminal open")
	}
	if _, err := h.StartWaiting(owner, "agent", sh("cat")); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("StartWaiting after CloseOwner err = %v", err)
	}
	if _, err := h.Place(owner, "agent", waiting()); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("Place after CloseOwner err = %v", err)
	}
	if err := h.CloseOwner(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
}
