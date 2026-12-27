// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import "io"

// ptyConn is the engine's end of a pseudo-terminal: what the process in it
// writes is read from it, and what is written to it is the process's
// input.
type ptyConn interface {
	io.ReadWriteCloser
	// Resize sets the window size; the process gets SIGWINCH.
	Resize(cols, rows uint16) error
	// Size is the current window size.
	Size() (cols, rows uint16, err error)
	// Canonical reports whether the process does not read its terminal
	// now: it has it in canonical (line) mode, or input written before
	// waits unread. False when it cannot be read (the PTY is closed).
	Canonical() bool
}

// ConsoleProbeCommand is the engine's own command (selfcmd) a terminal on
// Windows runs to know whether its program reads its input (Canonical).
const ConsoleProbeCommand = "console-probe"
