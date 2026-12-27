// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"errors"
	"syscall"
)

// AddrInUse reports whether err is a listen that failed because another
// socket holds the address.
func AddrInUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }
