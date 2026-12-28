// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// Console is Windows' pseudoconsole (TreeSpec.Console). Elsewhere a
// terminal is a PTY, the root's stdin, and there is no Console.
type Console struct{}

// ConsoleRuntime is only needed on Windows.
func ConsoleRuntime() (string, error) { return "", nil }

// RemoveConsoleRuntime has nothing to remove outside Windows.
func RemoveConsoleRuntime() error { return nil }

// FinishConsoleRemoval is only needed on Windows.
func FinishConsoleRemoval(string) {}
