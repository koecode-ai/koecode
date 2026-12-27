// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mobileapps

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// What the Mac's welcome takes from the source, relative to the root of the repository. Only the macOS target has
// them: the Google Play badge never goes into an app that the App Store reviews (README, «The badges»). The
// generator owns these places: it deletes there whatever it did not generate.
const (
	// MacBadgesDir is a folder of the macOS target's asset catalog, a synchronized folder of the Xcode project, so
	// adding image sets never changes project.pbxproj. Its Contents.json gives it a namespace: the Mac looks a
	// badge up as "StoreBadges/<id>-<language>".
	MacBadgesDir = "apple/macOS/Assets.xcassets/StoreBadges"
	// MacSwift is the generated Swift listing the stores and badges.
	MacSwift = "apple/macOS/Generated/MobileApps.swift"
)

// Regenerate is the command that rewrites what the generator writes, for the messages.
const Regenerate = "go -C assets/mobile-apps run ./cmd/generate"

// Output is what the generator writes: file contents by slash-separated path from the root of the repository.
type Output struct {
	Files map[string][]byte
}

// MacBadgeImage is the asset catalog name of a store's badge in a language.
func MacBadgeImage(store, lang string) string {
	return path.Base(MacBadgesDir) + "/" + store + "-" + lang
}

// The asset catalog's own JSON layout (Xcode's spacing and key order), so opening the catalog in Xcode does not
// rewrite the generated files.
const macFolderContents = `{
  "info" : {
    "author" : "xcode",
    "version" : 1
  },
  "properties" : {
    "provides-namespace" : true
  }
}
`

// A badge is drawn as it is published: its vector data kept, never tinted.
const macImageSetContents = `{
  "images" : [
    {
      "filename" : "%s",
      "idiom" : "universal"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  },
  "properties" : {
    "preserves-vector-representation" : true,
    "template-rendering-intent" : "original"
  }
}
`

// GenerateMac returns the Mac's files from the validated source s, whose badges are read from fsys (the source
// folder). The badges are copied byte for byte. The output depends only on the source.
func GenerateMac(s *Source, fsys fs.FS) (*Output, error) {
	o := &Output{Files: map[string][]byte{}}
	o.Files[MacBadgesDir+"/Contents.json"] = []byte(macFolderContents)
	for _, store := range s.Stores.Stores {
		for _, lang := range Languages {
			badge := store.Badge[lang]
			data, err := fs.ReadFile(fsys, badge.File)
			if err != nil {
				return nil, err
			}
			dir := MacBadgesDir + "/" + store.ID + "-" + lang + ".imageset"
			o.Files[dir+"/"+path.Base(badge.File)] = data
			o.Files[dir+"/Contents.json"] = []byte(fmt.Sprintf(macImageSetContents, path.Base(badge.File)))
		}
	}
	o.Files[MacSwift] = macSwift(s)
	return o, nil
}

// swiftString is a Swift string literal of s.
func swiftString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7F || r == 0xA0:
			fmt.Fprintf(&b, "\\u{%X}", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func number(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func macSwift(s *Source) []byte {
	var b strings.Builder
	b.WriteString(`// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/mobile-apps: do not edit. Regenerate with ` + "`" + Regenerate + "`" + `.

import Foundation

/// The stores and badges for «Link your phone», in display order.
/// Only the macOS target includes the Google Play badge.
nonisolated enum MobileApps {
    /// The apps' languages, the ones every listing and badge is given in.
    enum Language: String, CaseIterable, Sendable {
`)
	for _, lang := range Languages {
		fmt.Fprintf(&b, "        case %s\n", lang)
	}
	b.WriteString(`    }

    /// A store's official badge in one language: its image set, what it says (its link's accessible name) and its
    /// SVG's viewBox, whose ratio it is drawn with.
    struct Badge: Equatable, Sendable {
        let image: String
        let text: String
        let width: Double
        let height: Double
    }

    /// A store of the mobile app: its listing and its badge in each language.
    struct Store: Equatable, Sendable {
        let id: String
        let listing: [Language: String]
        let badge: [Language: Badge]
    }

    /// The stores, in the order of their badges: the App Store's first.
    static let stores: [Store] = [
`)
	for _, store := range s.Stores.Stores {
		fmt.Fprintf(&b, "        Store(\n            id: %s,\n            listing: [\n", swiftString(store.ID))
		for _, lang := range Languages {
			fmt.Fprintf(&b, "                .%s: %s,\n", lang, swiftString(store.Listing[lang]))
		}
		b.WriteString("            ],\n            badge: [\n")
		for _, lang := range Languages {
			badge := store.Badge[lang]
			fmt.Fprintf(&b, "                .%s: Badge(image: %s, text: %s, width: %s, height: %s),\n", lang,
				swiftString(MacBadgeImage(store.ID, lang)), swiftString(badge.Text), number(badge.Width), number(badge.Height))
		}
		b.WriteString("            ]\n        ),\n")
	}
	b.WriteString("    ]\n}\n")
	return []byte(b.String())
}

// owned lists the files of the repository at root that belong to the generator, whether or not the current source
// still generates them.
func owned(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(MacBadgesDir)), func(full string, d fs.DirEntry, err error) error {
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
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(MacSwift))); err == nil {
		files = append(files, MacSwift)
	}
	sort.Strings(files)
	return files, nil
}

// Problem is one difference between the generated files and the ones on disk.
type Problem struct {
	Path string
	Kind string // "missing", "stale" or "extra"
}

func (p Problem) String() string {
	return fmt.Sprintf("%s is %s", p.Path, p.Kind)
}

// Check compares the generated output with the files under root, and returns every file that is missing, stale
// (generated from an older source) or extra (no longer generated).
func Check(root string, o *Output) ([]Problem, error) {
	existing, err := owned(root)
	if err != nil {
		return nil, err
	}
	var problems []Problem
	for _, file := range keys(o.Files) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			problems = append(problems, Problem{file, "missing"})
		case err != nil:
			return nil, err
		case !bytes.Equal(data, o.Files[file]):
			problems = append(problems, Problem{file, "stale"})
		}
	}
	for _, file := range existing {
		if _, ok := o.Files[file]; !ok {
			problems = append(problems, Problem{file, "extra"})
		}
	}
	return problems, nil
}

// Write makes the files under root match the output: it writes what changed and deletes what the generator owns but
// no longer generates, with the image sets left empty.
func Write(root string, o *Output) error {
	existing, err := owned(root)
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
		if dir := path.Dir(file); dir != MacBadgesDir && strings.HasPrefix(dir, MacBadgesDir+"/") {
			// An image set left empty goes too; one that is not empty stays (Remove fails).
			_ = os.Remove(filepath.Join(root, filepath.FromSlash(dir)))
		}
	}
	for _, file := range keys(o.Files) {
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
