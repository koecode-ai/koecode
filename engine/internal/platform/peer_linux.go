// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func peerCred(fd int) (PeerCred, error) {
	u, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return PeerCred{}, err
	}
	return PeerCred{UID: int(u.Uid), PID: int(u.Pid)}, nil
}

// processCgroup reads pid's cgroup v2 path from /proc/<pid>/cgroup.
func processCgroup(pid int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	if err != nil {
		return ""
	}
	return parseCgroupV2(data)
}

// CodeSigningRole is always RoleCLI on Linux: there is no code signature.
func CodeSigningRole(PeerCred) PeerRole { return RoleCLI }
