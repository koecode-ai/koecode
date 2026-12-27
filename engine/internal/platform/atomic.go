// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/testguard"
)

// WriteFileAtomic replaces path with data so a reader (or a crash) never sees
// a half-written file: it writes a temporary file in the same directory with
// mode 0600, syncs it, renames it over path and syncs the directory. The
// file ends with mode 0600 (FileMode) whatever it had before.
func WriteFileAtomic(path string, data []byte) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	return writeAtomic(root, filepath.Base(path), data, 0, filepath.Dir(path), nil)
}

// WriteFileAtomicIn is WriteFileAtomic confined to root: name is relative to
// it, and neither the file nor its temporary can be reached through a
// symlink that leaves root (os.Root). A file that exists keeps its
// permissions; a new one gets perm less the umask, as os.WriteFile. The
// parent directory must exist (else an fs.ErrNotExist error).
func WriteFileAtomicIn(root *os.Root, name string, data []byte, perm fs.FileMode) error {
	return writeAtomic(root, name, data, perm, "", nil)
}

// WriteFileAtomicIf is WriteFileAtomicIn that asks still, with the temporary
// written and synced, right before the rename: when it fails, name is left as
// it is and that error is returned. No system renames over a file on
// condition of what it holds, so another process can still write between the
// two; nothing slower than the rename is left in between.
func WriteFileAtomicIf(root *os.Root, name string, data []byte, perm fs.FileMode, still func() error) error {
	return writeAtomic(root, name, data, perm, "", still)
}

// writeAtomic writes data to a temporary next to name (exclusive create,
// with perm less the umask), sets its mode, syncs it, renames it over name
// and syncs the directory, all through root. With at, the path root was
// opened at, the write is not confined: the temporary is made private
// (Secure) and put in name's place with ReplaceFile; without it, the
// temporary gets the permissions of the file name replaces, if any. still,
// when given, is asked right before the rename.
func writeAtomic(root *os.Root, name string, data []byte, perm fs.FileMode, at string, still func() error) (err error) {
	testguard.Write(filepath.Join(root.Name(), name))
	name = filepath.Clean(name)
	dir, base := filepath.Split(name)
	dir = filepath.Clean(dir) // "." when name is in root itself

	var mode *fs.FileMode
	if at == "" {
		if fi, err := root.Lstat(name); err == nil && fi.Mode().IsRegular() {
			m := fi.Mode() & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
			mode = &m
		}
	}

	tmp, tmpName, err := createTemp(root, dir, base, perm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = root.Remove(tmpName)
		}
	}()
	switch {
	case at != "":
		err = Secure(filepath.Join(at, tmpName))
	case mode != nil:
		err = tmp.Chmod(*mode)
	}
	if err != nil {
		tmp.Close()
		return err
	}
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if still != nil {
		if err = still(); err != nil {
			return err
		}
	}
	if at != "" {
		err = ReplaceFile(filepath.Join(at, tmpName), filepath.Join(at, name))
	} else {
		err = root.Rename(tmpName, name)
	}
	if err != nil {
		return err
	}
	syncDirIn(root, dir)
	return nil
}

// maxTempBase is how much of a file's name its temporary carries: enough to
// tell whose it is (those who sweep what a cut write left look for a
// session's or a project's id and its suffix) and short enough for a file
// whose own name is near the file system's limit.
const maxTempBase = 100

// createTemp creates a new file in dir (relative to root) with a name of
// its own, as os.CreateTemp: "."+base+".tmp-<random>", base cut to
// maxTempBase bytes. perm is less the umask; a temporary starts with 0600
// when perm is 0.
func createTemp(root *os.Root, dir, base string, perm fs.FileMode) (*os.File, string, error) {
	if perm == 0 {
		perm = FileMode
	}
	if len(base) > maxTempBase {
		// Without half a character at its end: APFS refuses it.
		base = strings.ToValidUTF8(base[:maxTempBase], "")
	}
	for range 10000 {
		name := filepath.Join(dir, "."+base+".tmp-"+rand.Text())
		f, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, name, err
	}
	return nil, "", &fs.PathError{Op: "createtemp", Path: filepath.Join(dir, base), Err: fs.ErrExist}
}

// SyncDir makes a rename in dir durable, as WriteFileAtomic does for its
// own; a directory that cannot be synced is not an error worth failing for.
func SyncDir(dir string) {
	d, err := os.Open(dir) //nolint:gosec // a directory the caller just renamed into
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}

// syncDirIn makes a rename in dir (relative to root) durable. Some file
// systems refuse to sync a directory; that is not an error worth failing a
// write for.
func syncDirIn(root *os.Root, dir string) {
	d, err := root.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}
