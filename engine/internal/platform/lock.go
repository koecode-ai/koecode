// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"os"
	"time"
)

// FileLock is an exclusive lock on a file, held between processes (and
// between descriptors of one process): flock on macOS and Linux, which is
// advisory, and LockFileEx on Windows, which is mandatory. It is released
// by Unlock or when the process ends.
type FileLock struct {
	f *os.File
}

// LockFile takes the lock of path, creating the file (0600) when missing,
// and waits until it is free.
func LockFile(path string) (*FileLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, FileMode)
	if err != nil {
		return nil, err
	}
	if err := lockFd(f.Fd()); err != nil {
		f.Close()
		return nil, err
	}
	return &FileLock{f: f}, nil
}

// ErrLockBusy is LockFileWithin's error when another process kept the lock
// for the whole wait.
var ErrLockBusy = errors.New("platform: the lock is held by another process")

var errLockBusy = ErrLockBusy

// LockFileWithin is LockFile that waits at most d: ErrLockBusy when the
// lock is still held then.
func LockFileWithin(path string, d time.Duration) (*FileLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, FileMode)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(d)
	for {
		err := tryLockFd(f.Fd())
		if err == nil {
			return &FileLock{f: f}, nil
		}
		if !errors.Is(err, errLockBusy) || !time.Now().Before(deadline) {
			_ = f.Close()
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Unlock releases the lock.
func (l *FileLock) Unlock() error {
	err := unlockFd(l.f.Fd())
	if cerr := l.f.Close(); err == nil {
		err = cerr
	}
	return err
}
