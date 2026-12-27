// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "golang.org/x/sys/windows"

// localAppData is the user's local application data folder
// (FOLDERID_LocalAppData, %LOCALAPPDATA%), read from the shell's known
// folders rather than from the environment; "" when it cannot be read.
func localAppData() string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return ""
	}
	return p
}
