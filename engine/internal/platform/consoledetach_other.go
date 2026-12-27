// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// DetachOwnConsole does nothing: only Windows gives a program started
// without a terminal a console window of its own.
func DetachOwnConsole() {}
