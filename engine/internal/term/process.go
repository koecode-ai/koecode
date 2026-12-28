// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testguard"
)

// DefaultGrace is how long a process group has between SIGHUP and SIGTERM and
// SIGKILL.
const DefaultGrace = 5 * time.Second

// ErrClosed is returned for operations on a closed process or terminal.
var ErrClosed = errors.New("term: closed")

// Spec says what to run in a PTY.
type Spec struct {
	// Path is the executable (looked up in PATH when it has no slash).
	Path string
	// Args are the arguments, without the program name.
	Args []string
	// Dir is the working directory (the engine's when empty).
	Dir string
	// Env is the environment (os.Environ() when nil). TERM, COLORTERM and, when
	// missing, LANG are set.
	Env []string
	// Cols and Rows are the initial size (80×24 when zero), at most
	// MaxCols×MaxRows.
	Cols, Rows uint16
	// Grace is the time between SIGHUP and SIGTERM and SIGKILL
	// (DefaultGrace when zero).
	Grace time.Duration
	// Label names the process for its Recorder (for example
	// "session/<id>/agent").
	Label string
	// Cgroup, when set, is the directory of a cgroup v2 the process starts
	// in (Linux; the owner's cgroup, platform.Cgroups.ChildDir). When
	// the system cannot start it there, it starts where the engine is.
	Cgroup string
	// EndDescendants: closing the process also ends the process groups
	// (and their sessions) of its descendants that left its group
	// (platform.ProcTree.Detached). For a program that starts commands
	// detached, in groups and sessions of their own (OpenCode's server and
	// its bash tool), so they end with it. Only what still descends from it when it
	// is closed is found: a command whose parent already exited is not.
	EndDescendants bool
	// Stdin, for StartPiped only: the program's stdin is a pipe the
	// caller writes (Piped.Stdin) instead of /dev/null (an agent's server
	// spoken to over stdio).
	Stdin bool
	// Started, when set, is called with the program's pid once it was
	// started, before Start or StartPiped returns and before anything
	// reaps it: a test holds a start there, to look the program up while
	// the call that starts it has not returned.
	Started func(pid int)
	// Tree, when set, is what ending the program signals and waits for in
	// place of the tree it was started as (passed in): a test stands a tree
	// that outlives SIGKILL there, to see the close report it.
	Tree func(*platform.ProcTree) platform.Tree

	// The fields below are for StartTerminal only (Start ignores them);
	// they ride in the spec so that internal/host passes them through
	// without changing its Start.

	// Continue, when set, is a terminal whose screen the new one continues
	// (a project process restarted in the same slot): the new terminal
	// starts with its history, screen and modes, as it is when the new one
	// starts (usually ended), and the new process's output follows it, as
	// if both had written to one emulator. Continue itself is not changed.
	// With Cols and Rows zero the new terminal takes Continue's size.
	Continue *Terminal
	// Preface is written to the new terminal's screen, not to the PTY,
	// before any output of the process: the separator between the screen it
	// continues and the new run. It is part of the dump, but not of the output
	// (viewers, Observer, Scrollback).
	Preface []byte
	// Observer, when set, gets every chunk of the process's output, in
	// order and without gaps, however slow the viewers are. It is called
	// synchronously from the output pump with the terminal locked: it must
	// return quickly, never call the terminal, and not modify the chunk
	// (it may keep it).
	Observer func(chunk []byte)
	// ProgramStatus, when set, makes the terminal speak the OSC 7501
	// Program Status Protocol (programstatus.go): it answers the
	// program's probe itself, before any viewer gets that output, and
	// gives each report, decoded, and each probe it answered
	// (ProgramStatus.Probe), in order. It is called from the output pump
	// once the chunk reached the screen and the viewers, without the
	// terminal locked; it must return quickly.
	ProgramStatus func(ProgramStatus)
	// user is set by UserCommand and LoginShell: the program runs with the
	// user's environment and then these. On Unix the login shell gives it
	// (they are in its line); on Windows the start does (prepareSpec).
	user *AfterProfile
	// Original words before shell quoting, for redacting startup diagnostics.
	userArgs []string
	// Program is the program UserCommand runs through the login shell
	// (Path is then the shell), "" for any other spec: testguard checks it
	// when the spec starts.
	Program string

	// Unwatched, when set, is called on a goroutine of its own each time
	// the last viewer of the running terminal leaves (Viewer.Close): an
	// on-demand viewer's process (OpenCode's TUI) is stopped
	// by its owner then.
	Unwatched func()
}

// Process is a program running in a PTY in its own process group (it leads a
// new session, so pgid == sid == pid). Closing it, or its own exit, ends the
// whole group and every other process of its session (an interactive
// shell's background jobs have process groups of their own): SIGHUP and
// SIGTERM, then SIGKILL after the grace period. It is reaped by
// Process itself, so it never stays a zombie.
type Process struct {
	leader
	pty     ptyConn
	writeMu sync.Mutex
}

