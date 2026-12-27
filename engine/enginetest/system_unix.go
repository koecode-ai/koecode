// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package enginetest

import (
	"os"
	"syscall"
)

// Terminate asks p to stop: SIGCONT, in case a test stopped it, then
// SIGTERM.
func Terminate(p *os.Process) {
	_ = p.Signal(syscall.SIGCONT)
	_ = p.Signal(syscall.SIGTERM)
}

// HomeEnv is the environment that makes home the home folder of a process
// the tests start: HOME.
func HomeEnv(home string) []string { return []string{"HOME=" + home} }
