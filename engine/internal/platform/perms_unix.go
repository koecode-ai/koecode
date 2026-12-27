// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import "os"

// Secure makes path private to the user: a folder gets mode 0700 (DirMode)
// and anything else 0600 (FileMode), whatever it had before.
func Secure(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	mode := FileMode
	if fi.IsDir() {
		mode = DirMode
	}
	return os.Chmod(path, mode)
}

// ReplaceFile puts src in dst's place in one step: a reader sees the old
// file or the new one, never neither. Both must be on the same file system.
func ReplaceFile(src, dst string) error { return os.Rename(src, dst) }

// IsExecutable reports whether the file at path is one this system can run:
// not a folder, with an execute bit (a link is followed).
func IsExecutable(path string) bool {
	// Looking for a program in the folders of the user's PATH or where an
	// agent's settings say it is: the path is only stat'ed, never opened or
	// written, and running the user's programs is the engine's job (G204).
	fi, err := os.Stat(path) //nolint:gosec // G703: only stat'ed, see above
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}
