// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !(darwin && cgo) && !windows

package fswatch

// newSystemBackend has no system watcher here: every Watch polls.
func newSystemBackend(*Watcher) backend { return nil }
