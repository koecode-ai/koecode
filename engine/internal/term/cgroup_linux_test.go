// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// TestStartInCgroup starts a process in a cgroup through CgroupFD. It needs
// a writable cgroup2 mount (a privileged container, or root); elsewhere it
// is skipped.
func TestStartInCgroup(t *testing.T) {
	name := fmt.Sprintf("koecode-test-%d", os.Getpid())
	dir := filepath.Join(platform.CgroupMount, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skipf("no writable cgroup2 mount: %v", err)
	}
	defer os.Remove(dir)
	p, err := Start(Spec{Path: "/bin/sh", Args: []string{"-c", "sleep 30"}, Cgroup: dir, Grace: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", p.Pid()))
	p.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "0::/"+name) {
		t.Fatalf("process cgroup %q, want /%s", data, name)
	}
}

// A cgroup that does not exist does not stop the process from starting.
func TestStartWithMissingCgroup(t *testing.T) {
	p, err := Start(Spec{Path: "/bin/sh", Args: []string{"-c", "exit 0"}, Cgroup: "/nonexistent/cgroup", Grace: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	<-p.Done()
	p.Close()
}
