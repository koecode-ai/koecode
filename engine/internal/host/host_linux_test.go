// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
)

// An open owner gets a cgroup of its own, its processes start in it, OwnerOf
// reads it, and CloseOwner removes it. It needs a writable cgroup2 mount (a
// privileged container, or root); elsewhere it is skipped.
func TestOwnerCgroup(t *testing.T) {
	name := fmt.Sprintf("koecode-test-host-%d", os.Getpid())
	dir := filepath.Join(platform.CgroupMount, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skipf("no writable cgroup2 mount: %v", err)
	}
	defer os.Remove(dir)
	h := newHost(t, Config{Cgroups: &platform.Cgroups{Path: "/" + name, Dir: dir}})
	owner := ProjectOwner("p1")
	open(t, h, owner)
	tm, err := h.Start(owner, "proc:web", sh("sleep 300"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", tm.Process().Pid()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "0::/"+name+"/project-p1") {
		t.Fatalf("process cgroup %q, want /%s/project-p1", data, name)
	}
	// A waiting terminal's process starts in the owner's cgroup too.
	if _, err := h.Place(owner, "agent", waiting()); err != nil {
		t.Fatal(err)
	}
	agent, err := h.StartWaiting(owner, "agent", sh("sleep 300"))
	if err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", agent.Process().Pid()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "0::/"+name+"/project-p1") {
		t.Fatalf("waiting terminal's process cgroup %q, want /%s/project-p1", data, name)
	}
	h.rootsMu.Lock()
	h.roots = map[int]Group{} // only the cgroup can tell now
	h.rootsMu.Unlock()
	if got, ok := h.OwnerOf(tm.Process().Pid()); !ok || got != owner {
		t.Fatalf("OwnerOf by cgroup = %v %v", got, ok)
	}
	if err := h.CloseOwner(testutil.Context(t, testTimeout), owner); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "project-p1")); !os.IsNotExist(err) {
		t.Fatalf("owner cgroup not removed: %v", err)
	}
}
