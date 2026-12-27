// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// ExpandHome expands a leading "~" (the user's home) or "~name" (name's
// home), as NSString.expandingTildeInPath; anything else, or a home that
// cannot be found, is returned as it is.
func ExpandHome(path string) string {
	if !strings.HasPrefix(path, "~") {
		return path
	}
	name, rest := path[1:], ""
	if i := strings.IndexFunc(name, isSeparator); i >= 0 {
		name, rest = name[:i], name[i+1:]
	}
	var home string
	if name == "" {
		home, _ = os.UserHomeDir()
	} else if u, err := user.Lookup(name); err == nil {
		home = u.HomeDir
	}
	if home == "" {
		return path
	}
	if rest == "" {
		return home
	}
	return filepath.Join(home, rest)
}

// IsAbsOrHome reports whether path stands on its own, without a folder to
// be relative to: an absolute path, or one that starts with "~"
// (ExpandHome's).
func IsAbsOrHome(path string) bool {
	return filepath.IsAbs(path) || strings.HasPrefix(path, "~")
}

// IsFile reports whether path names something that can be stat'ed and is
// not a folder: a file, or a link to one.
func IsFile(path string) bool {
	fi, err := os.Stat(path) //nolint:gosec // only what it is; nothing is opened
	return err == nil && !fi.IsDir()
}

// FileExists reports whether path names something that can be stat'ed: a
// file, a folder or a working link.
func FileExists(path string) bool {
	_, err := os.Stat(path) //nolint:gosec // only whether it exists; nothing is opened
	return err == nil
}
