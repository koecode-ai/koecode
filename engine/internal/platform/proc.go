// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "errors"

// ErrNoProcess is returned by ProcessInfo for a pid that does not exist.
var ErrNoProcess = errors.New("platform: no such process")

// ErrProcessDenied is returned by ProcessInfo, on Windows, for a process
// that exists but this one may not open: one above its integrity level
// (an elevated program, for an engine that is not), or one whose DACL
// refuses it. Never on Unix.
var ErrProcessDenied = errors.New("platform: the process may not be opened")

// ProcInfo identifies a live process.
type ProcInfo struct {
	// Start is when the process started, in an OS-specific unit (macOS:
	// microseconds since the epoch; Linux: clock ticks since boot). Only
	// equality matters: it tells a process from a later one that reused its
	// pid.
	Start uint64
	// Zombie is true for a process that exited and was not reaped yet.
	Zombie bool
	// PPID is the parent's pid (1, or launchd's, for a reparented orphan).
	PPID int
	// PGID is the process's group id.
	PGID int
	// SID is the process's session id (0 when it cannot be read).
	SID int
}

// GroupExists reports whether any process is still in process group pgid.
// Zombies count: a group whose members all exited but were not reaped yet
// still exists.
func GroupExists(pgid int) bool {
	return pgid > 0 && signalable(-pgid)
}

// ProcessExists reports whether process pid exists, also when it belongs
// to another user or is a zombie. On Windows, which has no zombies, a
// process that has exited no longer exists.
func ProcessExists(pid int) bool {
	return pid > 0 && signalable(pid)
}

// SessionExists reports whether any process other than a zombie is still in
// session sid.
func SessionExists(sid int) bool { return len(SessionMembers(sid)) > 0 }

// Descendants lists the live descendants of pid (children, theirs…),
// zombies excluded, read from the process table at once: a process that
// was reparented (its parent exited) is no longer found.
func Descendants(pid int) []int {
	children := map[int][]int{}
	for p, pp := range parents() {
		children[pp] = append(children[pp], p)
	}
	var out []int
	queue := []int{pid}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, c := range children[p] {
			if c != p {
				out = append(out, c)
				queue = append(queue, c)
			}
		}
	}
	return out
}
