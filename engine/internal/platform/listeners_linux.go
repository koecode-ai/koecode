// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"encoding/binary"
	"os"
	"path/filepath"
)

// readListeners reads /proc/net/tcp and tcp6, which list every user's
// sockets with the owner's uid. The table carries no pid: the engine's
// own sockets are known by the inodes of /proc/self/fd.
func readListeners() ([]ListenSocket, bool) {
	v4, err4 := os.ReadFile("/proc/net/tcp")
	v6, err6 := os.ReadFile("/proc/net/tcp6")
	if err4 != nil && err6 != nil {
		return nil, false
	}
	own := ownSocketInodes()
	uid := os.Geteuid()
	out := parseProcNetTCP(string(v4), uid, own, binary.NativeEndian)
	return append(out, parseProcNetTCP(string(v6), uid, own, binary.NativeEndian)...), true
}

// ownSocketInodes lists the inodes of this process's sockets.
func ownSocketInodes() map[uint64]bool {
	const dir = "/proc/self/fd"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	own := make(map[uint64]bool)
	for _, e := range entries {
		link, err := os.Readlink(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		if n := socketInode(link); n != 0 {
			own[n] = true
		}
	}
	return own
}
