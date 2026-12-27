// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"os/exec"
	"runtime"
	"testing"

	"golang.org/x/sys/unix"
)

// niceness is the niceness of pid (0 for this process): getpriority(2)
// gives it as it is on macOS, and as 20 minus it on Linux.
func niceness(t *testing.T, pid int) int {
	t.Helper()
	p, err := unix.Getpriority(unix.PRIO_PROCESS, pid)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" {
		return 20 - p
	}
	return p
}

// A tree started with LowPriority runs at LowNice (or at the engine's own
// niceness, when that is lower still), started held or not; one without
// it at the engine's.
func TestStartTreeLowPriority(t *testing.T) {
	own := niceness(t, 0)
	for _, tc := range []struct {
		name      string
		low, held bool
	}{{"low", true, false}, {"low held", true, true}, {"normal", false, false}} {
		cmd := exec.Command("sleep", "30")
		spec := TreeSpec{LowPriority: tc.low}
		if tc.held {
			spec.Admit = func(int) func() { return nil }
		}
		tree, err := StartTree(cmd, spec, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := niceness(t, tree.Pid())
		tree.Kill()
		_ = cmd.Wait()
		want := own
		if tc.low {
			want = max(own, LowNice)
		}
		if got != want {
			t.Errorf("%s: niceness %d, want %d", tc.name, got, want)
		}
	}
}
