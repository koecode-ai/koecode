// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"testing"
)

// fakeProcs is a process table for the classifier tests.
type fakeProcs struct {
	procs   map[int]ProcInfo
	cgroups map[int]string
}

func (f fakeProcs) Info(pid int) (ProcInfo, error) {
	if p, ok := f.procs[pid]; ok {
		return p, nil
	}
	return ProcInfo{}, ErrNoProcess
}

func (f fakeProcs) Cgroup(pid int) string { return f.cgroups[pid] }

func TestRootOfAncestry(t *testing.T) {
	if rootsByJob {
		t.Skip("on Windows RootOf decides by Job Object (TestTreeJobHoldsWhatTheRootStarts)")
	}
	// launchd/init (1) → terminal (100, sid 100) → koecode pair (101)
	// engine (200, sid 100) → claude (300, root, sid 300) → bash (301) → tool (302)
	// orphan (400): double fork from 301, reparented to 1, still in sid 300
	// detached (500): setsid from 301, reparented to 1, sid 500
	// reused (600): a process with root 700's pid recorded at another start
	table := fakeProcs{procs: map[int]ProcInfo{
		1:   {Start: 1, PPID: 0, SID: 1},
		100: {Start: 10, PPID: 1, SID: 100},
		101: {Start: 11, PPID: 100, SID: 100},
		200: {Start: 20, PPID: 100, SID: 100},
		300: {Start: 30, PPID: 200, SID: 300},
		301: {Start: 31, PPID: 300, SID: 300},
		302: {Start: 32, PPID: 301, SID: 300},
		400: {Start: 40, PPID: 1, SID: 300},
		500: {Start: 50, PPID: 1, SID: 500},
		700: {Start: 71, PPID: 1, SID: 1},
		701: {Start: 72, PPID: 700, SID: 1},
	}}
	roots := []ProcRoot{{PID: 300, Start: 30}, {PID: 700, Start: 70}, {PID: 800, Start: 80}}
	table.procs[800] = ProcInfo{Start: 80, PPID: 200, SID: 800}
	table.procs[801] = ProcInfo{Start: 81, PPID: 800, SID: 800}

	cases := []struct {
		pid  int
		want int // the root, 0 for none
		why  string
	}{
		{101, 0, "the user's own terminal"},
		{200, 0, "the engine itself"},
		{300, 300, "a session root"},
		{301, 300, "the session's shell"},
		{302, 300, "a tool under the shell"},
		{400, 300, "a double fork that kept the process session"},
		{500, 0, "a setsid escape (the residual risk without cgroups)"},
		{701, 0, "child of a pid reused after the root ended"},
		{801, 800, "a child of another root"},
		{999, 0, "a process that is gone"},
	}
	for _, c := range cases {
		root, ok := RootOf(table, c.pid, roots)
		if got := map[bool]int{true: root.PID}[ok]; got != c.want {
			t.Errorf("pid %d (%s) = %d, want %d", c.pid, c.why, got, c.want)
		}
	}

	if _, ok := RootOf(table, 302, nil); ok {
		t.Error("with no roots nothing has a root")
	}
}

func TestCgroupChild(t *testing.T) {
	base := "/user.slice/user-1000.slice/user@1000.service/app.slice/koecode.service"
	table := fakeProcs{
		procs: map[int]ProcInfo{
			500: {Start: 50, PPID: 1, SID: 500},
			501: {Start: 51, PPID: 1, SID: 501},
			502: {Start: 52, PPID: 1, SID: 502},
		},
		cgroups: map[int]string{
			500: base + "/session-0F3A/sub",
			501: "/user.slice/user-1000.slice/session-3.scope",
			502: base + "/engine",
		},
	}
	if got := CgroupChild(table.Cgroup(500), base); got != "session-0F3A" {
		t.Errorf("a detached process in a session cgroup: child %q", got)
	}
	if got := CgroupChild(table.Cgroup(501), base); got != "" {
		t.Errorf("a logind session-N.scope is outside the engine's cgroup: child %q", got)
	}
	if got := CgroupChild(table.Cgroup(502), base); got != "engine" {
		t.Errorf("the engine's own child cgroup: %q", got)
	}
	if got := CgroupChild(base, base); got != "" {
		t.Errorf("the base itself: %q", got)
	}
}

func TestRootOfCycle(t *testing.T) {
	table := fakeProcs{procs: map[int]ProcInfo{
		10: {Start: 1, PPID: 11, SID: 10},
		11: {Start: 1, PPID: 10, SID: 11},
	}}
	if _, ok := RootOf(table, 10, []ProcRoot{{PID: 99, Start: 1}}); ok {
		t.Error("cycle reported as a root's process")
	}
}

func TestParseCgroupV2(t *testing.T) {
	data := []byte("12:cpu:/foo\n0::/user.slice/koecode.service/session-1\n")
	if got := parseCgroupV2(data); got != "/user.slice/koecode.service/session-1" {
		t.Errorf("got %q", got)
	}
	if got := parseCgroupV2([]byte("3:memory:/x\n")); got != "" {
		t.Errorf("v1 only: got %q", got)
	}
	if CgroupChild("/a/b/session-x", "/a/b/") != "session-x" || CgroupChild("/a/bc/session-x", "/a/b") != "" || CgroupChild("/a/b", "/a/b") != "" {
		t.Error("CgroupChild")
	}
}
