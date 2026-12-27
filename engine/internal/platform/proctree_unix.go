// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

var errNoCgroups = errors.New("platform: cgroups not supported")

// treeSys: on Unix a tree is its root's process group and session, which
// the root's pid names; nothing else is kept.
type treeSys struct{}

// adoptedSys: an adopted tree is its root's pid alone.
func adoptedSys(int) treeSys { return treeSys{} }

// killedByEngine: on Unix a kill is a signal (ExitStatus reads it), never
// an exit code.
func killedByEngine(int) bool { return false }

// startTree is StartTree on Unix.
func startTree(cmd *exec.Cmd, spec TreeSpec, start func(*exec.Cmd) error) (*ProcTree, error) {
	attr, release, err := treeAttr(spec)
	if err != nil {
		return nil, err
	}
	defer release()
	cmd.SysProcAttr = attr
	if start == nil {
		start = (*exec.Cmd).Start
	}
	if spec.Admit != nil || spec.LowPriority {
		// Hold the root so even its first child inherits the lower priority.
		err = startHeld(cmd, start, func(pid int) func() {
			if spec.LowPriority {
				lowerPriority(pid)
			}
			if spec.Admit != nil {
				return spec.Admit(pid)
			}
			return nil
		})
	} else {
		err = start(cmd)
	}
	if err != nil {
		return nil, err
	}
	return &ProcTree{root: cmd.Process.Pid, hangup: spec.Terminal}, nil
}

// treeAttr is how a tree's root starts: in a new session, so it leads its
// own process group (pgid == pid, kill(-pid) reaches all it started) and
// has no controlling terminal it could prompt on, or, with spec.Terminal,
// takes its stdin (fd 0) as one. release closes what it opened for the
// start (the cgroup's folder). The root starts with SIGHUP and SIGINT in
// their default action (defaultChildSignals).
func treeAttr(spec TreeSpec) (attr *syscall.SysProcAttr, release func(), err error) {
	defaultChildSignals()
	attr = &syscall.SysProcAttr{Setsid: true}
	if spec.Terminal {
		attr.Setctty, attr.Ctty = true, 0
	}
	if !spec.Outlive {
		setDeathSignal(attr)
	}
	if spec.Cgroup == "" {
		return attr, func() {}, nil
	}
	if !cgroupsSupported {
		return nil, nil, errNoCgroups
	}
	dir, err := os.Open(spec.Cgroup)
	if err != nil {
		return nil, nil, err
	}
	setCgroup(attr, int(dir.Fd()))
	return attr, func() { _ = dir.Close() }, nil
}

// LowNice is the niceness of a tree started with TreeSpec.LowPriority.
const LowNice = 10

// lowerPriority gives the process group root leads LowNice. A group that
// is already gone has nothing to lower.
func lowerPriority(root int) {
	_ = unix.Setpriority(unix.PRIO_PGRP, root, LowNice)
}

// Terminate asks the tree to end: SIGHUP when it has a terminal (an
// interactive shell does not ignore it, it ignores SIGTERM), then SIGTERM
// (for what ignores SIGHUP, nohup), to its process group and every other
// process of its session (an interactive shell's background jobs have
// process groups of their own).
func (t *ProcTree) Terminate() {
	if t.hangup {
		t.signal(syscall.SIGHUP)
	}
	t.signal(syscall.SIGTERM)
}

// Kill sends SIGKILL to the tree's process group and session.
func (t *ProcTree) Kill() { t.signal(syscall.SIGKILL) }

// KillRoot sends SIGKILL to the tree's root alone, not to the rest of its
// group or session. A root that is already exiting, or dead and not yet
// reaped, keeps the status it exits with.
func (t *ProcTree) KillRoot() {
	if t.root > 1 {
		_ = syscall.Kill(t.root, syscall.SIGKILL)
	}
}

func (t *ProcTree) signal(sig syscall.Signal) {
	if t.root <= 1 {
		return
	}
	_ = syscall.Kill(-t.root, sig)
	for _, pid := range SessionMembers(t.root) {
		_ = syscall.Kill(pid, sig)
	}
}

// Alive reports whether the tree's process group (zombies count) or
// session still has members.
func (t *ProcTree) Alive() bool {
	return t.root > 1 && (GroupExists(t.root) || SessionExists(t.root))
}

// Detached are the trees of the root's descendants that left its process
// group (a command started with setsid or in a job of its own), as the
// process table shows them now: ending the tree does not reach those that
// left its session, and a descendant whose parent exited is no longer
// found. They are ended as the tree is (with SIGHUP when it has a
// terminal).
func (t *ProcTree) Detached() []*ProcTree {
	if t.root <= 1 {
		return nil
	}
	var out []*ProcTree
	seen := map[int]bool{t.root: true}
	for _, pid := range Descendants(t.root) {
		pgid, err := unix.Getpgid(pid)
		if err != nil || pgid <= 1 || seen[pgid] {
			continue
		}
		seen[pgid] = true
		out = append(out, &ProcTree{root: pgid, hangup: t.hangup})
	}
	return out
}
