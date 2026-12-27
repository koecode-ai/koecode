// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"path/filepath"
	"strings"
)

// The engine's checks of a path's shape, in the system's own terms: "/" is
// a separator everywhere, and so is "\" on Windows (os.IsPathSeparator).

// HasDir tells whether name, a program's name, is a path to it (it has a
// folder, or on Windows a volume) rather than a name to look up in PATH,
// as exec.LookPath tells them apart.
func HasDir(name string) bool {
	return strings.IndexFunc(name, isSeparator) >= 0 || filepath.VolumeName(name) != ""
}

// Within tells whether path is folder or inside it, by their names alone,
// both cleaned: no symbolic link is followed.
func Within(folder, path string) bool {
	if folder == "" || path == "" {
		return false
	}
	folder, path = filepath.Clean(folder), filepath.Clean(path)
	if path == folder {
		return true
	}
	if !strings.HasSuffix(folder, string(filepath.Separator)) {
		folder += string(filepath.Separator)
	}
	return strings.HasPrefix(path, folder)
}

// SplitPath splits a relative path into its parts at every separator,
// empty parts left out.
func SplitPath(path string) []string {
	return strings.FieldsFunc(path, isSeparator)
}

// isSeparator is os.IsPathSeparator for a rune: / everywhere, and the
// system's own (\\ on Windows).
func isSeparator(r rune) bool { return r == '/' || r == filepath.Separator }
