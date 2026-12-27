// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
)

const testTimeout = 10 * time.Second

func newHost(t *testing.T, cfg Config) *Host {
	t.Helper()
	if cfg.Grace == 0 {
		cfg.Grace = 500 * time.Millisecond
	}
	h := New(cfg)
	t.Cleanup(func() {
		h.mu.Lock()
		var owners []Owner
		for o := range h.owners {
			owners = append(owners, o)
		}
		h.mu.Unlock()
		for _, o := range owners {
			_ = h.CloseOwner(context.Background(), o)
		}
	})
	return h
}

func open(t *testing.T, h *Host, o Owner) {
	t.Helper()
	if err := h.Open(o); err != nil {
		t.Fatal(err)
	}
}

func sh(script string) term.Spec {
	return term.Spec{Path: "/bin/sh", Args: []string{"-c", script}}
}

func waitScrollback(t *testing.T, tm *term.Terminal, want string) {
	t.Helper()
	testutil.Eventually(t, "output "+want, testTimeout, func() bool {
		return strings.Contains(string(tm.Scrollback()), want)
	})
}

func TestSlots(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{})
	owner := SessionOwner("s1")
	if _, err := h.Start(owner, "agent", sh("cat")); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("Start before Open err = %v", err)
	}
	open(t, h, owner)
	open(t, h, owner) // again: nothing changes
	if h.Get(owner, "shell") != nil || len(h.Slots(owner)) != 0 {
		t.Fatal("a slot exists before it was started")
	}

	dir := t.TempDir()
	real, _ := filepath.EvalSymlinks(dir)
	spec := sh("pwd -P; cat")
	spec.Dir = dir
	shell, err := h.Ensure(owner, "shell", spec)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.Ensure(owner, "shell", sh("exit 1"))
	if err != nil || again != shell {
		t.Fatalf("second Ensure started another terminal (%v)", err)
	}
	if shell.Slot() != "shell" || h.Get(owner, "shell") != shell {
		t.Fatal("shell slot not recorded")
	}
	waitScrollback(t, shell, real)

	// The process ends by itself: the next Ensure starts a new one.
	if err := shell.Write([]byte{4}); err != nil { // ^D ends cat
		t.Fatal(err)
	}
	select {
	case <-shell.Done():
	case <-time.After(testTimeout):
		t.Fatal("shell did not exit")
	}
	if h.Get(owner, "shell") != nil {
		t.Fatal("ended terminal still returned by Get")
	}
	shell2, err := h.Ensure(owner, "shell", sh("cat"))
	if err != nil || shell2 == shell {
		t.Fatalf("terminal not restarted (%v)", err)
	}

	agent, err := h.Start(owner, "agent", sh("cat"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Start(owner, "agent", sh("cat")); !errors.Is(err, term.ErrRunning) {
		t.Fatalf("second Start err = %v", err)
	}
	web, err := h.Start(owner, "proc:web", sh("cat"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.Slots(owner), ","); got != "agent,proc:web,shell" {
		t.Fatalf("Slots = %s", got)
	}
	// Another owner has slots of its own.
	other := ProjectOwner("p1")
	open(t, h, other)
	if _, err := h.Start(other, "agent", sh("cat")); err != nil {
		t.Fatalf("another owner's agent slot: %v", err)
	}

	if err := h.Close(owner, "shell"); err != nil {
		t.Fatal(err)
	}
	if !shell2.Ended() || h.Get(owner, "shell") != nil {
		t.Fatal("Close left the terminal running")
	}
	if err := h.CloseOwner(testutil.Context(t, testTimeout), owner); err != nil {
		t.Fatal(err)
	}
	if !agent.Ended() || !web.Ended() {
		t.Fatal("CloseOwner left a terminal running")
	}
	if len(h.Slots(owner)) != 0 || len(h.Slots(other)) != 1 {
		t.Fatalf("slots after CloseOwner: %v / %v", h.Slots(owner), h.Slots(other))
	}
	if _, err := h.Start(owner, "agent", sh("cat")); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("Start after CloseOwner err = %v", err)
	}
	if _, err := h.Ensure(owner, "shell", sh("cat")); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("Ensure after CloseOwner err = %v", err)
	}
	// Opened again (a session that restarts), it starts terminals again.
	open(t, h, owner)
	if _, err := h.Start(owner, "agent", sh("cat")); err != nil {
		t.Fatalf("Start after reopening: %v", err)
	}
}

func TestOpenRejectsBadOwners(t *testing.T) {
	h := newHost(t, Config{})
	for _, o := range []Owner{{}, {Kind: "user", ID: "x"}, {Kind: OwnerSession}, {Kind: OwnerSession, ID: "a/b"}, {Kind: OwnerProject, ID: ".."}} {
		if err := h.Open(o); !errors.Is(err, ErrBadOwner) {
			t.Errorf("Open(%+v) err = %v", o, err)
		}
	}
}

