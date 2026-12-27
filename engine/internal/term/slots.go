// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import "errors"

// Slot names a terminal of its owner (terminal_* messages, field slot).
// Names are free (internal/host); a session has these two.
type Slot string

const (
	// SlotAgent is the agent's PTY (the CLI).
	SlotAgent Slot = "agent"
	// SlotShell is the session's login shell, started on demand in its cwd.
	SlotShell Slot = "shell"
)

// ErrRunning is returned when starting a slot that already has a live
// terminal.
var ErrRunning = errors.New("term: slot already running")
