// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"fmt"
	"runtime"
)

// MaxSocketPath is the longest path a Unix socket may have here: sun_path
// holds 104 bytes on macOS and the BSDs and 108 on Linux, and Go keeps one
// of them for the terminating NUL on both.
func MaxSocketPath() int {
	if runtime.GOOS == "linux" {
		return 107
	}
	return 103
}

// CheckSocketPath fails with an error that says so when path is too long
// for a Unix socket (the system's own is only «invalid argument»).
func CheckSocketPath(path string) error {
	if n, max := len(path), MaxSocketPath(); n > max {
		return fmt.Errorf("the local socket's path is %d bytes long and the system allows at most %d (%s); give a shorter one with --socket", n, max, path)
	}
	return nil
}
