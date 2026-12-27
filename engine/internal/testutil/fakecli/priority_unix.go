// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

import (
	"runtime"

	"golang.org/x/sys/unix"
)

// lowPriority reports whether the process runs at a niceness of 10 or
// more. Linux's system call answers 20 minus the niceness; the others
// answer the niceness.
func lowPriority() (bool, error) {
	p, err := unix.Getpriority(unix.PRIO_PROCESS, 0)
	if err != nil {
		return false, err
	}
	if runtime.GOOS == "linux" {
		p = 20 - p
	}
	return p >= 10, nil
}
