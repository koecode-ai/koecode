// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux

package platform

import "errors"

var errNoTTY = errors.New("platform: terminals are only handled on macOS and Linux")

// IsTerminal is only implemented on macOS and Linux.
func IsTerminal(int) bool { return false }

// TerminalSize is only implemented on macOS and Linux.
func TerminalSize(int) (cols, rows uint16, err error) { return 0, 0, errNoTTY }

// TerminalCanonical is only implemented on macOS and Linux.
func TerminalCanonical(int) (bool, error) { return false, errNoTTY }
