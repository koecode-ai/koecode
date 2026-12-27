// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package platform

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// FreeSpace is the space an unprivileged user may still write on the file
// system that holds path (koecode doctor).
func FreeSpace(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	// Bsize is a uint32 on macOS and an int64 on Linux.
	bsize := int64(st.Bsize)
	if bsize <= 0 {
		return 0, fmt.Errorf("statfs %s: block size %d", path, bsize)
	}
	return st.Bavail * uint64(bsize), nil
}

// VolumeID names the file system that holds path: two paths with the same
// id are on the same disk, and share its free space.
func VolumeID(path string) (string, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return "", err
	}
	return fmt.Sprint(st.Dev), nil
}
