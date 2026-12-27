// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// RemoveChild ends a process that detached from the session (setsid) but
// stayed in its cgroup, and removes the cgroup. It needs a writable
// cgroup2 mount (a privileged container, or root); elsewhere it is
// skipped.
func TestRemoveChildKillsWhatIsLeft(t *testing.T) {
	base := filepath.Join(CgroupMount, fmt.Sprintf("koecode-test-kill-%d", os.Getpid()))
	if err := os.Mkdir(base, 0o755); err != nil {
		t.Skipf("no writable cgroup2 mount: %v", err)
	}
	defer os.Remove(base)
	if _, err := os.Stat(filepath.Join(base, "cgroup.kill")); err != nil {
		t.Skipf("no cgroup.kill (Linux 5.14 or later): %v", err)
	}
	cg := &Cgroups{Path: "/" + filepath.Base(base), Dir: base}
	dir, err := cg.ChildDir("session-S")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sleep", "300")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	defer cmd.Process.Kill()
	if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(cmd.Process.Pid)), 0); err != nil {
		t.Fatal(err)
	}

	if err := cg.RemoveChild("session-S"); err != nil {
		t.Fatalf("RemoveChild: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("cgroup not removed: %v", err)
	}
	select {
	case err := <-exited:
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
			t.Fatalf("detached process ended with %v, want SIGKILL", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("detached process still running")
	}
}