// Recorder learns of the process groups the engine starts and ends
// (internal/host records them, so that a later engine run can clean up
// what one that died left, and to tell whose process a pid is).
type Recorder interface {
	// Add is called once the group led by pid exists, before its program
	// runs (platform.TreeSpec.Admit): what the program does first, such as
	// connecting to the engine, already finds it recorded.
	Add(pid int, label string)
	// Remove is called once the whole group is gone, or when its program
	// could not start after Add.
	Remove(pid int)
}

// Start runs spec in a new PTY. rec, when not nil, records the process
// group before the program runs.
func Start(spec Spec, rec Recorder) (*Process, error) {
	if spec.Cols == 0 || spec.Rows == 0 {
		spec.Cols, spec.Rows = 80, 24
	}
	spec.Cols, spec.Rows = ClampSize(spec.Cols, spec.Rows)
	if spec.Grace <= 0 {
		spec.Grace = DefaultGrace
	}
	spec.guard()
	if err := prepareSpec(&spec); err != nil {
		return nil, err
	}
	cmd, tree, f, err := startInPTY(spec, spec.Cgroup, rec)
	if err != nil && spec.Cgroup != "" {
		// An old kernel (no clone3) or a cgroup that went away: the
		// process still starts, outside the cgroup.
		cmd, tree, f, err = startInPTY(spec, "", rec)
	}
	if err != nil {
		return nil, err
	}
	if spec.Started != nil {
		spec.Started(tree.Pid())
	}
	p := &Process{
		leader: newLeader(tree, spec, rec, spec.EndDescendants),
		pty:    f,
	}
	go p.wait(cmd)
	return p, nil
}

// startInPTY starts spec in a new PTY, as the root of a tree with that
// terminal, in the cgroup whose directory is cgroup when it is not empty,
// recorded with rec (when not nil) before its program runs.
func startInPTY(spec Spec, cgroup string, rec Recorder) (*exec.Cmd, *platform.ProcTree, ptyConn, error) {
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = childEnv(spec.Env)
	tree, f, err := startTerminalTree(cmd, platform.TreeSpec{Terminal: true, Cgroup: cgroup, Admit: admit(rec, spec.Label)}, spec.Cols, spec.Rows)
	if err != nil {
		return nil, nil, nil, err
	}
	return cmd, tree, f, nil
}

// childEnv applies the terminal variables the app sets (PTYManager.start).
func childEnv(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+3)
	hasLang := false
	for _, kv := range env {
		switch {
		case strings.HasPrefix(kv, "TERM="), strings.HasPrefix(kv, "COLORTERM="):
			continue
		case strings.HasPrefix(kv, "LANG="):
			hasLang = true
		}
		out = append(out, kv)
	}
	out = append(out, "TERM=xterm-256color", "COLORTERM=truecolor")
	if !hasLang {
		out = append(out, "LANG=en_US.UTF-8")
	}
	return out
}

// Read reads output from the PTY. It fails once the PTY is closed and every
// process holding its other end has exited.
func (p *Process) Read(b []byte) (int, error) { return p.pty.Read(b) }

// Write writes input to the PTY. Concurrent writes are serialised.
func (p *Process) Write(b []byte) (int, error) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	select {
	case <-p.exited:
		return 0, ErrClosed
	default:
	}
	return p.pty.Write(b)
}

// Resize sets the PTY window size; the child gets SIGWINCH.
func (p *Process) Resize(cols, rows uint16) error {
	if cols == 0 || rows == 0 {
		return errors.New("term: invalid size")
	}
	cols, rows = ClampSize(cols, rows)
	return p.pty.Resize(cols, rows)
}

// Size is the PTY's current window size.
func (p *Process) Size() (cols, rows uint16, err error) { return p.pty.Size() }

// Canonical reports whether the child does not read its terminal now: it
// has it in canonical (line) mode, or input written before waits unread.
// False when it cannot be read (the PTY is closed).
func (p *Process) Canonical() bool { return p.pty.Canonical() }

// Closed reports whether Close ended the process: false when its leader
// had already exited by itself, even if Close was called afterwards (the
// terminal calls it to release a PTY still held by a process outside the
// group).
func (p *Process) Closed() bool { return p.closing.Load() }

// Close ends the process group: SIGHUP and SIGTERM to the group and the
// session, SIGKILL after the grace period, and returns once the group is
// gone and the PTY is closed. It is safe to call more than once and after
// the process exited by itself. It returns the ending's error: trees still
// there after SIGKILL (platform.SurvivorsError), also when the process had
// exited by itself and its group was ended then.
func (p *Process) Close() error {
	p.closeOnce.Do(func() {
		p.closeErr = p.stop(false, false, nil)
		_ = p.pty.Close()
	})
	return p.closeErr
}

// guard is testguard's check of the program spec starts: the one
// UserCommand runs through the login shell, else Path.
func (spec *Spec) guard() {
	if spec.Program != "" {
		testguard.Program(spec.Program)
		return
	}
	testguard.Program(spec.Path)
}
