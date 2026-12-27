// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// systemHold is nil here: macOS and Linux keep the machine awake with an
// inhibitor process (inhibitCommand).
func systemHold() func() (release func(), err error) { return nil }
