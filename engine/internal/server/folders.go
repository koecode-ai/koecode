// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// maxFolders is how many folders an answer of folders.list carries at most:
// with names of any length it stays below the frame limit.
const maxFolders = 1000

// foldersList is folders.list (KoeWire): the folders inside one of
// the engine's machine, the home without a path, for the user to choose a
// project's. It reads the disk and changes nothing, and runs apart from the
// connection's other calls (x-concurrency parallel): a slow disk holds only
// this call.
func (d *Dispatcher) foldersList(_ rpc.Call, p *koewire.FoldersListParams) (*koewire.FoldersListResult, error) {
	asked := "~"
	if p.Path != nil && strings.TrimSpace(*p.Path) != "" {
		asked = *p.Path
	}
	dir, err := expandPath(asked)
	if err == nil && !filepath.IsAbs(dir) {
		err = errors.New("not an absolute path")
	}
	if err != nil {
		return nil, badFolder(asked, err)
	}
	names, truncated, err := subfolders(dir)
	if err != nil {
		return nil, folderReadError(dir, err)
	}
	roots := d.projectRoots()
	canonical := folderkey.Canonical(dir)
	res := &koewire.FoldersListResult{Path: dir, ProjectID: koewire.OptString(roots[canonical]), Folders: make([]koewire.FolderEntry, 0, len(names))}
	if parent := filepath.Dir(dir); parent != dir {
		res.Parent = &parent
	}
	if truncated {
		res.Truncated = &truncated
	}
	for _, name := range names {
		// No entry is a symbolic link, so its canonical path is its
		// folder's with its name.
		res.Folders = append(res.Folders, koewire.FolderEntry{Name: name,
			ProjectID: koewire.OptString(roots[folderkey.NFC(filepath.Join(canonical, name))])})
	}
	return res, nil
}

// subfolders are the names of the folders in dir, in the order of files.list
// (workspace.CompareNatural), maxFolders at most; truncated says there are
// more. Only hidden ones (a name that starts with a dot) and symbolic links
// are left out: a project's folder may have any other name, also one that
// files.list skips (build, target). Nothing is listed for a folder that
// cannot be read whole.
func subfolders(dir string) (names []string, truncated bool, err error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, false, err
	}
	if !fi.IsDir() {
		return nil, false, syscall.ENOTDIR
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, err
	}
	for _, e := range ents {
		// An entry's type is its own: a symbolic link is not a folder.
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	slices.SortFunc(names, workspace.CompareNatural)
	if len(names) > maxFolders {
		return names[:maxFolders], true, nil
	}
	return names, false, nil
}

// projectRoots are the projects' folders, symbolic links resolved, each
// with its project's id: the first project's when several share it.
func (d *Dispatcher) projectRoots() map[string]string {
	roots := map[string]string{}
	for _, p := range d.mgr.Projects() {
		if p.RootDirectory == nil || *p.RootDirectory == "" {
			continue
		}
		key := folderkey.Canonical(*p.RootDirectory)
		if roots[key] == "" {
			roots[key] = p.ID
		}
	}
	return roots
}

// folderReadError is why dir could not be listed, each reason with its own
// text.
func folderReadError(dir string, err error) error {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return rpc.Fail(koewire.RPCErrorCodeUnavailable, "no permission to read "+dir, texts.FolderNoPermission(dir))
	case errors.Is(err, syscall.ENOTDIR):
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "not a folder: "+dir, texts.FolderNotAFolder(dir))
	case errors.Is(err, fs.ErrNotExist):
		return rpc.Fail(koewire.RPCErrorCodeNotFound, "no folder "+dir, texts.FolderNotFound(dir))
	}
	return badFolder(dir, err)
}

// badFolder is a path that names no folder the engine can use, for err.
func badFolder(path string, err error) error {
	return rpc.Fail(koewire.RPCErrorCodeInvalidParams, fmt.Sprintf("bad path %q: %v", path, err), texts.ProjectBadPath(path, err.Error()))
}
