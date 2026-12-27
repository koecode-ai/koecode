// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package denied

import (
	"os"
	"testing"
)

func deny(t testing.TB, path string, r right) (undo func() error) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mode := os.FileMode(0)
	if r == writes {
		mode = 0o500
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return func() error { return os.Chmod(path, info.Mode().Perm()) }
}
