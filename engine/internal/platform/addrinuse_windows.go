// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"

	"golang.org/x/sys/windows"
)

// AddrInUse reports whether err is a listen that failed because another
// socket holds the address: Winsock's own error, which is not
// syscall.EADDRINUSE.
func AddrInUse(err error) bool { return errors.Is(err, windows.WSAEADDRINUSE) }
