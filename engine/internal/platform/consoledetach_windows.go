// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "unsafe"

// DetachOwnConsole frees the console Windows made for this process alone,
// as it does for a console program started without one (a scheduled
// task), so its window goes. A console the process shares with the program
// that started it (a terminal) stays.
func DetachOwnConsole() {
	var pids [2]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if n == 1 {
		_, _, _ = procFreeConsole.Call()
	}
}
