// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// localAppData is Windows' only: the other systems have their own folders.
func localAppData() string { return "" }
