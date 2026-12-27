// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"os"
	"testing"
)

// KillOutside ends the process pid as something else than the engine
// would, with a status the engine does not take for its kill: TerminateProcess
// with exit code 1 (os.Process.Kill), where the engine's kill has an exit
// code of its own (platform.KillExitCode). Windows has no signals.
func KillOutside(t testing.TB, pid int) {
	t.Helper()
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatal(err)
	}
}
