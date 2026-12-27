// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package enginetest

import (
	"os"
	"path/filepath"
)

// Terminate ends p: Windows has no signal that asks a program without a
// console to stop, and the engine must bear being killed (its writes are
// atomic and its sessions come back).
func Terminate(p *os.Process) { _ = p.Kill() }

// HomeEnv is the environment that makes home the home folder of a process
// the tests start, with what every Windows program needs from the
// system's: HOME and USERPROFILE (os.UserHomeDir), the temporary folder,
// and SystemRoot and the others a program and the system libraries it
// loads read. It makes home's AppData\Local and AppData\Roaming: Windows
// finds the known folders of a profile under USERPROFILE (the engine's
// data folder is under LocalAppData), and fails when they are missing.
func HomeEnv(home string) []string {
	for _, d := range []string{`AppData\Local`, `AppData\Roaming`} {
		_ = os.MkdirAll(filepath.Join(home, d), 0o700)
	}
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "TEMP=" + os.TempDir(), "TMP=" + os.TempDir()}
	for _, k := range []string{"SystemRoot", "windir", "SystemDrive", "PATHEXT", "ComSpec", "ProgramData", "ProgramFiles"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
