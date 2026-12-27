// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// Console is Windows' pseudoconsole (TreeSpec.Console). Elsewhere a
// terminal is a PTY, the root's stdin, and there is no Console.
type Console struct{}
