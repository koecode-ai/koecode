// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Cgroups is the cgroup v2 subtree systemd delegated to the engine (a user
// service with Delegate=yes). The engine puts the
// processes of each owner (a session, a project…) in a child cgroup under it
// when it launches them (internal/host names them `<kind>-<id>`); a process
// cannot leave it, so membership tells whose process it is even after it
// detached with setsid or nohup.
type Cgroups struct {
	// Path is the engine's cgroup as /proc/<pid>/cgroup shows it
	// ("/user.slice/…/koecode.service"), the base of CgroupChild.
	Path string
	// Dir is that cgroup's directory in the cgroup2 mount.
	Dir string
}

// CgroupMount is where the unified (v2) hierarchy is mounted.
const CgroupMount = "/sys/fs/cgroup"

// DetectCgroups returns the engine's delegated cgroup v2 subtree, or nil
// when there is none (macOS, cgroup v1, Docker, a manual run in a terminal):
// the engine then tells session processes by their ancestry only.
func DetectCgroups() *Cgroups { return detectCgroups() }

// detectCgroupsIn decides from the engine's /proc/self/cgroup, the cgroup2
// mount point and the checks of the system: delegated means a cgroup other
// than the root, writable by the engine (directory and cgroup.procs), that
// systemd marked as delegated (the user.delegate or trusted.delegate xattr)
// or that is a .service of the user's manager, which systemd only leaves
// writable to the user with Delegate=yes.
func detectCgroupsIn(self []byte, mount string, isCgroup2 func(string) bool, writable func(string) bool, delegated func(string) bool) *Cgroups {
	p := parseCgroupV2(self)
	if p == "" || p == "/" || !strings.HasPrefix(p, "/") || !isCgroup2(mount) {
		return nil
	}
	dir := filepath.Join(mount, filepath.FromSlash(p))
	if !writable(dir) || !writable(filepath.Join(dir, "cgroup.procs")) {
		return nil
	}
	if !delegated(dir) && !strings.HasSuffix(path.Base(p), ".service") {
		return nil
	}
	return &Cgroups{Path: p, Dir: dir}
}

// ErrBadCgroupName is returned for a name that cannot name a child cgroup.
var ErrBadCgroupName = errors.New("platform: invalid cgroup name")

func validCgroupName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}

// ChildDir creates (if needed) the child cgroup name and returns its
// directory, to launch processes in it (term.Spec.Cgroup).
func (c *Cgroups) ChildDir(name string) (string, error) {
	if !validCgroupName(name) {
		return "", ErrBadCgroupName
	}
	dir := filepath.Join(c.Dir, name)
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) { //nolint:gosec // a cgroup directory, which systemd and the kernel read
		return "", err
	}
	return dir, nil
}

// cgroupDrainTimeout bounds the wait for a killed cgroup to empty.
const cgroupDrainTimeout = 2 * time.Second

// RemoveChild ends whatever is left in the child cgroup name (the
// processes that detached from their terminals with setsid or nohup, which
// closing them does not reach) and removes it. The kill uses cgroup.kill
// (Linux 5.14 or later); on an older kernel a cgroup that still has
// processes cannot be removed (EBUSY), and the next ChildDir reuses it.
func (c *Cgroups) RemoveChild(name string) error {
	if !validCgroupName(name) {
		return ErrBadCgroupName
	}
	dir := filepath.Join(c.Dir, name)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if killCgroup(dir) {
		waitCgroupEmpty(dir, cgroupDrainTimeout)
	}
	err := os.Remove(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// killCgroup writes "1" to the cgroup's cgroup.kill, which SIGKILLs every
// process in it and its descendants. It reports whether it did; a kernel
// without the file is not an error.
func killCgroup(dir string) bool {
	f, err := os.OpenFile(filepath.Join(dir, "cgroup.kill"), os.O_WRONLY, 0) //nolint:gosec // dir is a child cgroup the engine made (ChildDir checks its name)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.WriteString("1")
	return err == nil
}

// waitCgroupEmpty waits until cgroup.events says "populated 0" (or cannot
// be read), for at most d.
func waitCgroupEmpty(dir string, d time.Duration) {
	PollUntil(time.Now().Add(d), 10*time.Millisecond, func() bool { return !cgroupPopulated(dir) })
}

func cgroupPopulated(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "cgroup.events")) //nolint:gosec // dir is a child cgroup the engine made (ChildDir checks its name)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "populated "); ok {
			return strings.TrimSpace(v) != "0"
		}
	}
	return false
}
