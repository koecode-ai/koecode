// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package copilot

import (
	"os/user"
	"path/filepath"
	"runtime"
)

func deviceHooksAllowed() bool {
	var paths []string
	switch runtime.GOOS {
	case "linux":
		paths = append(paths, "/etc/github-copilot/managed-settings.json")
	case "darwin":
		paths = append(paths, "/Library/Application Support/GitHubCopilot/managed-settings.json")
		if u, err := user.Current(); err == nil {
			for _, base := range []string{"/Library/Managed Preferences", filepath.Join("/Library/Managed Preferences", u.Username)} {
				paths = append(paths, filepath.Join(base, "com.github.copilot.plist"))
			}
		}
	}
	for _, path := range paths {
		if !hooksAllowed(path) {
			return false
		}
	}
	return true
}
