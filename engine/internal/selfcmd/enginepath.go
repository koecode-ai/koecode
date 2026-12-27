// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// The command lines of StatusLineCommand and HookCommand name the engine's
// binary by its name on Windows (term.CommandWord), and its folder goes
// first on the agent's PATH. Every program and library in that folder
// then hides the user's of the same name, for the agent and for all it
// runs (its shells, a build). So that folder holds the engine's binary
// alone: the binary's own folder when nothing else is in it; else a folder
// of the engine's, soloDirName beside the binary (or, where that cannot be
// written, in the user's cache folder), with a link to the binary (a copy
// where the system makes no link).

// soloDirName is the folder beside the engine's binary that holds it
// alone.
const soloDirName = "agent-path"

// lockExt names the lock of a folder soloDir renews: the folder's path
// with it, beside the folder, which holds the binary alone.
const lockExt = ".lock"

// EnginePathDir is the folder an agent's PATH needs first for the command
// lines of StatusLineCommand and HookCommand to find the engine's binary:
// "" where they name it by its path (Unix); on Windows a folder that holds
// the binary alone (above).
func EnginePathDir() (string, error) {
	self, err := Path()
	if err != nil {
		return "", err
	}
	name, dir := term.CommandWord(self)
	if dir == "" {
		return "", nil
	}
	if holdsOnly(dir, name) {
		return dir, nil
	}
	solo := filepath.Join(dir, soloDirName)
	if err := soloDir(solo, self, name); err == nil {
		return solo, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("selfcmd: a folder with the engine's binary alone: %w", err)
	}
	sum := sha256.Sum256([]byte(self))
	solo = filepath.Join(cache, "KoeCode", soloDirName, hex.EncodeToString(sum[:8]))
	if err := soloDir(solo, self, name); err != nil {
		return "", fmt.Errorf("selfcmd: a folder with the engine's binary alone: %w", err)
	}
	return solo, nil
}

// holdsOnly reports whether the folder dir holds name and nothing else.
func holdsOnly(dir, name string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) == 1 && entries[0].Name() == name
}

// soloDir makes dir hold self as name and nothing else: a link to it, or
// a copy (with its modification time) where the system makes no link; one
// there that is not self (the binary was updated) is replaced, by a rename
// over it; anything else in dir is removed. A binary of the engine's there
// that cannot be replaced now is kept, and the folder serves: Windows
// refuses a rename over a program that runs (an agent's hook running the
// previous binary). The next call renews it. The processes of the engine
// that renew dir (the engine and a `koecode` command) take turns, by the
// lock beside it (lockExt): one's cleaning would otherwise remove
// another's renewal in flight, and Windows refuses a rename of a file
// being removed. What cannot be removed now is left for a later call.
func soloDir(dir, self, name string) error {
	if err := os.MkdirAll(dir, platform.DirMode); err != nil {
		return err
	}
	lock, err := platform.LockFile(dir + lockExt)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Unlock() }()
	target := filepath.Join(dir, name)
	if !sameBinary(target, self) {
		if err := renew(dir, self, name); err != nil && !platform.FileExists(target) {
			return err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != name {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// renew puts self in dir as name: a link or a copy under a name of its
// own, so two processes never share it, renamed over name.
func renew(dir, self, name string) error {
	f, err := os.CreateTemp(dir, name+".new-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = f.Close()
	_ = os.Remove(tmp)
	if err := os.Link(self, tmp); err != nil {
		if err := copyBinary(self, tmp); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// sameBinary reports whether target is self: the same file (a link), or a
// copy of it, of its size and modification time.
func sameBinary(target, self string) bool {
	t, err := os.Stat(target)
	if err != nil {
		return false
	}
	s, err := os.Stat(self)
	if err != nil {
		return false
	}
	return os.SameFile(t, s) || t.Size() == s.Size() && t.ModTime().Equal(s.ModTime())
}

// copyBinary copies self to to, a new file, with self's modification time.
func copyBinary(self, to string) error {
	in, err := os.Open(self) //nolint:gosec // the engine's own binary
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) //nolint:gosec // a program: it must be executable
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Chtimes(to, fi.ModTime(), fi.ModTime())
}
