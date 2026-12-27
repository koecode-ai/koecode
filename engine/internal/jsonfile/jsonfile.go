// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package jsonfile is the engine's store of one value in one JSON file:
// loaded at open (a missing file is the zero value, an unreadable one is
// moved aside and the store starts empty), changed only through Update,
// which writes the file atomically, and optionally shared between
// processes through a lock file, each change applying to the value as it
// is on disk. Nothing is written over a file that could not be read, nor
// over a damaged one without keeping a copy of it.
package jsonfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
)

// Options configure Open.
type Options[T any] struct {
	// LockPath, when set, is a file locked (flock) around the load at open
	// and around every Update, so several processes can share the file:
	// each Update applies to the value as it is on disk.
	LockPath string
	// Now dates a quarantined file; time.Now when nil.
	Now func() time.Time
	// Prepare, when set, adjusts the value at open (loaded or empty)
	// without saving it.
	Prepare func(*T)
}

// File is a value of type T kept in a JSON file. It is safe for
// concurrent use.
type File[T any] struct {
	path     string
	lockPath string
	now      func() time.Time

	mu sync.Mutex
	v  T
}

// Open loads the value in path, creating its directory (0700) when
// missing. A file that cannot be parsed is renamed to
// <name>.corrupt-<UTC stamp>[-n]<ext> and the value starts empty;
// recovered is then that path.
func Open[T any](path string, opts Options[T]) (f *File[T], recovered string, err error) {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	if err := platform.EnsureDir(filepath.Dir(path)); err != nil {
		return nil, "", err
	}
	f = &File[T]{path: path, lockPath: opts.LockPath, now: now}
	unlock, err := f.lock()
	if err != nil {
		return nil, "", err
	}
	defer unlock()
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, "", err
	default:
		if uerr := json.Unmarshal(data, &f.v); uerr != nil {
			var zero T
			f.v = zero
			if recovered, err = quarantine(path, now()); err != nil {
				return nil, "", fmt.Errorf("corrupt %s: %v; and could not move it aside: %w", path, uerr, err)
			}
		}
	}
	if opts.Prepare != nil {
		opts.Prepare(&f.v)
	}
	return f, recovered, nil
}

// quarantine renames the unreadable file so it is kept for inspection and
// never overwritten.
func quarantine(path string, now time.Time) (string, error) {
	dst, err := asidePath(path, now)
	if err != nil {
		return "", err
	}
	return dst, os.Rename(path, dst)
}

// asidePath is a free name for the damaged file at path.
func asidePath(path string, now time.Time) (string, error) {
	ext := filepath.Ext(path)
	base := path[:len(path)-len(ext)] + ".corrupt-" + now.UTC().Format("20060102T150405Z")
	return platform.FreePath(func(n int) string {
		if n == 0 {
			return base + ext
		}
		return fmt.Sprintf("%s-%d%s", base, n, ext)
	})
}

// replace writes v to path. damaged, when not nil, is what the file there
// holds and could not be parsed: a copy of it is kept (aside) before v
// takes its place, and dropped when v does not.
func replace(path string, v any, damaged []byte, now time.Time) (aside string, err error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	if damaged != nil {
		if aside, err = asidePath(path, now); err == nil {
			err = platform.WriteFileAtomic(aside, damaged)
		}
		if err != nil {
			return "", fmt.Errorf("corrupt %s, and could not keep a copy: %w", path, err)
		}
	}
	if err := platform.WriteFileAtomic(path, append(data, '\n')); err != nil {
		if aside != "" {
			_ = os.Remove(aside)
		}
		return "", err
	}
	return aside, nil
}

// Path is the file.
func (f *File[T]) Path() string { return f.path }

// Snapshot returns a deep copy of the value.
func (f *File[T]) Snapshot() T {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Clone(f.v)
}

// View calls fn with the value under the store's mutex, without copying
// it: fn must neither change the value nor keep anything of it that
// shares memory.
func (f *File[T]) View(fn func(*T)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.v)
}

// ErrUnchanged, returned (or wrapped) by an Update's fn, means there is
// nothing to save: Update leaves the store as it is and returns nil.
var ErrUnchanged = errors.New("jsonfile: unchanged")

// Update applies fn to a copy of the value as it is on disk (another
// process may have changed it) and, when fn succeeds, saves it and makes it
// current, all under the lock file. The value in memory stands for a file
// that is missing or damaged (a copy of a damaged one is kept, as Open
// does). A file that cannot be read fails the Update: it may hold what
// another process saved. A failed read, fn or save leaves the store
// unchanged; a fn that returns ErrUnchanged does too, and Update returns
// nil.
func (f *File[T]) Update(fn func(*T) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	unlock, err := f.lock()
	if err != nil {
		return err
	}
	defer unlock()
	var cur T
	read, damaged, err := load[T](f.path)
	switch {
	case damaged == nil && err != nil:
		return err
	case read == nil:
		cur = Clone(f.v)
	default:
		cur = *read
	}
	if err := fn(&cur); err != nil {
		if errors.Is(err, ErrUnchanged) {
			return nil
		}
		return err
	}
	aside, err := replace(f.path, cur, damaged, f.now())
	if err != nil {
		return err
	}
	if aside != "" {
		slog.Warn("a file was damaged while the engine had it open: what the engine had was saved again", "path", f.path, "copy", aside)
	}
	f.v = cur
	return nil
}

func (f *File[T]) lock() (unlock func(), err error) {
	if f.lockPath == "" {
		return func() {}, nil
	}
	l, err := platform.LockFile(f.lockPath)
	if err != nil {
		return nil, err
	}
	return func() { _ = l.Unlock() }, nil
}

// Clone deep-copies through JSON: the stored values are small and their
// types hold slices and pointers that a shallow copy would share.
func Clone[T any](v T) T {
	var out T
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}
