// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package projecticons

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// What the Apple apps take from the source, relative to the root of the repository. apple/Shared is a synchronized
// folder of the Xcode project in the macOS and iOS targets, so these files never change project.pbxproj. The
// generator owns these places: it deletes there whatever it did not generate.
const (
	// MacSwift is the generated `ProjectIcon`, the enum the Mac's picker and the project models use.
	MacSwift = "apple/Shared/Generated/ProjectIcons.swift"
	// MacStringsTable is the strings table of the icons' names, one per language (MacStrings).
	MacStringsTable = "ProjectIcons"
)

// MacStrings is the strings file of the icons' names in lang.
func MacStrings(lang string) string {
	return "apple/Shared/Resources/" + lang + ".lproj/" + MacStringsTable + ".strings"
}

// Regenerate is the command that rewrites what the generator writes, for the messages.
const Regenerate = "go -C assets/project-icons run ./cmd/generate"

// Output is what the generator writes: file contents by slash-separated path from the root of the repository.
type Output struct {
	Files map[string][]byte
}

// GenerateMac returns the Apple apps' files from the checked icons: the Swift enum, in the source's order, and a
// strings table of the names per language. The output depends only on the icons.
func GenerateMac(icons []Icon) *Output {
	o := &Output{Files: map[string][]byte{}}
	o.Files[MacSwift] = macSwift(icons)
	for _, lang := range Languages {
		o.Files[MacStrings(lang)] = macStrings(icons, lang)
	}
	return o
}

// quoted is a string literal of s for Swift and for a strings file, which escape alike.
func quoted(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7F:
			fmt.Fprintf(&b, "\\U%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func macSwift(icons []Icon) []byte {
	var b strings.Builder
	b.WriteString(`// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/project-icons: do not edit. Regenerate with ` + "`" + Regenerate + "`" + `.

import Foundation

/// The icons a project may choose, in the order the pickers show them (../assets/project-icons, its README). A
/// case's raw value is the SF Symbol the project stores; its name is the engine's for the same icon.
public enum ProjectIcon: String, Codable, CaseIterable {
`)
	for _, icon := range icons {
		fmt.Fprintf(&b, "    case %s = %s\n", icon.Name, quoted(icon.Symbol))
	}
	fmt.Fprintf(&b, `
    /// The icon of a project that chose none, and of a symbol this list does not have.
    public static var `+"`default`"+`: ProjectIcon { .%s }

    /// The icon's name for people, in the app's language (`+MacStringsTable+`.strings): what VoiceOver says for
    /// it in a picker.
    public var localizedName: String {
        switch self {
`, icons[0].Name)
	for _, icon := range icons {
		fmt.Fprintf(&b, "        case .%s: return String(localized: %s, table: %s)\n", icon.Name, quoted(icon.Name), quoted(MacStringsTable))
	}
	b.WriteString("        }\n    }\n}\n")
	return []byte(b.String())
}

func macStrings(icons []Icon, lang string) []byte {
	var b strings.Builder
	b.WriteString("/* Generated from assets/project-icons: do not edit. Regenerate with `" + Regenerate + "`. */\n")
	b.WriteString("/* The project icons' names (ProjectIcon.localizedName), by the icon's name. */\n\n")
	for _, icon := range icons {
		fmt.Fprintf(&b, "%s = %s;\n", quoted(icon.Name), quoted(icon.Text(lang)))
	}
	return []byte(b.String())
}

// owned lists the files of the repository at root that belong to the generator, whether or not the current source
// still generates them.
func owned(root string) ([]string, error) {
	var files []string
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(MacSwift))); err == nil {
		files = append(files, MacSwift)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	tables, err := filepath.Glob(filepath.Join(root, "apple", "Shared", "Resources", "*.lproj", MacStringsTable+".strings"))
	if err != nil {
		return nil, err
	}
	for _, full := range tables {
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return nil, err
		}
		files = append(files, filepath.ToSlash(rel))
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

func sortedKeys(files map[string][]byte) []string {
	keys := make([]string, 0, len(files))
	for key := range files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Check compares the generated output with the files under root, and returns every file that is missing, stale
// (generated from an older source) or extra (no longer generated).
func Check(root string, o *Output) ([]Problem, error) {
	existing, err := owned(root)
	if err != nil {
		return nil, err
	}
	var problems []Problem
	for _, file := range sortedKeys(o.Files) {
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
// no longer generates.
func Write(root string, o *Output) error {
	existing, err := owned(root)
	if err != nil {
		return err
	}
	for _, file := range existing {
		if _, ok := o.Files[file]; !ok {
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(file))); err != nil {
				return err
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
