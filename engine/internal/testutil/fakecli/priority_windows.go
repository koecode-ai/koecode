// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "golang.org/x/sys/windows"

// lowPriority reports whether the process's priority class is below
// normal.
func lowPriority() (bool, error) {
	c, err := windows.GetPriorityClass(windows.CurrentProcess())
	if err != nil {
		return false, err
	}
	return c == windows.BELOW_NORMAL_PRIORITY_CLASS || c == windows.IDLE_PRIORITY_CLASS, nil
}
