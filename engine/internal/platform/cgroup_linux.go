// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func detectCgroups() *Cgroups {
	self, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return nil
	}
	return detectCgroupsIn(self, CgroupMount, isCgroup2Mount, writableByMe, systemdDelegated)
}

func isCgroup2Mount(dir string) bool {
	var st unix.Statfs_t
	return unix.Statfs(dir, &st) == nil && st.Type == unix.CGROUP2_SUPER_MAGIC
}

func writableByMe(p string) bool { return unix.Access(p, unix.W_OK) == nil }

// systemdDelegated reads the xattr systemd sets on a delegated cgroup.
func systemdDelegated(dir string) bool {
	buf := make([]byte, 8)
	for _, name := range []string{"user.delegate", "trusted.delegate"} {
		if n, err := unix.Getxattr(dir, name, buf); err == nil && n > 0 && buf[0] == '1' {
			return true
		}
	}
	return false
}

// setCgroup makes a child start directly in the cgroup whose directory is
// open as fd (clone3 with CLONE_INTO_CGROUP, Linux 5.7 or later).
func setCgroup(attr *syscall.SysProcAttr, fd int) {
	attr.UseCgroupFD = true
	attr.CgroupFD = fd
}

// cgroupsSupported reports whether this system can start children in a
// cgroup (setCgroup has an effect).
const cgroupsSupported = true
