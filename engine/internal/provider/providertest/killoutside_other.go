// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package providertest

import (
	"os"
	"syscall"
	"testing"
)

// KillOutside ends the process pid as something else than the engine
// would, with a status the engine does not take for its kill: SIGTERM,
// where the engine's kill is SIGKILL.
func KillOutside(t testing.TB, pid int) {
	t.Helper()
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
}
