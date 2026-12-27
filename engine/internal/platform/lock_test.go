// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// LockFile excludes another holder, also one in the same process with its
// own descriptor, until Unlock.
func TestLockFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	a, err := LockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan *FileLock, 1)
	go func() {
		b, err := LockFile(path)
		if err != nil {
			t.Error(err)
		}
		got <- b
	}()
	select {
	case <-got:
		t.Fatal("second lock taken while the first is held")
	case <-time.After(100 * time.Millisecond):
	}
	if err := a.Unlock(); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-got:
		if b != nil {
			_ = b.Unlock()
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second lock not taken after unlock")
	}
	if err := createdModeErr(path); err != nil {
		t.Fatal(err)
	}
}

// LockFileWithin gives up with ErrLockBusy while another holds the lock,
// and takes it once free.
func TestLockFileWithin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	a, err := LockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := LockFileWithin(path, 200*time.Millisecond); !errors.Is(err, ErrLockBusy) {
		t.Fatalf("held lock: %v, want ErrLockBusy", err)
	}
	if took := time.Since(start); took < 200*time.Millisecond {
		t.Fatalf("gave up after %v, before the wait", took)
	}
	if err := a.Unlock(); err != nil {
		t.Fatal(err)
	}
	b, err := LockFileWithin(path, time.Second)
	if err != nil {
		t.Fatalf("free lock: %v", err)
	}
	_ = b.Unlock()
}
