// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package private

import (
	"fmt"
	"os"
)

// Err says how path is not private to the user: a folder must have mode
// 0700 and anything else 0600.
func Err(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	want := os.FileMode(0o600)
	if fi.IsDir() {
		want = 0o700
	}
	if fi.Mode().Perm() != want {
		return fmt.Errorf("%s: mode %v, want %v", path, fi.Mode().Perm(), want)
	}
	return nil
}

// OwnErr is Err: a mode is always the file's own.
func OwnErr(path string) error { return Err(path) }
