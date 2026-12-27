// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

import (
	"os"
	"syscall"
)

// resizeSignal says the terminal changed size: `koecode run` and
// `koecode client attach` pass the new size on to the agent's terminal.
var resizeSignal os.Signal = syscall.SIGWINCH
