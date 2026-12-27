// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Target is an app the generator writes tables for, with the platforms it serves.
type Target struct {
	ID        string
	Platforms []string
}

var targets = []Target{
	{ID: "apple", Platforms: []string{"mac", "ios", "watch"}},
	{ID: "android", Platforms: []string{"android"}},
	{ID: "desktop", Platforms: []string{"desktop"}},
}

// Targets lists the target ids.
func Targets() []string {
	out := make([]string, len(targets))
	for i, t := range targets {
		out[i] = t.ID
	}
	return out
}

// LookupTarget finds a target by id.
func LookupTarget(id string) (Target, bool) {
	for _, t := range targets {
		if t.ID == id {
			return t, true
		}
	}
	return Target{}, false
}

// Output is what a target gets: path relative to the output folder → content. Generating the same catalog
// twice gives the same bytes.
type Output map[string][]byte

// Names lists the output's files in a stable order.
func (o Output) Names() []string { return sortedKeys(o) }

// Generate writes a target's tables. It refuses a catalog with problems, and fails with the problems the
// target alone finds (two keys with the same name in a table).
func Generate(cat *Catalog, probs Problems, target string) (Output, error) {
	if len(probs) > 0 {
		return nil, probs
	}
	t, ok := LookupTarget(target)
	if !ok {
		return nil, fmt.Errorf("texts: unknown target %q", target)
	}
	for _, p := range t.Platforms {
		if !contains(cat.Platforms, p) {
			return nil, fmt.Errorf("texts: the target %s serves %q, which is not a platform of the guide's index", t.ID, p)
		}
	}
	switch target {
	case "apple":
		return generateApple(cat, t)
	case "android":
		return generateAndroid(cat)
	default:
		return generateDesktop(cat)
	}
}

// entriesFor lists the keys that reach a platform, in key order.
func entriesFor(cat *Catalog, platform string) []*Entry {
	var out []*Entry
	for _, e := range cat.Entries {
		if e.For(platform) {
			out = append(out, e)
		}
	}
	return out
}

// position is the 1-based position of an argument: the order of its declaration.
func position(e *Entry, name string) (int, Placeholder) {
	p, i, _ := e.Placeholder(name)
	return i + 1, p
}

// WriteDir writes an output in a folder, removing what was there first, so that nothing removed from the
// catalog stays behind.
func WriteDir(dir string, out Output) error {
	if dir == "" || dir == "/" || dir == "." {
		return fmt.Errorf("texts: refusing to empty %q", dir)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range out.Names() {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, out[name], 0o644); err != nil {
			return err
		}
	}
	return nil
}

// generatedNote is the comment at the top of every generated table.
const generatedNote = "Generated from assets/texts by its generator. Do not edit: edit the catalog."

// sortedEntries orders entries by an output name.
func sortedBy[T any](items []T, name func(T) string) []T {
	out := append([]T(nil), items...)
	sort.SliceStable(out, func(i, j int) bool { return name(out[i]) < name(out[j]) })
	return out
}

// hasPercent tells whether literal segments hold a percent sign.
func hasPercent(segs []Segment) bool {
	for _, s := range segs {
		if s.Arg == "" && strings.Contains(s.Text, "%") {
			return true
		}
	}
	return false
}

// GeneratedFile is a generated file: its path in the repository and its content.
type GeneratedFile struct {
	Path string
	Data []byte
}

// WriteFiles writes the generated files into a repository.
func WriteFiles(repo string, files []GeneratedFile) error {
	for _, f := range files {
		p := filepath.Join(repo, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// StaleFiles lists the generated files of a repository that are not what the catalog generates.
func StaleFiles(repo string, files []GeneratedFile) []string {
	var stale []string
	for _, f := range files {
		have, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(f.Path)))
		if err != nil || !bytes.Equal(have, f.Data) {
			stale = append(stale, f.Path)
		}
	}
	sort.Strings(stale)
	return stale
}
