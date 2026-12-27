// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package gitexec

// LongPaths says git keeps to MAX_PATH (260) here unless core.longpaths is
// on: only on Windows.
const LongPaths = false

// platformArgs come before every git's own arguments: none off Windows.
var platformArgs []string
