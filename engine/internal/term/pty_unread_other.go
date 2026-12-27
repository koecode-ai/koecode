// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix && !darwin && !linux

package term

// inputUnread is only implemented on macOS and Linux.
func inputUnread(int) bool { return false }
