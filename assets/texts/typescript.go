// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"fmt"
	"strings"
)

// The TypeScript keys: the desktop app reads its texts with t(key, ...args) of @koe/texts, whose types come from
// one generated file, desktop/packages/texts/src/generated/keys.ts. It holds the interface TextArguments, one member
// per key that reaches the desktop with the tuple of its arguments in the order of their declaration (a plural's
// argument is a number, any other a string or a number), so that a key the desktop does not get, or a call with an
// argument missing or extra, does not compile; TextKey, the union of the keys; and PLURAL_ARGUMENTS, the position
// of the argument each plural is chosen by. It also holds SpokenArguments, one member per phrase of the voice
// (the area spoken) that reaches the desktop, with the object of its arguments by name, and SpokenKey, their union,
// for spokenText of @koe/voice. The tables themselves are not in it: the build generates them (`generate -target
// desktop`, `spoken -target desktop`).

// TypeScriptFile is the path of the generated keys, relative to the repository.
const TypeScriptFile = "desktop/packages/texts/src/generated/keys.ts"

// TypeScriptCommand is the command that regenerates it.
const TypeScriptCommand = "go -C assets/texts run ./cmd/texts typescript"

// tsReserved are the words a tuple's label cannot be; such a placeholder gets "Value" after its name.
var tsReserved = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true, "continue": true, "debugger": true,
	"default": true, "delete": true, "do": true, "else": true, "enum": true, "export": true, "extends": true,
	"false": true, "finally": true, "for": true, "function": true, "if": true, "import": true, "in": true,
	"instanceof": true, "new": true, "null": true, "return": true, "super": true, "switch": true, "this": true,
	"throw": true, "true": true, "try": true, "typeof": true, "var": true, "void": true, "while": true, "with": true,
}

// GenerateTypeScript writes the desktop's keys.ts. It refuses a catalog with problems.
func GenerateTypeScript(cat *Catalog, probs Problems) (GeneratedFile, error) {
	if len(probs) > 0 {
		return GeneratedFile{}, probs
	}
	var b bytes.Buffer
	b.WriteString(`// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/texts: do not edit. Regenerate with ` + "`" + TypeScriptCommand + "`" + `.

/** An argument of a text: a string, or a number, which @koe/texts writes in the language's format. */
export type TextArgument = string | number;

/**
 * The keys of ../assets/texts/source that reach the desktop app (assets/texts/README.md), each with its arguments
 * in the order of their declaration: ` + "`t(key, ...args)`" + ` takes exactly these. A plural's argument is a number.
 */
export interface TextArguments {
`)
	var plurals []string
	for _, e := range entriesFor(cat, "desktop") {
		doc := strings.NewReplacer("\n", `\n`, "\r", `\r`, "*/", `*\/`).Replace(e.Text[Template])
		fmt.Fprintf(&b, "  /** %s */\n", doc)
		pluralArg := ""
		if e.IsPlural() {
			argUses(e.Nodes[Template], func(string) {}, func(name string) { pluralArg = name })
		}
		var args []string
		for i, p := range e.Placeholders {
			label := p.Name
			if tsReserved[label] {
				label += "Value"
			}
			typ := "TextArgument"
			if p.Name == pluralArg {
				typ = "number"
				plurals = append(plurals, fmt.Sprintf("  %s: %d,\n", jsonString(e.Key), i))
			}
			args = append(args, label+": "+typ)
		}
		fmt.Fprintf(&b, "  readonly %s: readonly [%s];\n", jsonString(e.Key), strings.Join(args, ", "))
	}
	b.WriteString(`}

/** A key of the catalog that reaches the desktop app. */
export type TextKey = keyof TextArguments;

/** The plurals: each key with the position of the argument its form is chosen by (Intl.PluralRules). */
export const PLURAL_ARGUMENTS: Readonly<Partial<Record<TextKey, number>>> = {
`)
	for _, p := range plurals {
		b.WriteString(p)
	}
	b.WriteString("};\n")
	typeScriptSpoken(&b, cat)
	return GeneratedFile{Path: TypeScriptFile, Data: b.Bytes()}, nil
}

// typeScriptSpoken writes SpokenArguments and SpokenKey: a phrase without arguments takes none, and one with
// arguments takes an object of them, by name, as the phrase fills them.
func typeScriptSpoken(b *bytes.Buffer, cat *Catalog) {
	b.WriteString(`
/**
 * The phrases of the voice that reach the desktop app (../assets/texts/source/spoken.<lang>.arb, assets/texts/README.md,
 * «The voice»), each with its arguments: none, or an object of them by name. ` + "`spokenText(language, key, ...args)`" + `
 * of @koe/voice takes exactly these.
 */
export interface SpokenArguments {
`)
	if cat.Spoken != nil {
		for _, e := range cat.Spoken.Entries {
			if !e.For("desktop") {
				continue
			}
			doc := strings.NewReplacer("\n", `\n`, "\r", `\r`, "*/", `*\/`).Replace(e.Text[Template])
			fmt.Fprintf(b, "  /** %s */\n", doc)
			if len(e.Placeholders) == 0 {
				fmt.Fprintf(b, "  readonly %s: readonly [];\n", jsonString(e.Key))
				continue
			}
			fields := make([]string, len(e.Placeholders))
			for i, p := range e.Placeholders {
				fields[i] = "readonly " + jsonString(p.Name) + ": TextArgument"
			}
			fmt.Fprintf(b, "  readonly %s: readonly [arguments: { %s }];\n", jsonString(e.Key), strings.Join(fields, "; "))
		}
	}
	b.WriteString(`}

/** A phrase of the voice that reaches the desktop app. */
export type SpokenKey = keyof SpokenArguments;
`)
}
