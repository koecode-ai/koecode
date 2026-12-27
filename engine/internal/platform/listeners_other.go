// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !windows && !(darwin && cgo)

package platform

// readListeners has no reader here (macOS without cgo, other systems):
// nothing is known, so nothing is admitted.
func readListeners() ([]ListenSocket, bool) { return nil, false }
