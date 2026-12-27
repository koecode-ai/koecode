// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package workspace

import (
	"io/fs"
	"os"
	"slices"
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// Children are the visible children among ents, as a listing (files.list)
// shows a folder's: without hidden entries (a name that starts with a dot),
// without symbolic links (the entries' own type, as Lstat: a link is left
// out, not followed) and without the skipped folders (SkippedDirectory);
// folders first, then files, each in natural order (CompareNatural).
func Children(ents []fs.DirEntry) []koewire.FileEntry {
	out := make([]koewire.FileEntry, 0, len(ents))
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") || e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		dir := e.IsDir()
		if dir && SkippedDirectory(name) {
			continue
		}
		out = append(out, koewire.FileEntry{Name: name, IsDir: dir})
	}
	slices.SortFunc(out, func(a, b koewire.FileEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		return CompareNatural(a.Name, b.Name)
	})
	return out
}

// ListDir is the visible children of the folder at path (Children), read
// by the engine itself rather than for a client's call. A path that is not
// a folder, or that cannot be read, lists nothing, as files.list does.
func ListDir(path string) []koewire.FileEntry {
	ents, err := os.ReadDir(path)
	if err != nil {
		return []koewire.FileEntry{}
	}
	return Children(ents)
}