func TestCloseOwnerHonoursContext(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{Grace: 2 * time.Second})
	owner := SessionOwner("s1")
	open(t, h, owner)
	// A process that ignores SIGHUP and SIGTERM lasts the whole grace.
	tm, err := h.Start(owner, "agent", sh(`trap "" HUP TERM; echo ready; while :; do sleep 1; done`))
	if err != nil {
		t.Fatal(err)
	}
	waitScrollback(t, tm, "ready")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := h.CloseOwner(ctx, owner); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CloseOwner err = %v, want the context's", err)
	}
	select {
	case <-tm.Done():
	case <-time.After(testTimeout):
		t.Fatal("the close did not go on in the background")
	}
}

// Release frees the slot at once and ends its process in the background;
// CloseOwner waits for it.
func TestReleaseEndsInTheBackground(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{Grace: time.Second})
	owner := SessionOwner("s1")
	open(t, h, owner)
	tm, err := h.Start(owner, "shell", sh(`trap "" HUP TERM; echo ready; while :; do sleep 1; done`))
	if err != nil {
		t.Fatal(err)
	}
	waitScrollback(t, tm, "ready")
	start := time.Now()
	h.Release(owner, "shell")
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("Release took %v", took)
	}
	if h.Get(owner, "shell") != nil {
		t.Fatal("the slot is still taken")
	}
	if tm.Ended() {
		t.Fatal("the process ended at once: the test does not exercise a slow end")
	}
	if err := h.CloseOwner(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
	if !tm.Ended() {
		t.Fatal("CloseOwner returned before the released process ended")
	}
}

// OwnerOf finds the owner of a grandchild of the terminal's process (sh -c
// 'sleep' under the agent), for a session and for a project.
func TestOwnerOfGrandchild(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{})
	for _, owner := range []Owner{SessionOwner("0f3a"), ProjectOwner("p1")} {
		open(t, h, owner)
		pidFile := filepath.Join(t.TempDir(), "pid")
		spec := sh(`sh -c 'sleep 300 & echo $! > "$PIDFILE"; wait' & wait`)
		spec.Env = append(os.Environ(), "PIDFILE="+pidFile)
		tm, err := h.Start(owner, "agent", spec)
		if err != nil {
			t.Fatal(err)
		}
		grandchild := testutil.ReadPid(t, pidFile, testTimeout)
		if info, err := platform.ProcessInfo(grandchild); err != nil || info.PPID == tm.Process().Pid() {
			t.Fatalf("pid %d is not a grandchild of %d (%+v, %v)", grandchild, tm.Process().Pid(), info, err)
		}
		for _, pid := range []int{tm.Process().Pid(), grandchild} {
			if got, ok := h.OwnerOf(pid); !ok || got != owner {
				t.Errorf("OwnerOf(%d) = %v %v, want %v", pid, got, ok, owner)
			}
		}
	}
	if o, ok := h.OwnerOf(os.Getpid()); ok {
		t.Errorf("the engine itself has owner %v", o)
	}
	if err := h.CloseOwner(testutil.Context(t, testTimeout), SessionOwner("0f3a")); err != nil {
		t.Fatal(err)
	}
	if len(h.Processes()) != 1 || *h.Processes()[0].Owner != ProjectOwner("p1") {
		t.Fatalf("Processes after closing the session = %+v", h.Processes())
	}
}

// fakeProcs is a process table with cgroups only.
type fakeProcs map[int]string

func (fakeProcs) Info(int) (platform.ProcInfo, error) {
	return platform.ProcInfo{}, platform.ErrNoProcess
}
func (f fakeProcs) Cgroup(pid int) string { return f[pid] }

// With cgroups the owner is the one whose cgroup holds the process, also
// one that escaped its terminal with setsid.
func TestOwnerOfByCgroup(t *testing.T) {
	base := "/user.slice/koecode.service"
	h := newHost(t, Config{
		Cgroups: &platform.Cgroups{Path: base, Dir: t.TempDir()},
		Procs: fakeProcs{
			500: base + "/project-p1/sub",
			501: base + "/session-0f3a",
			502: base + "/session-",
			503: base + "/engine",
			504: "/user.slice/session-3.scope",
		},
	})
	cases := map[int]Owner{500: ProjectOwner("p1"), 501: SessionOwner("0f3a")}
	for pid := 500; pid <= 505; pid++ {
		got, ok := h.OwnerOf(pid)
		want, wantOK := cases[pid]
		if ok != wantOK || got != want {
			t.Errorf("OwnerOf(%d) = %v %v, want %v %v", pid, got, ok, want, wantOK)
		}
	}
}

func TestIndependentOwnerStarts(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{})
	slow, fast := SessionOwner("slow"), SessionOwner("fast")
	open(t, h, slow)
	open(t, h, fast)
	entered, release := make(chan struct{}), make(chan struct{})
	spec := sh("true")
	spec.Started = func(int) { close(entered); <-release }
	done := make(chan error, 1)
	go func() { _, err := h.StartPiped(slow, "agent", spec); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("start did not wait: %v", err)
	case <-time.After(testTimeout):
		close(release)
		t.Fatal("no start")
	}
	other := make(chan error, 1)
	go func() { _, err := h.Start(fast, "agent", sh("true")); other <- err }()
	select {
	case err := <-other:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(testTimeout):
		t.Error("one owner blocked another")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
