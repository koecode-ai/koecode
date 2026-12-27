// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/platform"
)

// The binaries the updater swaps may be running: the engine's own, and on
// Windows the one `koecode service run` supervises it from. Windows keeps a
// running binary's file: it refuses to delete its last name or to rename
// another file over it, and it does let it be renamed, or replaced while
// it has a second name (a hard link). Unix lets both be done to a running
// binary. swap and retire are written for both, so the update has one
// path everywhere.

// leftoverInfix follows tempInfix in the name of a binary moved aside
// because it could not be deleted.
const leftoverInfix = "old-"

// leftoverName is a new name next to exe for a file to delete later: one
// LeftoverDownloads lists, so the next start deletes it (removeLeftovers),
// or tries again on the start after, while something still runs it.
func leftoverName(exe string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return filepath.Join(filepath.Dir(exe), "."+filepath.Base(exe)+tempInfix+leftoverInfix+hex.EncodeToString(b[:]))
}

// swap renames src over dst, a binary that may be running. dst first gets a
// second name, a leftover, and so the rename only takes a name away from
// it: Windows refuses to replace the last name of a running binary. The
// leftover goes at once when nothing runs dst, else at a later start. On a
// file system without hard links swap is the rename alone.
func swap(src, dst string) error {
	extra := leftoverName(dst)
	linked := os.Link(dst, extra) == nil
	err := platform.ReplaceFile(src, dst)
	if linked {
		_ = os.Remove(extra)
	}
	return err
}

// retire frees path, a copy of exe that may be running (on Windows, the
// binary `koecode service run` was started from): it deletes it or, when
// the system refuses, renames it to a leftover. A path that is not there
// is already free.
func retire(path, exe string) error {
	err := os.Remove(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if rerr := os.Rename(path, leftoverName(exe)); rerr != nil {
		return errors.Join(err, rerr)
	}
	return nil
}
