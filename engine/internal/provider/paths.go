// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/platform"
)

// PathInside tells whether path (absolute) is folder or under it, by their
// real paths: a symbolic link that leaves the folder is outside. A path
// that does not exist yet is judged by its nearest existing parent.
func PathInside(folder, path string) bool {
	if folder == "" || !filepath.IsAbs(path) {
		return false
	}
	path = folderkey.Resolved(path)
	for _, root := range []string{filepath.Clean(folder), folderkey.Resolved(folder)} {
		if platform.Within(root, path) {
			return true
		}
	}
	return false
}

// AgentPath is the absolute path an agent running in dir names by path: path
// itself when absolute, else relative to dir. On Windows a path rooted
// without a drive (\x or /x) is on dir's drive, as the agent's process
// reads it, not under dir; one with a drive and no root (C:x) is relative
// to a folder of that drive the engine does not know, and is "". A
// relative path with no dir is "".
func AgentPath(dir, path string) string {
	switch {
	case filepath.IsAbs(path):
		return path
	case filepath.VolumeName(path) != "":
		return ""
	case path != "" && os.IsPathSeparator(path[0]):
		if dir == "" {
			return ""
		}
		return filepath.VolumeName(dir) + path
	case dir == "":
		return ""
	}
	return filepath.Join(dir, path)
}
