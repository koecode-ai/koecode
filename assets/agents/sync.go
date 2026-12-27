// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenticons

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// owned lists the files of the repository at root that belong to the generator for platform p, whether or not the
// current source still generates them.
func owned(root string, p Platform) ([]string, error) {
	var files []string
	walk := func(dir string) error {
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(full string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				rel, err := filepath.Rel(root, full)
				if err != nil {
					return err
				}
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	switch p {
	case Apple:
		if err := walk(AppleDir); err != nil {
			return nil, err
		}
	case Desktop:
		if err := walk(DesktopDir); err != nil {
			return nil, err
		}
	case Android:
		matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(AndroidRes), "drawable*", AndroidResourceName("")+"*.xml"))
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			rel, err := filepath.Rel(root, m)
			if err != nil {
				return nil, err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(AndroidTable))); err == nil {
			files = append(files, AndroidTable)
		}
	default:
		return nil, fmt.Errorf("unknown platform %q", p)
	}
	sort.Strings(files)
	return files, nil
}

// Problem is one difference between the generated resources and the ones on disk.
type Problem struct {
	Platform Platform
	ID       string // empty for a file that belongs to no single icon
	Path     string
	Kind     string // "missing", "stale" or "extra"
}

func (p Problem) String() string {
	id := p.ID
	if id == "" {
		id = "(all icons)"
	}
	return fmt.Sprintf("%s: %s: %s is %s", p.Platform, id, p.Path, p.Kind)
}

// idOfPath guesses the id of a file the generator owns but did not generate.
func idOfPath(p Platform, file string) string {
	base := path.Base(file)
	switch p {
	case Apple:
		for _, part := range strings.Split(file, "/") {
			if id, ok := strings.CutSuffix(part, ".imageset"); ok {
				return id
			}
		}
	case Desktop:
		if i := strings.IndexByte(base, '.'); i > 0 {
			return base[:i]
		}
	case Android:
		if file != AndroidTable {
			// The resource name, without its prefix: the id itself unless the id needed translating.
			return strings.TrimPrefix(strings.TrimSuffix(base, ".xml"), AndroidResourceName(""))
		}
	}
	return ""
}

// Check compares the generated output with the files under root, and returns every file that is missing, stale
// (generated from an older source) or extra (no longer generated).
func Check(root string, o *Output) ([]Problem, error) {
	existing, err := owned(root, o.Platform)
	if err != nil {
		return nil, err
	}
	var problems []Problem
	for _, file := range sortedKeys(o.Files) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			problems = append(problems, Problem{o.Platform, o.IDs[file], file, "missing"})
		case err != nil:
			return nil, err
		case !bytes.Equal(data, o.Files[file]):
			problems = append(problems, Problem{o.Platform, o.IDs[file], file, "stale"})
		}
	}
	for _, file := range existing {
		if _, ok := o.Files[file]; !ok {
			problems = append(problems, Problem{o.Platform, idOfPath(o.Platform, file), file, "extra"})
		}
	}
	return problems, nil
}

// Write makes the files under root match the generated output: it writes what changed and deletes what the
// generator owns but no longer generates, with the folders left empty.
func Write(root string, o *Output) error {
	existing, err := owned(root, o.Platform)
	if err != nil {
		return err
	}
	for _, file := range existing {
		if _, ok := o.Files[file]; ok {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(file))
		if err := os.Remove(full); err != nil {
			return err
		}
		// Remove the folders left empty (an image set), up to the platform's own folder.
		for dir := filepath.Dir(full); ; dir = filepath.Dir(dir) {
			rel, _ := filepath.Rel(root, dir)
			rel = filepath.ToSlash(rel)
			if rel == AppleDir || rel == DesktopDir || !strings.HasPrefix(rel, AppleDir) {
				break
			}
			if os.Remove(dir) != nil {
				break
			}
		}
	}
	for _, file := range sortedKeys(o.Files) {
		full := filepath.Join(root, filepath.FromSlash(file))
		if old, err := os.ReadFile(full); err == nil && bytes.Equal(old, o.Files[file]) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, o.Files[file], 0o644); err != nil {
			return err
		}
	}
	return nil
}
