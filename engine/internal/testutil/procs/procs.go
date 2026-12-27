// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package procs tells the tests whether processes still run. It imports
// internal/platform, so platform's own tests cannot use it.
package procs

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// Running reports whether pid is a process that has not exited. A zombie
// does not count: an orphan reparented to an init that does not reap it
// (PID 1 of a bare container) stays a zombie but runs nothing.
func Running(pid int) bool {
	info, err := platform.ProcessInfo(pid)
	return err == nil && !info.Zombie
}

// WaitExited fails the test if any of pids still runs after timeout
// (orphans are reaped by init asynchronously).
func WaitExited(t testing.TB, timeout time.Duration, pids ...int) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		var left []int
		for _, pid := range pids {
			if Running(pid) {
				left = append(left, pid)
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still running after %v: %v", timeout, left)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
