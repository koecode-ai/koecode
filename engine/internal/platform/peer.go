// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"runtime"
	"strings"
)

// PeerRole is what a local client is, by its code signature.
// What each role may call is the rpc layer's rule (../protocol/schema/koewire/README.md,
// «Who may call a method»).
type PeerRole string

const (
	// RoleMacApp is the KoeCode Mac app, signed by Think Big Labs.
	RoleMacApp PeerRole = "mac-app"
	// RoleCLI is anything else: koecode commands, scripts, other tools.
	RoleCLI PeerRole = "cli"
)

// GrantsDesktopApp is whether this system gives the desktop_app role to a
// local client that declares itself the KoeCode desktop app (the Koe-Client
// header): Linux and Windows, where the app is not told from
// any other process of the user by a code signature, do; macOS never does,
// in any build (the Mac app is told by its signature, mac_app). Tests
// replace it to judge the admission of either on any system.
var GrantsDesktopApp = runtime.GOOS == "linux" || runtime.GOOS == "windows"

// PeerCred is who is at the other end of the local socket: a Unix socket,
// or Windows' named pipe.
type PeerCred struct {
	// UID is the peer's user on Unix; 0 on Windows, which has SID.
	UID int
	PID int
	// SID is the peer's user on Windows, read on the engine's end from the
	// token the client opened the pipe with, and on a client's from the
	// server's process; "" elsewhere.
	SID string
	// Proc, on Windows, is the peer's process (its creation time, whether
	// it exited) as read when it was accepted; nil elsewhere, where the
	// caller reads it by its pid (ProcessInfo), and for an Elevated peer.
	Proc *ProcInfo
	// Integrity, on Windows, is the peer's mandatory integrity level, the
	// RID of its token's label (medium, 0x2000, for
	// a program the user runs; high, 0x3000, elevated; low, 0x1000, in a
	// sandbox); 0 elsewhere.
	Integrity uint32
	// Elevated, on Windows' engine's end, is a client above this process's
	// integrity level (an elevated program of the user, for an engine that
	// is not), whose process Windows does not let this one open: its user,
	// integrity and pid are known, its process is not (Proc is nil:
	// ProcessInfo gives ErrProcessDenied). False elsewhere.
	Elevated bool
	// AuditToken is the macOS audit token of the peer, which names the
	// process exactly (pid and pid version); nil elsewhere, and on a macOS
	// build without cgo.
	AuditToken *AuditToken
}

// AuditToken is macOS's audit_token_t.
type AuditToken [8]uint32

// PID is the token's process id (val[5]).
func (t AuditToken) PID() int { return int(t[5]) }

// PIDVersion is the token's pid generation (val[7]), which changes when a pid
// is reused.
func (t AuditToken) PIDVersion() int { return int(t[7]) }

// ErrNotUnix is returned by PeerCredentials for a connection that is not
// the local socket's (a Unix socket, or Windows' named pipe).
var ErrNotUnix = errors.New("platform: not a local socket connection")

// ErrPeerGone is returned by PeerCredentials, on macOS and Windows, for a
// peer that hung up before its connection was accepted: its pid, or its
// process, can no longer be read. Linux keeps the pid of a closed peer, so
// it never returns it.
var ErrPeerGone = errors.New("platform: the peer hung up before it was accepted")

// ProcRoot is a process the engine started (an agent CLI, a slot's shell, a
// project's process): the root of a process tree. Each one leads its own
// process session (setsid), whose id is its pid.
type ProcRoot struct {
	PID   int
	Start uint64
}

// ProcTable reads the processes of the system. Tests inject a fake one.
type ProcTable interface {
	// Info returns pid's parent, session and start time, or ErrNoProcess.
	Info(pid int) (ProcInfo, error)
	// Cgroup returns pid's cgroup v2 path ("/user.slice/…"), or "" when
	// there is none (macOS, cgroup v1, or the pid is gone).
	Cgroup(pid int) string
}

// SystemProcs is the real process table.
var SystemProcs ProcTable = systemProcs{}

type systemProcs struct{}

func (systemProcs) Info(pid int) (ProcInfo, error) { return ProcessInfo(pid) }
func (systemProcs) Cgroup(pid int) string          { return processCgroup(pid) }

// maxAncestry bounds the parent walk, against a cycle in a fake or racy table.
const maxAncestry = 512

// RootOf returns the root, among roots, that process pid descends from
// (procs is SystemProcs when nil):
//   - pid or one of its ancestors is a root, matched by pid and start time
//     so that a reused pid does not count;
//   - or pid, or an ancestor, is in the process session a root leads: a
//     double fork without setsid is reparented to init but keeps it.
//
// A process that vanished while being walked is judged on what was read. A
// process that escaped with setsid is only found through its cgroup
// (CgroupChild).
//
// On Windows it is decided by membership alone, not by the parents (procs
// is not read): pid belongs to the root whose Job Object it is in, the
// root matched by pid and creation time (StartTree made the job, and
// nothing leaves it).
func RootOf(procs ProcTable, pid int, roots []ProcRoot) (ProcRoot, bool) {
	if rootsByJob {
		return rootByJob(pid, roots)
	}
	if procs == nil {
		procs = SystemProcs
	}
	byPID := make(map[int]uint64, len(roots))
	for _, r := range roots {
		if r.PID > 1 {
			byPID[r.PID] = r.Start
		}
	}
	if len(byPID) == 0 {
		return ProcRoot{}, false
	}
	for i, p := 0, pid; i < maxAncestry && p > 1; i++ {
		info, err := procs.Info(p)
		if err != nil {
			return ProcRoot{}, false
		}
		if start, ok := byPID[p]; ok && start == info.Start {
			return ProcRoot{PID: p, Start: start}, true
		}
		if start, ok := byPID[info.SID]; ok && info.SID > 1 {
			// A process session cannot outlive the reuse of its id: while
			// the session exists no new process gets that pid, so the
			// root with that pid is its leader.
			return ProcRoot{PID: info.SID, Start: start}, true
		}
		if info.PPID == p {
			return ProcRoot{}, false
		}
		p = info.PPID
	}
	return ProcRoot{}, false
}

// CgroupChild returns the first component of the cgroup path below base
// ("session-…" for base/session-…/sub), or "" when path is not below it.
func CgroupChild(path, base string) string {
	if path == "" || base == "" {
		return ""
	}
	base = strings.TrimSuffix(base, "/")
	rest, ok := strings.CutPrefix(path, base+"/")
	if !ok {
		return ""
	}
	first, _, _ := strings.Cut(rest, "/")
	return first
}

// parseCgroupV2 returns the unified (cgroup v2) path of a /proc/<pid>/cgroup
// file: the line `0::<path>`.
func parseCgroupV2(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		if p, ok := strings.CutPrefix(line, "0::"); ok {
			return strings.TrimSpace(p)
		}
	}
	return ""
}
