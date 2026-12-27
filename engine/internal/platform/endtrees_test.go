// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTree is a Tree that goes when it gets the signal it goes on: on
// Terminate, only on Kill, or never. It records when each signal came.
type fakeTree struct {
	pid  int
	goes string // "terminate", "kill" or "never"

	mu         sync.Mutex
	gone       bool
	terminated time.Time
	killed     time.Time
	terminates int // Terminate calls
}

func (f *fakeTree) Pid() int { return f.pid }

func (f *fakeTree) Terminate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terminates++
	f.terminated = time.Now()
	if f.goes == "terminate" {
		f.gone = true
	}
}

func (f *fakeTree) Kill() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.killed = time.Now()
	if f.goes == "terminate" || f.goes == "kill" {
		f.gone = true
	}
}

func (f *fakeTree) Alive() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.gone
}

func (f *fakeTree) signals() (terminated, killed time.Time, terminates int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.terminated, f.killed, f.terminates
}

// A tree that exits on Terminate gets no Kill, and EndTrees returns as soon
// as it is gone, long before the grace period.
func TestEndTreesTreeThatExitsOnTerminate(t *testing.T) {
	tree := &fakeTree{pid: 100, goes: "terminate"}
	start := time.Now()
	if err := EndTrees([]*fakeTree{tree}, start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("EndTrees took %s for a tree gone on Terminate", d)
	}
	if terminated, killed, _ := tree.signals(); terminated.IsZero() || !killed.IsZero() {
		t.Fatalf("terminated at %v, killed at %v: want Terminate and no Kill", terminated, killed)
	}
}

// A tree that ignores Terminate gets Kill at the kill deadline, not
// before, and is gone after it: no error.
func TestEndTreesTreeThatExitsOnlyOnKill(t *testing.T) {
	tree := &fakeTree{pid: 100, goes: "kill"}
	start := time.Now()
	killAt := start.Add(200 * time.Millisecond)
	if err := EndTrees([]*fakeTree{tree}, killAt); err != nil {
		t.Fatal(err)
	}
	terminated, killed, _ := tree.signals()
	if terminated.IsZero() || killed.IsZero() {
		t.Fatalf("terminated at %v, killed at %v: want both", terminated, killed)
	}
	if killed.Before(killAt) {
		t.Fatalf("killed %s before the deadline", killAt.Sub(killed))
	}
}

// EndTrees waits KillWait after Kill and reports the tree that never goes, by
// pid, and only that one; a tree already gone gets no signal.
func TestEndTreesReportsTheTreesThatNeverGo(t *testing.T) {
	never := &fakeTree{pid: 4242, goes: "never"}
	onTerm := &fakeTree{pid: 100, goes: "terminate"}
	onKill := &fakeTree{pid: 101, goes: "kill"}
	gone := &fakeTree{pid: 102, goes: "terminate", gone: true}
	start := time.Now()
	killAt := start.Add(50 * time.Millisecond)
	err := EndTrees([]Tree{never, onTerm, onKill, gone}, killAt)
	survivors, ok := errors.AsType[*SurvivorsError](err)
	if !ok {
		t.Fatalf("EndTrees = %v, want a *SurvivorsError", err)
	}
	if len(survivors.Pids) != 1 || survivors.Pids[0] != never.pid {
		t.Fatalf("survivors %v, want [%d]", survivors.Pids, never.pid)
	}
	if !strings.Contains(err.Error(), strconv.Itoa(never.pid)) {
		t.Fatalf("error %q does not name pid %d", err, never.pid)
	}
	_, killed, _ := never.signals()
	if killed.IsZero() {
		t.Fatal("the tree that never goes got no Kill")
	}
	if waited := time.Since(killed); waited < KillWait {
		t.Fatalf("reported %s after Kill, before KillWait (%s)", waited, KillWait)
	}
	if _, killed, _ := onTerm.signals(); !killed.IsZero() {
		t.Fatal("a tree gone on Terminate got Kill")
	}
	if _, _, n := gone.signals(); n != 0 {
		t.Fatal("a tree already gone got Terminate")
	}
}

// No trees, or none alive: nothing to wait for.
func TestEndTreesNothingAlive(t *testing.T) {
	if err := EndTrees([]*fakeTree(nil), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := EndTrees([]*ProcTree{AdoptTree(1)}, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}
