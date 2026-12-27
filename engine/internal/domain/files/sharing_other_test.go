// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package files

// openRefused: elsewhere a rename never stops a file from being opened.
func openRefused(error) bool { return false }
