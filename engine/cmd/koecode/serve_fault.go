// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !koecode_testkey

package main

import "io"

// A binary built without koecode_testkey (every release) has no test fault:
// serve_fault_testkey.go is the test builds' version.

// flagsFault reports whether serve refuses its flags on purpose: never.
func flagsFault(io.Writer) bool { return false }

// startFault fails or hangs the start on purpose: never.
func (e *engine) startFault() error { return nil }
