// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"fmt"
	"strings"
)

// The Swift accessors: the Apple apps read their texts only through L10n, one accessor per key that reaches
// an Apple platform, named after the key in lowerCamelCase. A key without placeholders is a static constant;
// one with placeholders is a function whose arguments are labelled with the placeholders' names, String or
// Int by their type, in the order of their declaration. A plural is a function of an Int: the stringsdict
// the build generates picks the form.
//
// The voice's phrases (the spoken area) have their own accessors, in apple/Shared/Generated/Spoken.swift: one
// function per phrase, named after its key without "spoken_" (spoken_permission_read_detail is
// Spoken.permissionReadDetail(detail:language:)), which reads the voice's table in the voice's language.
//
// The keys of every Apple platform go in apple/Shared/Generated/L10n.swift, those of some only under the
// condition of their platforms (#if os(macOS) || os(iOS)). The keys of the Mac alone go in
// apple/macOS/Generated/L10n+Mac.swift, which only the Mac app is built from, so that nothing of the Mac's
// buying is in the sources of the phones. The system area (Info.plist) has no accessors.

// Paths of the generated Swift files, relative to the repository.
const (
	SwiftSharedFile = "apple/Shared/Generated/L10n.swift"
	SwiftMacFile    = "apple/macOS/Generated/L10n+Mac.swift"
	// SwiftSpokenFile holds the voice's accessors, Spoken: one function per phrase of the spoken area.
	SwiftSpokenFile = "apple/Shared/Generated/Spoken.swift"
)

// SwiftCommand is the command that regenerates the Swift files.
const SwiftCommand = "go -C assets/texts run ./cmd/texts swift"

// applePlatforms are the Apple platforms in order, with their Swift condition.
var applePlatforms = []struct{ id, os string }{
	{"mac", "os(macOS)"},
	{"ios", "os(iOS)"},
	{"watch", "os(watchOS)"},
}

// SwiftName is the accessor of a key: its words in lowerCamelCase (plan_status_needs_attention is
// planStatusNeedsAttention).
func SwiftName(key string) string {
	parts := strings.Split(key, "_")
	var b strings.Builder
	for i, p := range parts {
		if i > 0 && p != "" {
			p = strings.ToUpper(p[:1]) + p[1:]
		}
		b.WriteString(p)
	}
	return b.String()
}

// swiftKeywords are the Swift words that need backticks as a name.
var swiftKeywords = map[string]bool{
	"associatedtype": true, "class": true, "deinit": true, "enum": true, "extension": true, "fileprivate": true,
	"func": true, "import": true, "init": true, "inout": true, "internal": true, "let": true, "open": true,
	"operator": true, "private": true, "protocol": true, "public": true, "rethrows": true, "static": true,
	"struct": true, "subscript": true, "typealias": true, "var": true, "break": true, "case": true,
	"catch": true, "continue": true, "default": true, "defer": true, "do": true, "else": true,
	"fallthrough": true, "for": true, "guard": true, "if": true, "in": true, "repeat": true, "return": true,
	"throw": true, "switch": true, "where": true, "while": true, "as": true, "false": true, "is": true,
	"nil": true, "self": true, "super": true, "throws": true, "true": true, "try": true, "some": true,
	"any": true, "await": true, "async": true, "_": true,
}

func swiftIdent(name string) string {
	if swiftKeywords[name] {
		return "`" + name + "`"
	}
	return name
}

// appleCondition is the Swift condition of a key's Apple platforms: "" for every Apple platform, and
// whether it reaches the Mac alone. ok is false when it reaches no Apple platform.
func appleCondition(e *Entry) (cond string, macOnly, ok bool) {
	var conds, ids []string
	for _, p := range applePlatforms {
		if e.For(p.id) {
			conds = append(conds, p.os)
			ids = append(ids, p.id)
		}
	}
	switch {
	case len(ids) == 0:
		return "", false, false
	case len(ids) == len(applePlatforms):
		return "", false, true
	}
	return strings.Join(conds, " || "), len(ids) == 1 && ids[0] == "mac", true
}

