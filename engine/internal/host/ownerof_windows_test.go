// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
)

// On Windows a process is its owner's by the job it is in, also one its
// program started detached (Start-Process), and closing the owner ends it.
func TestOwnerOfByJob(t *testing.T) {
	h := newHost(t, Config{})
	owner := SessionOwner("0f3a")
	open(t, h, owner)
	pidFile := filepath.Join(t.TempDir(), "pid")
	spec := term.CommandLine("$p = Start-Process -PassThru -WindowStyle Hidden ping.exe -ArgumentList '-n','300','127.0.0.1'; " +
		"[IO.File]::WriteAllText($env:PIDFILE, \"$($p.Id)`n\"); Wait-Process -Id $p.Id")
	spec.Env = append(os.Environ(), "PIDFILE="+pidFile)
	tm, err := h.Start(owner, "agent", spec)
	if err != nil {
		t.Fatal(err)
	}
	child := testutil.ReadPid(t, pidFile, testTimeout)
	for _, pid := range []int{tm.Process().Pid(), child} {
		if got, ok := h.OwnerOf(pid); !ok || got != owner {
			t.Errorf("OwnerOf(%d) = %v %v, want %v", pid, got, ok, owner)
		}
	}
	if o, ok := h.OwnerOf(os.Getpid()); ok {
		t.Errorf("the engine itself has owner %v", o)
	}
	if err := h.CloseOwner(testutil.Context(t, testTimeout), owner); err != nil {
		t.Fatal(err)
	}
	if !platform.PollUntil(time.Now().Add(testTimeout), 10*time.Millisecond, func() bool { return !platform.ProcessExists(child) }) {
		t.Fatalf("the child %d outlived its owner's close", child)
	}
}
