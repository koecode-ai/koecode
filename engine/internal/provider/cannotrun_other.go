// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package provider

import (
	"errors"
	"syscall"
)

// NotExecutable reports whether err, an exec error's errno, is the system
// refusing a file that is there as a program: not an executable format, or
// a folder.
func NotExecutable(err error) bool {
	return errors.Is(err, syscall.ENOEXEC) || errors.Is(err, syscall.EISDIR)
}
