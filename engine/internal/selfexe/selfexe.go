// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package selfexe is the engine's own binary: what the programs the
// engine launches run for its commands (selfcmd), and what the engine runs
// itself for a helper (the console probe of a terminal on Windows).
//
// A test binary is the engine's binary only when its TestMain serves the
// engine's commands (selfcmd.Serve, which calls SetServed); Path refuses to
// name any other test binary, which would run its tests again instead.
package selfexe

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// served: this test binary runs the engine's commands.
var served atomic.Bool

// SetServed sets whether this test binary runs the engine's commands
// (selfcmd.Serve sets it) and returns what it was.
func SetServed(on bool) (was bool) { return served.Swap(on) }

// ErrNotServed is a test binary that does not serve the engine's commands,
// asked to name itself as the engine's binary.
var ErrNotServed = errors.New("selfexe: this test binary does not serve the engine's commands")

// Path is the engine's binary, symbolic links resolved. In a test binary,
// the test binary, only when it serves the engine's commands.
func Path() (string, error) {
	if testing.Testing() && !served.Load() {
		return "", ErrNotServed
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return "", fmt.Errorf("the engine's binary: %w", err)
	}
	return exe, nil
}
