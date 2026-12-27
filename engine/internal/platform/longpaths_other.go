// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// LongPathsEnabled is true off Windows: paths have no 260-character limit.
func LongPathsEnabled() (bool, error) { return true, nil }
