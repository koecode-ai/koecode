// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// ResolveFolder is where a process with folder runs in proj, or the
// app's error message when it does not resolve now (no root folder, or a
// folder that does not exist).
func ResolveFolder(folder string, proj koewire.Project) (string, error) {
	path, err := resolveFolder(folder, root(proj))
	if err != nil {
		return "", err
	}
	return path, nil
}

// resolveFolder is where a process with folder runs in a project whose root
// folder is root ("" when it has none): "~" expanded, an absolute folder as
// it is, a relative one (or none) under the root, cleaned; it must be an
// existing directory.
func resolveFolder(folder, root string) (string, *rpc.Error) {
	folder = strings.TrimSpace(folder)
	expanded := platform.ExpandHome(folder)
	var path string
	switch {
	case platform.IsAbsOrHome(folder):
		path = expanded
	case root != "" && folder == "":
		path = root
	case root != "":
		path = filepath.Join(root, folder)
	default:
		return "", errNoRoot()
	}
	path = filepath.Clean(path)
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return "", errFolderMissing(path)
	}
	return path, nil
}
