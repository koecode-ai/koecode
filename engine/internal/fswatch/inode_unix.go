// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package fswatch

import (
	"io/fs"
	"syscall"
)

// inode is the file's inode number: a file replaced by rename keeps its
// size and may keep its mtime, but not its inode.
func inode(_ string, fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}
