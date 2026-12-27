// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"math"

	"golang.org/x/sys/windows"
)

// The lock is LockFileEx over the whole file, exclusive: held between
// processes and between handles of one process, and released when the
// handle closes. Windows' locks are mandatory, which is why the engine
// locks a file of its own (engine.lock, a jsonfile's .lock) and never the
// data it guards.

func lockFd(fd uintptr) error { return lockFileEx(fd, windows.LOCKFILE_EXCLUSIVE_LOCK) }

func unlockFd(fd uintptr) error {
	return windows.UnlockFileEx(windows.Handle(fd), 0, math.MaxUint32, math.MaxUint32, new(windows.Overlapped))
}

// tryLockFd takes the lock without waiting: errLockBusy when another
// holds it.
func tryLockFd(fd uintptr) error {
	err := lockFileEx(fd, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errLockBusy
	}
	return err
}

func lockFileEx(fd uintptr, flags uint32) error {
	return windows.LockFileEx(windows.Handle(fd), flags, 0, math.MaxUint32, math.MaxUint32, new(windows.Overlapped))
}
