// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"koecode.ai/engine/internal/platform"
)

// CLIEnv is the environment of a CLI the engine runs itself at exe, with no
// shell (Run, Version): the user's environment as the engine keeps it
// (UserEnv of the shell started with base, nil the engine's: where an npm
// install finds node), else base when no shell could tell it, with the
// CLI's own folder first on its PATH (npm's shim looks for node beside it
// first) and set over it by name, as the system compares names
// (platform.ReplaceEnv: on Windows Path is PATH). It is the one rule of
// every CLI the engine runs this way. ctx bounds the shell.
func CLIEnv(ctx context.Context, shell, exe string, base []string, set ...string) []string {
	env := UserEnv(ctx, shell, base)
	if env == nil {
		env = base
	}
	if env == nil {
		env = os.Environ()
	}
	// A copy: UserEnv's is the one the engine keeps.
	env = slices.Clone(env)
	if filepath.IsAbs(exe) {
		path := filepath.Dir(exe)
		if p := platform.EnvValue(env, "PATH"); p != "" {
			path += string(os.PathListSeparator) + p
		}
		env = platform.ReplaceEnv(env, "PATH="+path)
	}
	return platform.ReplaceEnv(env, set...)
}
