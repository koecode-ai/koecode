// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "golang.org/x/sys/windows"

// Elevated reports whether this process runs above the medium integrity
// level: an elevated window («Run as administrator») or an
// administrator's SSH session. The engine of the user's service runs at
// medium, as the user's own programs do, and a process at medium cannot
// open one above it, so the engine cannot admit it (measured on Windows
// 11: OpenProcess with PROCESS_QUERY_LIMITED_INFORMATION is refused).
func Elevated() bool {
	level, err := tokenIntegrity(windows.GetCurrentProcessToken())
	return err == nil && level > mandatoryMediumRID
}
