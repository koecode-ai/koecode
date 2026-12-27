// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Leftover is a path a remover of plan folders could not remove, and why.
type Leftover struct {
	Path string
	Err  error
}

func (l Leftover) String() string { return l.Path + ": " + l.Err.Error() }

// leftoversError is leftovers as one error naming each path and its reason;
// nil when there are none.
func leftoversError(left []Leftover) error {
	if len(left) == 0 {
		return nil
	}
	parts := make([]string, len(left))
	for i, l := range left {
		parts[i] = l.String()
	}
	return errors.New(strings.Join(parts, "; "))
}

// logLeftovers logs each path left, with what the caller adds (the plan or
// the job).
func logLeftovers(log *slog.Logger, msg string, left []Leftover, args ...any) {
	for _, l := range left {
		log.Warn(msg, append(args, "path", l.Path, "err", l.Err)...)
	}
}

// RemoveTree is the one remover of plan folders (a plan's workspace and
// build folders, a failed or abandoned start's folder, the agents'
// temporary folders). It removes path and everything under it in one pass,
// depth first: a folder it cannot write in (Go's module cache is read-only)
// is made owner-writable before its entries are removed. Links are removed,
// never followed. It returns each path it could not remove with its error;
// a folder whose entries were left is not named again. A path that does
// not exist is removed already.
func RemoveTree(path string) []Leftover {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []Leftover{{Path: path, Err: err}}
	}
	if !info.IsDir() {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return []Leftover{{Path: path, Err: err}}
		}
		return nil
	}
	if info.Mode().Perm()&0o700 != 0o700 {
		if err := os.Chmod(path, info.Mode().Perm()|0o700); err != nil {
			return []Leftover{{Path: path, Err: err}}
		}
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return []Leftover{{Path: path, Err: err}}
	}
	var left []Leftover
	for _, e := range entries {
		left = append(left, RemoveTree(filepath.Join(path, e.Name()))...)
	}
	if len(left) > 0 {
		return left
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return []Leftover{{Path: path, Err: err}}
	}
	return nil
}
