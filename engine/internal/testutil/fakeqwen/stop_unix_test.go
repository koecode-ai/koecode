// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package main

import "syscall"

// stop asks the fake to stop as the engine stops the CLI: SIGTERM.
func stop(r *run) { _ = r.cmd.Process.Signal(syscall.SIGTERM) }