// GenerateSwift writes the Swift accessors of a catalog. It refuses a catalog with problems, and fails
// when two keys of an Apple platform give the same accessor.
func GenerateSwift(cat *Catalog, probs Problems) ([]GeneratedFile, error) {
	if len(probs) > 0 {
		return nil, probs
	}
	type item struct {
		e    *Entry
		cond string
	}
	var shared, mac []item
	seen := map[string]string{}
	for _, e := range cat.Entries {
		if e.Area == "system" {
			continue
		}
		cond, macOnly, ok := appleCondition(e)
		if !ok {
			continue
		}
		name := SwiftName(e.Key)
		if prev, dup := seen[name]; dup {
			probs = append(probs, Problem{File: FileName(e.Area, Template), Key: e.Key,
				Msg: fmt.Sprintf("its Swift accessor %s is also the one of %s", name, prev)})
			continue
		}
		seen[name] = e.Key
		if macOnly {
			mac = append(mac, item{e, cond})
		} else {
			shared = append(shared, item{e, cond})
		}
	}
	if len(probs) > 0 {
		return nil, probs
	}
	write := func(items []item, b *bytes.Buffer, indent, modifiers string) {
		byArea := map[string][]item{}
		for _, it := range items {
			byArea[it.e.Area] = append(byArea[it.e.Area], it)
		}
		areas := sortedKeys(byArea)
		for i, area := range areas {
			if i > 0 {
				b.WriteString("\n")
			}
			fmt.Fprintf(b, "%s// MARK: - %s\n", indent, area)
			for _, it := range byArea[area] {
				b.WriteString("\n")
				if it.cond != "" {
					fmt.Fprintf(b, "%s#if %s\n", indent, it.cond)
				}
				swiftAccessor(b, it.e, indent, modifiers)
				if it.cond != "" {
					fmt.Fprintf(b, "%s#endif\n", indent)
				}
			}
		}
	}
	var s bytes.Buffer
	s.WriteString(swiftHeader)
	s.WriteString(`/// The interface texts of the Apple apps, one accessor per key of ../assets/texts/source that reaches an Apple
/// platform (assets/texts/README.md). Each reads the table the build generates into its bundle from the catalog;
/// a key of some Apple platforms only exists in their builds, and the Mac's alone are in macOS/Generated.
nonisolated public enum L10n {
`)
	write(shared, &s, "    ", "public static")
	s.WriteString("}\n")

	var m bytes.Buffer
	m.WriteString(swiftHeader)
	m.WriteString(`#if os(macOS)
/// The interface texts of the Mac app alone (assets/texts/README.md): only the Mac app is built from macOS/.
extension L10n {
`)
	for i := range mac {
		mac[i].cond = "" // the whole file is the Mac's
	}
	write(mac, &m, "    ", "nonisolated public static")
	m.WriteString("}\n#endif\n")
	spoken, sp := swiftSpoken(cat)
	if len(sp) > 0 {
		return nil, sp
	}
	return []GeneratedFile{{Path: SwiftSharedFile, Data: s.Bytes()}, {Path: SwiftMacFile, Data: m.Bytes()}, {Path: SwiftSpokenFile, Data: spoken}}, nil
}

// SpokenSwiftName is the accessor of a phrase of the voice: its key without "spoken_", in lowerCamelCase
// (spoken_permission_read_detail is permissionReadDetail).
func SpokenSwiftName(key string) string {
	return SwiftName(strings.TrimPrefix(key, SpokenKeyPrefix))
}

