// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import "golang.org/x/sys/unix"

// fionread is FIONREAD (sys/filio.h), _IOR('f', 127, int), which x/sys
// does not name on macOS.
const fionread = 0x4004667f

// inputUnread reports whether input written to the PTY whose master is
// master waits for the program to read it. A PTY's master gives its slave's
// input queue to FIONREAD, and a write to it returns once its bytes are in
// that queue.
func inputUnread(master int) bool {
	n, err := unix.IoctlGetInt(master, fionread)
	return err == nil && n > 0
}
