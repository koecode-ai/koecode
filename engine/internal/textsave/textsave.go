// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package textsave writes the texts the user edits in the apps (files.write,
// git.save) without losing what another program wrote in between: a text
// has a version, and a save that says which one it comes from only replaces
// that one.
package textsave

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// newMode is the mode of a file a save creates (less the umask); a file that
// exists keeps its own.
const newMode fs.FileMode = 0o644

// ErrChanged: the file is not the one the client read (conflict).
var ErrChanged = rpc.Fail(koewire.RPCErrorCodeConflict, "the file changed since it was read", texts.FileChanged())

// errWritten: the file already holds the text to write.
var errWritten = errors.New("the file already has this text")

// Version is the version of a text: its digest, so a file written again with
// what it had is still the one that was read.
func Version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Saves makes the saves of one file wait for each other, whatever method
// they come from: the areas that save share one. The zero value is ready.
type Saves struct {
	// ReplaceIf puts a file's new text in its place (nil:
	// platform.WriteFileAtomicIf): the tests write the file while it does.
	ReplaceIf func(root *os.Root, name string, data []byte, perm fs.FileMode, still func() error) error

	mu    sync.Mutex
	paths map[string]*pathLock
}

type pathLock struct {
	mu sync.Mutex
	n  int // who has it or waits for it
}

// Write writes content atomically over the file name of r and returns its
// version. With ifVersion the file is only replaced while what current reads
// has that version, looked at right before the rename: another text is
// ErrChanged, and a file that holds content already (a save whose answer was
// lost) counts as written. What current fails with is Write's error.
func (s *Saves) Write(r *os.Root, name, content string, ifVersion *string, current func() ([]byte, error)) (string, error) {
	data := []byte(content)
	version := Version(data)
	defer s.lock(realName(filepath.Join(r.Name(), name)))()
	var still func() error
	if ifVersion != nil {
		still = func() error {
			now, err := current()
			if err != nil {
				return err
			}
			switch Version(now) {
			case *ifVersion:
				return nil
			case version:
				return errWritten
			}
			return ErrChanged
		}
	}
	replaceIf := s.ReplaceIf
	if replaceIf == nil {
		replaceIf = platform.WriteFileAtomicIf
	}
	if err := replaceIf(r, name, data, newMode, still); err != nil && !errors.Is(err, errWritten) {
		return "", err
	}
	return version, nil
}

// realName is path by its real folder: two ways to one file take one lock.
func realName(path string) string {
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return path
	}
	return filepath.Join(dir, filepath.Base(path))
}

// lock takes path's lock and returns what releases it.
func (s *Saves) lock(path string) (unlock func()) {
	s.mu.Lock()
	p := s.paths[path]
	if p == nil {
		if s.paths == nil {
			s.paths = map[string]*pathLock{}
		}
		p = &pathLock{}
		s.paths[path] = p
	}
	p.n++
	s.mu.Unlock()
	p.mu.Lock()
	return func() {
		p.mu.Unlock()
		s.mu.Lock()
		defer s.mu.Unlock()
		if p.n--; p.n == 0 {
			delete(s.paths, path)
		}
	}
}
