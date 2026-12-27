// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// UserEnviron is the user's environment as Windows builds it for a new
// logon (CreateEnvironmentBlock): the system's and the user's variables
// from the registry, PATH joined. It is what a terminal opened now gets,
// with what an installer changed after the engine started, which the
// engine's own environment does not see.
func UserEnviron() ([]string, error) {
	return windows.GetCurrentProcessToken().Environ(false)
}

// UserShell is the user's shell on Windows, the one decision of which shell
// the session's terminal and the project's processes run in:
//   - the program the SHELL variable of the user's environment names, when
//     it is the absolute path of a program (Git Bash's bash.exe): the
//     setting, as $SHELL is on Unix;
//   - else PowerShell 7 (pwsh.exe) when it is on the user's PATH;
//   - else Windows PowerShell, which every Windows has.
func UserShell() string {
	env, _ := UserEnviron() // without it, Windows PowerShell
	if sh := EnvValue(env, "SHELL"); filepath.IsAbs(sh) && HasExecutableExt(sh, EnvValue(env, "PATHEXT")) && FileExists(sh) {
		return sh
	}
	for _, dir := range filepath.SplitList(EnvValue(env, "PATH")) {
		if p := filepath.Join(dir, "pwsh.exe"); filepath.IsAbs(dir) && FileExists(p) {
			return p
		}
	}
	sys, _ := windows.GetSystemDirectory() // the system folder, always there
	return filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
}
