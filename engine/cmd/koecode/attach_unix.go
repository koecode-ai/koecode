// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

import (
	"os"
	"syscall"
)

// dropSignal makes a running `koecode client attach` cut its connection,
// to test the reconnection with the real binary.
var dropSignal os.Signal = syscall.SIGUSR1
