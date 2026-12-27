// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package host

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
)

// heldStart starts, through start, a program whose descendant writes its
// own pid to a FIFO as its first action, with the call that starts it held
// once the program was started (term.Spec.Started) until the returned
// release runs. It returns that pid, read while the call is still held.
func heldStart(t *testing.T, start func(term.Spec) error) (pid int, release func()) {
	t.Helper()
	fifo := filepath.Join(t.TempDir(), "pid")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	held := make(chan struct{})
	free := make(chan struct{})
	startErr := make(chan error, 1)
	spec := term.Spec{
		Path: "/bin/sh",
		// The trailing «:» keeps the outer shell from exec'ing the inner
		// one: the pid written is a descendant of the leader.
		Args: []string{"-c", `sh -c 'echo $$ >"$KOE_PID_FIFO"; exec sleep 60'; :`},
		Env:  append(os.Environ(), "KOE_PID_FIFO="+fifo),
		Started: func(int) {
			close(held)
			<-free
		},
	}
	go func() { startErr <- start(spec) }()
	select {
	case <-held:
	case err := <-startErr:
		t.Fatalf("start: %v", err)
	}
	var once bool
	release = func() {
		if once {
			return
		}
		once = true
		close(free)
		if err := <-startErr; err != nil {
			t.Errorf("start: %v", err)
		}
	}
	t.Cleanup(release)
	f, err := os.Open(fifo) // blocks until the descendant opens it to write
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if pid, err = strconv.Atoi(strings.TrimSpace(string(b))); err != nil {
		t.Fatalf("pid %q: %v", b, err)
	}
	return pid, release
}

// The host records a program's process group before the program can run (a
// held start). A program may ask the engine who it is as its first action (a
// plan agent connecting), so a descendant of a program whose start call has
// not returned yet is its owner's at once, and a pid of nobody is answered at
// once while a start is held.
func TestOwnerOfBeforeTheStartReturns(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(h *Host, owner Owner, spec term.Spec) error
	}{
		{"piped", func(h *Host, owner Owner, spec term.Spec) error {
			_, err := h.StartPiped(owner, "agent", spec)
			return err
		}},
		{"terminal", func(h *Host, owner Owner, spec term.Spec) error {
			_, err := h.Start(owner, "agent", spec)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost(t, Config{})
			owner := Owner{Kind: OwnerRun, ID: "job-" + tc.name}
			open(t, h, owner)
			pid, release := heldStart(t, func(spec term.Spec) error { return tc.start(h, owner, spec) })

			if o, ok := h.OwnerOf(pid); !ok || o != owner {
				t.Errorf("OwnerOf(%d) while its start is held = %v %v, want %v", pid, o, ok, owner)
			}
			began := time.Now()
			if o, ok := h.OwnerOf(os.Getpid()); ok {
				t.Errorf("OwnerOf(the test) = %v, want nobody's", o)
			}
			if d := time.Since(began); d >= 50*time.Millisecond {
				t.Errorf("OwnerOf of a pid of nobody took %s while a start was held", d)
			}
			release()
			if o, ok := h.OwnerOf(pid); !ok || o != owner {
				t.Errorf("OwnerOf(%d) after the start = %v %v, want %v", pid, o, ok, owner)
			}
			if err := h.CloseOwner(context.Background(), owner); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A program that cannot start (here a file that is not executable) is
// recorded before it runs and taken back when its exec fails: nothing
// stays among the roots or in the tracker file, the error is exec's, and
// the slot is free for the next start.
func TestFailedStartLeavesNothingRecorded(t *testing.T) {
	tracker, err := OpenTracker(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newHost(t, Config{Tracker: tracker})
	owner := Owner{Kind: OwnerRun, ID: "job-1"}
	open(t, h, owner)
	notExec := filepath.Join(t.TempDir(), "prog")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartPiped(owner, "agent", term.Spec{Path: notExec}); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("StartPiped(not executable) err = %v, want a permission error", err)
	}
	if _, err := h.Start(owner, "shell", term.Spec{Path: notExec}); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("Start(not executable) err = %v, want a permission error", err)
	}
	if g := h.Processes(); len(g) != 0 {
		t.Fatalf("Processes after failed starts = %+v", g)
	}
	if g := tracker.Live(); len(g) != 0 {
		t.Fatalf("tracker after failed starts = %+v", g)
	}
	p, err := h.StartPiped(owner, "agent", term.Spec{Path: "/bin/sh", Args: []string{"-c", "exit 0"}})
	if err != nil {
		t.Fatalf("StartPiped after a failed one: %v", err)
	}
	go func() { _, _ = io.Copy(io.Discard, p.Stdout()) }()
	go func() { _, _ = io.Copy(io.Discard, p.Stderr()) }()
	<-p.Done()
}
