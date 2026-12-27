// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// openFDs is the number of handles this process has open
// (GetProcessHandleCount): files, but also threads, events and the rest of
// Windows' kernel objects.
func openFDs() (int64, bool) {
	var n uint32
	r, _, _ := procGetProcessHandleCount.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n)))
	return int64(n), r != 0
}
