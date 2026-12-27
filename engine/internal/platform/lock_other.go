// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !unix && !windows

package platform

import "errors"

var errNoLock = errors.New("platform: file locks not supported")

func lockFd(uintptr) error    { return errNoLock }
func unlockFd(uintptr) error  { return errNoLock }
func tryLockFd(uintptr) error { return errNoLock }
