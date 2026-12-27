// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !unix && !windows

package fswatch

import "io/fs"

// inode is unknown here: polling compares mtime and size only.
func inode(string, fs.FileInfo) uint64 { return 0 }
