// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetSystemTimes = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes")

// readCPUTimes asks the system for the time all cores spent idle, in the
// kernel and in user mode (GetSystemTimes). The kernel time includes the
// idle time, which is not busy.
func readCPUTimes() (cpuTimes, bool) {
	var idle, kernel, user windows.Filetime
	if r, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user))); r == 0 {
		return cpuTimes{}, false
	}
	n := func(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
	total := n(kernel) + n(user)
	if n(idle) > total {
		return cpuTimes{}, false
	}
	return cpuTimes{busy: total - n(idle), total: total}, true
}
