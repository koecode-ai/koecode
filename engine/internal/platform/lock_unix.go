// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import "golang.org/x/sys/unix"

func lockFd(fd uintptr) error   { return flock(fd, unix.LOCK_EX) }
func unlockFd(fd uintptr) error { return flock(fd, unix.LOCK_UN) }

// tryLockFd takes the lock without waiting: errLockBusy when another
// holds it.
func tryLockFd(fd uintptr) error {
	err := flock(fd, unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EWOULDBLOCK {
		return errLockBusy
	}
	return err
}

func flock(fd uintptr, how int) error {
	for {
		if err := unix.Flock(int(fd), how); err != unix.EINTR {
			return err
		}
	}
}
