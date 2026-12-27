// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package denied takes rights away from the user running the tests over a
// file or folder, for the tests of what the engine does when the system
// refuses it a write or a read. A mode does it on Unix; on Windows, where a
// mode protects nothing, an ACE that denies the user those rights. The
// rights come back when the test ends, or before with the func each
// returns.
package denied

import (
	"errors"
	"io/fs"
	"sync"
	"testing"
)

// Writes makes dir refuse new entries and the removal or renaming of its
// own, as a folder without write permission (mode 0500) on Unix. The files
// in it can still be written in place.
func Writes(t testing.TB, dir string) (undo func()) {
	t.Helper()
	return once(t, deny(t, dir, writes))
}

// Reads makes path, a file or a folder, refuse to be read, as one with no
// permissions (mode 0) on Unix.
func Reads(t testing.TB, path string) (undo func()) {
	t.Helper()
	return once(t, deny(t, path, reads))
}

// once is undo run at most once: by the test, or when it ends. A path the
// test removed has no rights to give back.
func once(t testing.TB, undo func() error) func() {
	var o sync.Once
	run := func() {
		o.Do(func() {
			if err := undo(); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("giving the rights back: %v", err)
			}
		})
	}
	t.Cleanup(run)
	return run
}

// right is what Writes or Reads takes away.
type right int

const (
	writes right = iota
	reads
)
