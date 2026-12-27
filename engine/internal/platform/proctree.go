// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"koecode.ai/engine/internal/testguard"
)

// TreeSpec says how StartTree starts the root of a process tree.
type TreeSpec struct {
	// Terminal: the root takes its stdin (a PTY) as its controlling
	// terminal, and ending the tree hangs it up first (SIGHUP), as closing
	// a terminal does.
	Terminal bool
	// Cgroup, when set, is the directory of a cgroup v2 the root starts in
	// (Linux; Cgroups.ChildDir). StartTree fails on a system that cannot
	// start it there; the caller may start it again without one.
	Cgroup string
	// LowPriority: the tree runs below the engine's priority, for work
	// nobody waits for: on Unix a niceness of LowNice for its process
	// group, set before the root runs its program and inherited by its
	// children; on Windows the priority class
	// below normal, given when the process is created.
	LowPriority bool
	// Outlive: the root does not end when the process that started it
	// does (on Linux, no Pdeathsig). For a test fake that leaves a tree
	// behind, as a CLI's tool can; the engine's own trees never set it.
	Outlive bool
	// Admit, when set, is told the root's pid before the root can run its
	// program: StartTree starts it held, as this binary in a trampoline
	// (heldEnv), and lets it exec cmd's program only once Admit returned,
	// so whoever looks the pid up (host.OwnerOf) finds it already
	// recorded. When the program then cannot start, StartTree reaps the
	// trampoline, runs the func Admit returned (when not nil) and returns
	// the error. A binary that starts held trees must link this package,
	// whose init is the trampoline.
	Admit func(pid int) (undo func())
	// Console, on Windows, is the pseudoconsole the root starts attached
	// to, as its terminal: Terminal is implied, ending the tree hangs it up
	// (Console.Hangup) and StartTree starts the root itself (start must be
	// nil) and sets cmd.Process, so that cmd.Wait reaps it. Nil elsewhere,
	// where a terminal is the root's stdin.
	Console *Console
}

// ProcTree is a process the engine started, or adopted from an earlier run,
// with everything it started: on Unix its process group and session, which
// it leads (pgid == sid == pid). It is the one way the engine ends a tree
// of processes.
type ProcTree struct {
	root int
	// hangup: Terminate sends SIGHUP before SIGTERM (TreeSpec.Terminal).
	hangup bool
	// sys is what the system keeps of the tree besides its root: on
	// Windows, its Job Object and its console.
	sys treeSys
}

// sweepPoll is how often a tree is checked while waiting for it to go: the
// engine cannot wait(2) on the members of a tree it did not start or that
// are not its children, so EndTrees polls Alive.
const sweepPoll = 20 * time.Millisecond

// KillWait is the limit EndTrees gives a tree to go after SIGKILL: members
// already dead but not yet reaped by their parent (or by init) keep a group
// in the process table a little longer. A tree still there after it is
// reported (SurvivorsError), never waited for again.
const KillWait = time.Second

// StartTree starts cmd as the root of a tree of its own, as spec says, with
// start (cmd.Start when nil; a PTY passes its own, which keeps the
// SysProcAttr StartTree set), held until spec.Admit returned when it is
// set. On Linux the root gets SIGTERM when the engine dies (Pdeathsig),
// unless spec.Outlive; macOS has no equivalent, and the engine cleans
// those trees up when it starts again (AdoptTree). On Windows the tree is a
// Job Object the root is in from its first instruction, and the system
// ends it when the engine dies (unless spec.Outlive); start must be nil
// there.
func StartTree(cmd *exec.Cmd, spec TreeSpec, start func(*exec.Cmd) error) (*ProcTree, error) {
	testguard.Program(cmd.Path)
	return startTree(cmd, spec, start)
}

// AdoptTree is the tree whose root is (or was) root: one an earlier run of
// the engine left. Whether it had a terminal is not known, so Terminate
// hangs it up as one. A root of 1 or less is no tree: signalling it does
// nothing.
func AdoptTree(root int) *ProcTree {
	return &ProcTree{root: root, hangup: true, sys: adoptedSys(root)}
}

// Pid is the root's pid (on Unix, also its process group and session id).
func (t *ProcTree) Pid() int { return t.root }

// Stop ends the tree and the trees of its descendants that left it
// (Detached, found before anything is signalled), as EndTrees does with a
// kill deadline grace from now.
func (t *ProcTree) Stop(grace time.Duration) error {
	return EndTrees(append(t.Detached(), t), time.Now().Add(grace))
}

// Tree is what EndTrees ends: a *ProcTree, or what stands for one in a
// test.
type Tree interface {
	Pid() int
	Terminate()
	Kill()
	Alive() bool
}

// SurvivorsError is what EndTrees returns when trees were still there
// KillWait after SIGKILL: Pids are their roots (on Unix, their process
// groups).
type SurvivorsError struct {
	Pids []int
}

func (e *SurvivorsError) Error() string {
	ids := make([]string, len(e.Pids))
	for i, pid := range e.Pids {
		ids[i] = strconv.Itoa(pid)
	}
	return fmt.Sprintf("process trees still alive %s after SIGKILL: %s", KillWait, strings.Join(ids, ", "))
}

// EndTrees is the one way the engine ends process trees. The trees still
// there get Terminate; EndTrees waits until they are all gone, or until
// killAt (the grace period they get to exit cleanly, or an earlier
// deadline the caller was given), sends Kill to those still there, and
// waits for them for at most KillWait. It returns once every tree is gone,
// nil, or a *SurvivorsError naming those still there after that wait.
func EndTrees[T Tree](trees []T, killAt time.Time) error {
	var alive []T
	for _, t := range trees {
		if t.Alive() {
			t.Terminate()
			alive = append(alive, t)
		}
	}
	if alive = waitGone(alive, killAt); len(alive) == 0 {
		return nil
	}
	for _, t := range alive {
		t.Kill()
	}
	if alive = waitGone(alive, time.Now().Add(KillWait)); len(alive) == 0 {
		return nil
	}
	err := &SurvivorsError{}
	for _, t := range alive {
		err.Pids = append(err.Pids, t.Pid())
	}
	return err
}

// waitGone waits until every tree of trees is gone, or until deadline, and
// returns those still there.
func waitGone[T Tree](trees []T, deadline time.Time) []T {
	PollUntil(deadline, sweepPoll, func() bool {
		trees = slices.DeleteFunc(trees, func(t T) bool { return !t.Alive() })
		return len(trees) == 0
	})
	return trees
}

// FirstLine is the first non-empty line of a command's output, trimmed:
// what a message quotes of it. "" when it printed nothing.
func FirstLine(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// ExitStatus is the exit status of a cmd.Wait error: 0 for nil, the
// negative signal number when a signal killed the process (on Windows,
// -SIGKILL for a process the engine killed: Kill, KillRoot), -1 when it is
// not known (the process could not be waited for).
func ExitStatus(err error) int {
	if err == nil {
		return 0
	}
	ee, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return -1
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return -int(ws.Signal())
	}
	if killedByEngine(ee.ExitCode()) {
		return -int(syscall.SIGKILL)
	}
	return ee.ExitCode()
}
