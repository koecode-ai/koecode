// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// Windows can supply device policy through either the registry or a file.
// Treat an unreadable or unfamiliar policy as a reason to use ACP.
func deviceHooksAllowed() bool {
	dir := os.Getenv("ProgramFiles")
	if !filepath.IsAbs(dir) || !hooksAllowed(filepath.Join(dir, "GitHubCopilot", "managed-settings.json")) {
		return false
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Policies\GitHubCopilot`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	defer key.Close()
	for _, name := range []string{"allowManagedHooksOnly", "disableAllHooks"} {
		v, _, err := key.GetIntegerValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil || v != 0 {
			return false
		}
	}
	return true
}
