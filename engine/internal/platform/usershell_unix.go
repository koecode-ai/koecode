// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

import "os"

// UserShell is the user's shell, which the engine runs as a login shell:
// $SHELL, else the system default (zsh on macOS, bash or sh on Linux).
func UserShell() string {
	return userShell(os.Getenv("SHELL"), FileExists)
}

func userShell(env string, exists func(string) bool) string {
	if env != "" {
		return env
	}
	for _, sh := range defaultShells {
		if exists(sh) {
			return sh
		}
	}
	return "/bin/sh"
}
