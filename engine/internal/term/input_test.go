// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestCanonicalFollowsTheChild checks that the master reports the child's
// line discipline: canonical at start, raw after `stty raw`.
func TestCanonicalFollowsTheChild(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `echo start; read go; stty raw -echo; echo raw; sleep 30`)
	v, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	readOutputUntil(t, v, "start")
	if !term.Canonical() {
		t.Fatal("Canonical() = false before stty raw")
	}
	ctx, cancel := context.WithTimeout(context.Background(), eventTimeout)
	defer cancel()
	if err := term.WriteWait(ctx, []byte("x\n")); err != nil {
		t.Fatalf("WriteWait: %v", err)
	}
	readOutputUntil(t, v, "raw")
	deadline := time.Now().Add(eventTimeout)
	for term.Canonical() {
		if time.Now().After(deadline) {
			t.Fatal("Canonical() still true after stty raw")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A raw terminal whose program does not read it for a moment: Canonical is
// true from the write until the program read the last byte of it, and false
// before anything is written, on every check.
func TestCanonicalWhileInputIsUnread(t *testing.T) {
	needsSh(t)
	dir := t.TempDir()
	go1, go2 := filepath.Join(dir, "go1"), filepath.Join(dir, "go2")
	wait := func(f string) string { return "while [ ! -e '" + f + "' ]; do sleep 0.02; done; " }
	term := startTerm(t, "stty raw -echo; echo raw; "+
		wait(go1)+"dd bs=1 count=3 2>/dev/null; echo :part; "+
		wait(go2)+"dd bs=1 count=2 2>/dev/null; echo :rest; sleep 30")
	v, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	readOutputUntil(t, v, "raw")
	check := func(when string, want bool) {
		t.Helper()
		for range 100 {
			if term.Canonical() != want {
				t.Fatalf("Canonical() = %v %s", !want, when)
			}
		}
	}
	touch := func(f string) {
		t.Helper()
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check("with nothing written", false)
	ctx, cancel := context.WithTimeout(context.Background(), eventTimeout)
	defer cancel()
	if err := term.WriteWait(ctx, []byte("abcde")); err != nil {
		t.Fatal(err)
	}
	check("with the input unread", true)
	touch(go1)
	readOutputUntil(t, v, "abc:part")
	check("with part of the input unread", true)
	touch(go2)
	readOutputUntil(t, v, "de:rest")
	check("with the input read", false)
}

// TestWriteWaitKeepsOrder checks that WriteWait goes after earlier writes
// and fails once the terminal is closed.
func TestWriteWaitKeepsOrder(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `stty -echo; read a; read b; echo "got:$a:$b"; sleep 30`)
	v, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	if err := term.Write([]byte("one\n")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), eventTimeout)
	defer cancel()
	if err := term.WriteWait(ctx, []byte("two\n")); err != nil {
		t.Fatalf("WriteWait: %v", err)
	}
	readOutputUntil(t, v, "got:one:two")
	_ = term.Close()
	if err := term.WriteWait(ctx, []byte("late\n")); err == nil {
		t.Fatal("WriteWait after Close succeeded")
	}
}

// Input to a process that does not read it waits up to maxPendingInput;
// past it a write is dropped whole with ErrInputFull, and once the process
// reads again the queue takes input again.
func TestPendingInputIsBounded(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `stty raw -echo; echo ready; sleep 2; cat >/dev/null`)
	v, _ := subscribe(t, term, SubscribeOptions{ID: "a"})
	readOutputUntil(t, v, "ready")
	chunk := make([]byte, 64<<10)
	written := 0
	var err error
	for written <= 2*maxPendingInput {
		if err = term.Write(chunk); err != nil {
			break
		}
		written += len(chunk)
	}
	if !errors.Is(err, ErrInputFull) {
		t.Fatalf("after %d bytes the write said %v, want ErrInputFull", written, err)
	}
	if written > maxPendingInput+len(chunk)+(1<<20) {
		t.Fatalf("%d bytes were taken, over %d and what the PTY holds", written, maxPendingInput)
	}
	// cat reads it all: the queue takes input again, and once a write that
	// waits for the PTY returns, it is empty.
	ctx, cancel := context.WithTimeout(context.Background(), eventTimeout)
	defer cancel()
	for {
		err := term.WriteWait(ctx, []byte("x"))
		if err == nil {
			break
		}
		if !errors.Is(err, ErrInputFull) || ctx.Err() != nil {
			t.Fatalf("the queue never took input again: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A write larger than the bound goes into an empty queue whole.
	if err := term.WriteWait(ctx, make([]byte, maxPendingInput+1)); err != nil {
		t.Fatalf("a large write into an empty queue: %v", err)
	}
}
