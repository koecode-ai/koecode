// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package guide reads the single source of the KoeCode user guide (source/), checks it against the guide's
// rules and renders it for each target: the Apple app, the Android app, the desktop app, the full guide with
// every platform labelled, and the engine's guide (the full one without purchase content).
//
// The source is an index (source/index.json) and one Markdown file per page and language
// (source/<page>.<lang>.md). Platform differences and purchase content are whole blocks of lines that open
// with a line `::: <tokens>` and close with a line `:::`. The README next to this file documents the format.
package guide

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// IndexFile is the name of the source index, and OutputIndexFile the one of the index a target gets.
const (
	IndexFile       = "index.json"
	OutputIndexFile = "guide-index.json"
	// Schema is the version of the index format; any incompatible change raises it.
	Schema = 1
)

// Text is a string in each language of the guide, keyed by language code.
type Text map[string]string

// Platform is one of the platforms a block or a page can be marked for, with the label the generator puts
// on its blocks in targets that serve several platforms.
type Platform struct {
	ID    string `json:"id"`
	Label Text   `json:"label"`
}

// Page is an entry of the index. Symbol is an SF Symbol name; Platforms, when set, limits the page to the
// targets serving one of them; Body is false only for pages built by the apps (the version history).
type Page struct {
	ID        string   `json:"id"`
	Title     Text     `json:"title"`
	Symbol    string   `json:"symbol"`
	Platforms []string `json:"platforms,omitempty"`
	Body      *bool    `json:"body,omitempty"`
}

// HasBody tells whether the page has Markdown files.
func (p Page) HasBody() bool { return p.Body == nil || *p.Body }

// Section groups pages in the order they are presented.
type Section struct {
	ID    string `json:"id"`
	Title Text   `json:"title"`
	Pages []Page `json:"pages"`
}

// Index is the content of source/index.json. A target's guide-index.json has the same shape plus Target,
// with only the target's pages and platforms.
type Index struct {
	Schema    int        `json:"schema"`
	Target    string     `json:"target,omitempty"`
	Languages []string   `json:"languages"`
	Platforms []Platform `json:"platforms"`
	Sections  []Section  `json:"sections"`
}

// Pages lists the pages of every section, in order.
func (ix *Index) Pages() []Page {
	var out []Page
	for _, s := range ix.Sections {
		out = append(out, s.Pages...)
	}
	return out
}

// Page finds a page by id.
func (ix *Index) Page(id string) (Page, bool) {
	for _, p := range ix.Pages() {
		if p.ID == id {
			return p, true
		}
	}
	return Page{}, false
}

func (ix *Index) platform(id string) (Platform, bool) {
	for _, p := range ix.Platforms {
		if p.ID == id {
			return p, true
		}
	}
	return Platform{}, false
}

// Source is the guide as read from a source folder: its index and the text of every Markdown file in it.
type Source struct {
	Index Index
	// Files holds every file of the folder except the index, by name, with "\r\n" turned into "\n".
	Files map[string]string
}

// FileName is the source file of a page in a language.
func FileName(page, lang string) string { return page + "." + lang + ".md" }

// OutputName is the file of a page in a language in a target's output.
func OutputName(page, lang string) string { return "guide-" + page + "." + lang + ".md" }

// Load reads a source folder: index.json, strictly (an unknown field is an error), and every other file.
// Files and folders whose name starts with a dot are skipped. Load does not check the rules: see Validate.
func Load(fsys fs.FS) (*Source, error) {
	raw, err := fs.ReadFile(fsys, IndexFile)
	if err != nil {
		return nil, fmt.Errorf("guide: reading the source index: %w", err)
	}
	src := &Source{Files: map[string]string{}}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&src.Index); err != nil {
		return nil, fmt.Errorf("guide: %s: %w", IndexFile, err)
	}
	err = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if strings.HasPrefix(path.Base(name), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || name == IndexFile {
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		src.Files[name] = strings.ReplaceAll(string(data), "\r\n", "\n")
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("guide: reading the source: %w", err)
	}
	return src, nil
}

// Output is what a target gets: file name → content. Rendering the same source twice gives the same bytes.
type Output map[string][]byte

// Names lists the output's files in a stable order.
func (o Output) Names() []string {
	names := make([]string, 0, len(o))
	for n := range o {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
