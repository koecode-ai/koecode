// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"errors"

	"golang.org/x/sys/windows"
)

// NotExecutable reports whether err, CreateProcess's error, is Windows
// refusing a file that is there as a program: not a program of Windows
// (ERROR_BAD_EXE_FORMAT, «is not a valid Win32 application»), or one of
// another machine (ERROR_EXE_MACHINE_TYPE_MISMATCH, which Windows also
// gives for a file too short to be a program). A folder is
// ERROR_ACCESS_DENIED, a permission error.
func NotExecutable(err error) bool {
	return errors.Is(err, windows.ERROR_BAD_EXE_FORMAT) || errors.Is(err, windows.ERROR_EXE_MACHINE_TYPE_MISMATCH)
}