// swiftSpoken writes Spoken.swift: one function per phrase that reaches an Apple platform, with a String
// argument per placeholder (an Int one for an int), labelled with its name, and the voice's language last. It
// reads the phrase through SpokenTable (apple/Shared/Texts/SpokenTable.swift), which fills the arguments by
// name.
func swiftSpoken(cat *Catalog) ([]byte, Problems) {
	var probs Problems
	var b bytes.Buffer
	b.WriteString(swiftHeader)
	b.WriteString(`/// The phrases of the voice, one function per key of ../assets/texts/source/spoken.<lang>.arb that reaches an
/// Apple platform (assets/texts/README.md, «The voice»). Each says its phrase in the voice's language, read from
/// the table the build puts into the bundle, spoken.json, through SpokenTable: a language without the phrase, or
/// a code that is not a language of the voice, already has its fallback there.
nonisolated public enum Spoken {
`)
	var entries []*Entry
	if cat.Spoken != nil {
		entries = cat.Spoken.Entries
	}
	first := true
	for _, e := range entries {
		cond, _, ok := appleCondition(e)
		if !ok {
			continue
		}
		file := FileName(SpokenArea, Template)
		var params, args []string
		for _, p := range e.Placeholders {
			if p.Name == "language" {
				probs = append(probs, Problem{File: file, Key: e.Key, Msg: "a placeholder of the voice is not called language: its Swift accessor takes the voice's language by that name"})
				continue
			}
			typ, value := "String", p.Name
			if swiftKeywords[p.Name] {
				value = p.Name + "Value"
			}
			label := p.Name
			if value != p.Name {
				label += " " + value
			}
			if p.Type == TypeInt {
				typ, value = "Int", "String("+value+")"
			}
			params = append(params, label+": "+typ)
			args = append(args, swiftString(p.Name)+": "+value)
		}
		params = append(params, "language: String")
		if !first {
			b.WriteString("\n")
		}
		first = false
		if cond != "" {
			fmt.Fprintf(&b, "    #if %s\n", cond)
		}
		doc := strings.NewReplacer("\n", `\n`, "\r", `\r`).Replace(e.Text[Template])
		fmt.Fprintf(&b, "    /// %s\n", doc)
		fmt.Fprintf(&b, "    public static func %s(%s) -> String {\n", swiftIdent(SpokenSwiftName(e.Key)), strings.Join(params, ", "))
		if len(args) == 0 {
			fmt.Fprintf(&b, "        SpokenTable.shared.text(%s, language: language)\n", swiftString(e.Key))
		} else {
			fmt.Fprintf(&b, "        SpokenTable.shared.text(%s, language: language, arguments: [%s])\n", swiftString(e.Key), strings.Join(args, ", "))
		}
		b.WriteString("    }\n")
		if cond != "" {
			b.WriteString("    #endif\n")
		}
	}
	b.WriteString("}\n")
	return b.Bytes(), probs
}

const swiftHeader = `// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/texts: do not edit. Regenerate with ` + "`" + SwiftCommand + "`" + `.

import Foundation

`

// swiftAccessor writes the accessor of a key, with its English text as its documentation.
func swiftAccessor(b *bytes.Buffer, e *Entry, indent, modifiers string) {
	doc := strings.NewReplacer("\n", `\n`, "\r", `\r`).Replace(e.Text[Template])
	fmt.Fprintf(b, "%s/// %s\n", indent, doc)
	name := swiftIdent(SwiftName(e.Key))
	lookup := fmt.Sprintf("String(localized: %s)", swiftString(e.AppleName()))
	if len(e.Placeholders) == 0 {
		fmt.Fprintf(b, "%s%s let %s = %s\n", indent, modifiers, name, lookup)
		return
	}
	var params, args []string
	for _, p := range e.Placeholders {
		typ := "String"
		if p.Type == TypeInt {
			typ = "Int"
		}
		inner := p.Name
		if swiftKeywords[inner] {
			inner += "Value"
		}
		label := p.Name
		if inner != p.Name {
			label = p.Name + " " + inner
		}
		params = append(params, label+": "+typ)
		args = append(args, inner)
	}
	fmt.Fprintf(b, "%s%s func %s(%s) -> String {\n", indent, modifiers, name, strings.Join(params, ", "))
	fmt.Fprintf(b, "%s    String(format: %s, %s)\n", indent, lookup, strings.Join(args, ", "))
	fmt.Fprintf(b, "%s}\n", indent)
}

// swiftString quotes a key as a Swift string literal.
func swiftString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
