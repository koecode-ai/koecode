// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !(darwin && cgo)

package platform

// fdDir lists this process's descriptors.
const fdDir = "/dev/fd"

// residentBytes cannot be read without cgo on macOS nor on other systems.
func residentBytes() (int64, bool) { return 0, false }
