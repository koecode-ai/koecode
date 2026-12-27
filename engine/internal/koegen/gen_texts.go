// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"fmt"
	"go/format"
	"strconv"
	"strings"
)

// What koegen generates from the text catalog (texts.yaml, Model.Texts):
//   - Go: the package textsGoDir, one constructor per code with a
//     typed parameter per argument, which fills Text.text from the English
//     template. The fallback of the kinds that are not strings is written by
//     the hand-written fallback.go of that package.
//   - Swift, Kotlin and TypeScript: CatalogText, an enum (in TypeScript a
//     union) of the codes with their typed
//     arguments and English templates, and the conversion of a received Text
//     to it (Texts.swift, Texts.kt).
//   - docs/texts.md, the catalog's page.
//
// Every one is generated only when the schema has the def Text.

// catalogTextName is the generated enum of the codes in Swift, Kotlin and
// TypeScript.
const catalogTextName = "CatalogText"

// textFallbackDoc says how the Go constructors write each kind in the English
// fallback (fallback.go of the texts package); docs/texts.md lists it.
var textFallbackDoc = []struct {
	kind            TextArgKind
	wire, fallback  string
	goType, goValue string // the constructor's parameter type, and its wire value (%s: the parameter)
	goText          string // its English rendering (%s: the parameter)
}{
	{TextArgString, "a string", "as it is", "string", "%s", "%s"},
	{TextArgInt, "an integer", "in decimal digits, with no grouping: `1234`", "int", "int64(%s)", "strconv.Itoa(%s)"},
	{TextArgDurationMS, "an integer: milliseconds", "`450 ms` under a second; otherwise the days, hours, minutes and seconds that are not zero, truncated to the second and separated by spaces: `45s`, `2m 30s`, `1h 5m`, `1d 3h`; a negative duration starts with `-`", "time.Duration", "%s.Milliseconds()", "durationText(%s.Milliseconds())"},
	{TextArgTimeMS, "an integer: unix milliseconds", "in UTC, to the second: `2026-11-13 09:05:00 UTC`", "time.Time", "%s.UnixMilli()", "timeText(%s.UnixMilli())"},
	{TextArgText, "a nested `Text` map", "its `text`", "koewire.Text", "%s.Value()", "%s.Text"},
	{TextArgTextList, "an array of `Text` maps", "their `text`s in order, joined with `, `; an empty list is an empty string", "[]koewire.Text", "koewire.TextListValue(%s)", "listText(%s)"},
}

func textKindInfo(k TextArgKind) (goType, goValue, goText string) {
	for _, f := range textFallbackDoc {
		if f.kind == k {
			return f.goType, f.goValue, f.goText
		}
	}
	panic("koegen: unknown text argument kind " + string(k))
}

// textCodeNames spells every code with spell and reports the codes whose
// spelling collides, or is in reserved.
func textCodeNames(m *Model, lang string, spell func(Name) string, reserved map[string]bool) ([]string, error) {
	names := make([]string, len(m.Texts))
	seen := map[string]string{}
	var errs []string
	for i, e := range m.Texts {
		n := spell(e.Name)
		bare := strings.Trim(n, "`")
		switch {
		case reserved[bare]:
			errs = append(errs, fmt.Sprintf("%s: code %s: %s name %s is taken", textsFile, e.Code, lang, bare))
		case seen[bare] != "":
			errs = append(errs, fmt.Sprintf("%s: code %s: %s name %s is also the name of code %s", textsFile, e.Code, lang, bare, seen[bare]))
		}
		seen[bare] = e.Code
		names[i] = n
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s text names:\n  %s", lang, strings.Join(errs, "\n  "))
	}
	return names, nil
}

// textArgNames spells the arguments of an entry with spell and reports the
// ones in reserved.
func textArgNames(e *TextEntry, lang string, spell func(Name) string, reserved map[string]bool) ([]string, error) {
	out := make([]string, len(e.Args))
	for i, a := range e.Args {
		out[i] = spell(a.Name)
		if reserved[strings.Trim(out[i], "`")] {
			return nil, fmt.Errorf("%s: code %s: argument %s: %s name %s is taken", textsFile, e.Code, a.Key, lang, out[i])
		}
	}
	return out, nil
}

// --- Go ---

// goTextReserved are the names a Go constructor's parameter must not take:
// the keywords, the predeclared identifiers it could hide and the packages
// and helpers its body uses. Such a parameter gets the suffix "Arg".
var goTextReserved = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true, "default": true,
	"defer": true, "else": true, "fallthrough": true, "for": true, "func": true, "go": true, "goto": true,
	"if": true, "import": true, "interface": true, "map": true, "package": true, "range": true,
	"return": true, "select": true, "struct": true, "switch": true, "type": true, "var": true,
	"any": true, "string": true, "int": true, "int64": true, "bool": true, "nil": true, "true": true,
	"false": true, "len": true, "append": true, "make": true, "new": true,
	"koewire": true, "time": true, "strconv": true,
	"durationText": true, "timeText": true, "listText": true,
}

// goParam spells a constructor parameter: lowerCamel with Go initialisms.
func goParam(n Name) string {
	s := n[0] + goName(n[1:])
	if goTextReserved[s] {
		s += "Arg"
	}
	return s
}

// goTextsFile is texts_gen.go of the texts package.
func goTextsFile(m *Model) (string, error) {
	pkg := textsGoDir[strings.LastIndex(textsGoDir, "/")+1:]
	funcs, err := textCodeNames(m, "Go", goName, nil)
	if err != nil {
		return "", err
	}
	imports := map[string]bool{goImport: true}
	var body strings.Builder
	// The codes as constants, for the engine code that recognises a Text
	// by its code.
	if len(m.Texts) > 0 {
		isFunc := make(map[string]bool, len(funcs))
		for _, f := range funcs {
			isFunc[f] = true
		}
		body.WriteString("// The codes of the catalog.\nconst (\n")
		for i, e := range m.Texts {
			if isFunc["Code"+funcs[i]] {
				return "", fmt.Errorf("texts: the constant Code%s of %s is also a constructor's name", funcs[i], e.Code)
			}
			fmt.Fprintf(&body, "\tCode%s = %q\n", funcs[i], e.Code)
		}
		body.WriteString(")\n\n")
	}
	for i, e := range m.Texts {
		params := make([]string, len(e.Args))
		value := map[string]string{}
		text := map[string]string{}
		for j, a := range e.Args {
			p := goParam(a.Name)
			typ, val, txt := textKindInfo(a.Kind)
			params[j] = p + " " + typ
			value[a.Key] = fmt.Sprintf(val, p)
			text[a.Key] = fmt.Sprintf(txt, p)
			switch a.Kind {
			case TextArgInt:
				imports["strconv"] = true
			case TextArgDurationMS, TextArgTimeMS:
				imports["time"] = true
			}
		}
		doc := fmt.Sprintf("%s is the text %s:\n\n\t%s", funcs[i], e.Code, e.En)
		if len(e.Where) > 0 {
			doc += "\n\nIt may go in " + strings.Join(e.Where, ", ") + "."
		}
		comment(&body, "", doc)
		fmt.Fprintf(&body, "func %s(%s) koewire.Text {\n\treturn koewire.Text{\n\t\tCode: Code%s,\n", funcs[i], strings.Join(params, ", "), funcs[i])
		if len(e.Args) > 0 {
			body.WriteString("\t\tArgs: map[string]any{\n")
			for _, a := range e.Args {
				fmt.Fprintf(&body, "\t\t\t%q: %s,\n", a.Key, value[a.Key])
			}
			body.WriteString("\t\t},\n")
		}
		var pieces []string
		for _, part := range e.Template {
			if part.Arg != "" {
				pieces = append(pieces, text[part.Arg])
			} else {
				pieces = append(pieces, strconv.Quote(part.Lit))
			}
		}
		if len(pieces) == 0 {
			pieces = []string{`""`}
		}
		fmt.Fprintf(&body, "\t\tText: %s,\n\t}\n}\n\n", strings.Join(pieces, " + "))
	}
	var b strings.Builder
	generatedHeader(&b, spdxEngine)
	fmt.Fprintf(&b, "package %s\n\nimport (\n", pkg)
	for _, imp := range sortedKeys(imports) {
		if imp != goImport {
			fmt.Fprintf(&b, "\t%q\n", imp)
		}
	}
	fmt.Fprintf(&b, "\n\t%q\n)\n\n", goImport)
	b.WriteString(body.String())
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return "", fmt.Errorf("texts_gen.go: %v\n%s", err, b.String())
	}
	return string(src), nil
}

// --- Swift ---

// swiftTextReserved are the members of CatalogText a case must not take.
var swiftTextReserved = map[string]bool{
	"unknown": true, "code": true, "englishTemplate": true, "englishTemplates": true,
	"knownCodes": true, "arguments": true, "init": true, "typed": true, "self": true, "Type": true,
}

// swiftTextArgs is how Swift types and reads an argument in a case.
var swiftTextArgs = textArgSpelling{
	types: [4]string{"String", "Int64", catalogTextName, "[" + catalogTextName + "]"},
	call:  func(helper, key string) string { return fmt.Sprintf("t.%s(%q)", helper, key) },
	then:  [4]string{"", "", ".map(" + catalogTextName + ".init)", "?.map(" + catalogTextName + ".init)"},
}

// textArgumentsDoc documents the generated table of argument kinds.
const textArgumentsDoc = "The arguments of every code of the catalog, in the order `texts.yaml` declares them: each\n" +
	"one's name, as in the template's `{name}` and the wire's `args`, and its kind. A client formats\n" +
	"each argument by its kind with this table, without one of its own. A code without arguments\n" +
	"has an empty list."

// textArgDoc describes the arguments of an entry for a doc comment.
func textArgDoc(e *TextEntry) string {
	if len(e.Args) == 0 {
		return ""
	}
	var s []string
	for _, a := range e.Args {
		s = append(s, fmt.Sprintf("`%s` (%s)", a.Key, a.Kind))
	}
	return "\n\nArguments: " + strings.Join(s, ", ") + "."
}

// textKindNote says how Swift, Kotlin and TypeScript type the integer kinds.
const textKindNote = "Arguments are typed by kind: `string` as a string, `int` as an integer, `duration_ms` and `time_ms`\n" +
	"as integer milliseconds (a duration, and a time since the Unix epoch) that the client formats\n" +
	"for its locale, `text` as a nested CatalogText and `text_list` as a list of them, in order.\n" +
	"An argument the catalog does not declare for the code is ignored."

func (g *swiftGen) textsFile() (string, error) {
	cat, err := newTextCatalog(g.m, "Swift", swiftMember, swiftTextReserved, swiftMember, nil)
	if err != nil {
		return "", err
	}
	cases := cat.cases
	tt := g.types["Text"]
	var b strings.Builder
	swiftHeader(&b)
	b.WriteString("/// The kind of an argument of a catalog text, as `texts.yaml` declares it; the raw value is its\n" +
		"/// name there.\n")
	fmt.Fprintf(&b, "public enum %sArgumentKind: String, Sendable, Equatable, CaseIterable {\n", catalogTextName)
	for _, k := range textArgKinds {
		if m := swiftMember(Name(strings.Split(string(k), "_"))); m == string(k) {
			fmt.Fprintf(&b, "    case %s\n", m)
		} else {
			fmt.Fprintf(&b, "    case %s = %s\n", m, strconv.Quote(string(k)))
		}
	}
	b.WriteString("}\n\n")
	b.WriteString("/// An argument of a catalog text: its name, as in the template's `{name}` and the wire's `args`,\n/// and its kind.\n")
	fmt.Fprintf(&b, "public struct %[1]sArgument: Sendable, Equatable, Hashable {\n    public let name: String\n    public let kind: %[1]sArgumentKind\n\n", catalogTextName)
	fmt.Fprintf(&b, "    public init(name: String, kind: %sArgumentKind) {\n        self.name = name\n        self.kind = kind\n    }\n}\n\n", catalogTextName)
	swiftDoc(&b, "", fmt.Sprintf("A text of the catalog (`texts.yaml`) with its arguments typed: what a client\n"+
		"translates. Convert a received `%[1]s` with `%[2]s(_:)` (or `.catalog`); a code this version\n"+
		"does not know, or one whose arguments do not fit the catalog, is `.unknown` with the `%[1]s`\n"+
		"as it came. Keep the `%[1]s`: its `text` is the English fallback to show when the client has\n"+
		"no translation.\n\n%[3]s", tt, catalogTextName, textKindNote))
	fmt.Fprintf(&b, "public indirect enum %s: Sendable, Equatable {\n", catalogTextName)
	for i, e := range g.m.Texts {
		swiftDoc(&b, "    ", fmt.Sprintf("`%s`: %s%s", e.Code, e.En, textArgDoc(e)))
		labels := cat.args[i]
		if len(e.Args) == 0 {
			fmt.Fprintf(&b, "    case %s\n", cases[i])
			continue
		}
		var ps []string
		for j, a := range e.Args {
			typ, _ := swiftTextArgs.arg(a.Kind, a.Key)
			ps = append(ps, labels[j]+": "+typ)
		}
		fmt.Fprintf(&b, "    case %s(%s)\n", cases[i], strings.Join(ps, ", "))
	}
	swiftDoc(&b, "    ", fmt.Sprintf("A code this version does not know, or one whose arguments do not fit the\ncatalog: the `%s` as it came, whose `text` is the English fallback.", tt))
	fmt.Fprintf(&b, "    case unknown(%s)\n\n", tt)

	b.WriteString("    /// The codes of the catalog.\n    public static let knownCodes: [String] = [\n")
	for _, e := range g.m.Texts {
		fmt.Fprintf(&b, "        %s,\n", strconv.Quote(e.Code))
	}
	b.WriteString("    ]\n\n")
	b.WriteString("    /// The English template of every code of the catalog; `{name}` stands for an argument.\n")
	b.WriteString("    public static let englishTemplates: [String: String] = [")
	if len(g.m.Texts) == 0 {
		b.WriteString(":")
	} else {
		b.WriteString("\n")
	}
	for _, e := range g.m.Texts {
		fmt.Fprintf(&b, "        %s: %s,\n", strconv.Quote(e.Code), strconv.Quote(e.En))
	}
	if len(g.m.Texts) > 0 {
		b.WriteString("    ")
	}
	b.WriteString("]\n\n")
	swiftDoc(&b, "    ", textArgumentsDoc)
	fmt.Fprintf(&b, "    public static let arguments: [String: [%sArgument]] = [", catalogTextName)
	if len(g.m.Texts) == 0 {
		b.WriteString(":")
	} else {
		b.WriteString("\n")
	}
	for _, e := range g.m.Texts {
		var as []string
		for _, a := range e.Args {
			as = append(as, fmt.Sprintf(".init(name: %s, kind: .%s)", strconv.Quote(a.Key), strings.Trim(swiftMember(Name(strings.Split(string(a.Kind), "_"))), "`")))
		}
		fmt.Fprintf(&b, "        %s: [%s],\n", strconv.Quote(e.Code), strings.Join(as, ", "))
	}
	if len(g.m.Texts) > 0 {
		b.WriteString("    ")
	}
	b.WriteString("]\n\n")

	fmt.Fprintf(&b, "    /// The case of `text`, or `.unknown(text)`.\n    public init(_ text: %s) {\n", tt)
	fmt.Fprintf(&b, "        self = %s.typed(text) ?? .unknown(text)\n    }\n\n", catalogTextName)
	fmt.Fprintf(&b, "    private static func typed(_ t: %s) -> %s? {\n        switch t.code {\n", tt, catalogTextName)
	for i, e := range g.m.Texts {
		fmt.Fprintf(&b, "        case %s:\n", strconv.Quote(e.Code))
		if len(e.Args) == 0 {
			fmt.Fprintf(&b, "            return .%s\n", strings.Trim(cases[i], "`"))
			continue
		}
		labels := cat.args[i]
		var guards, binds []string
		for j, a := range e.Args {
			_, read := swiftTextArgs.arg(a.Kind, a.Key)
			v := "arg" + goName(a.Name)
			guards = append(guards, fmt.Sprintf("let %s = %s", v, read))
			// A keyword needs no backticks as an argument label.
			binds = append(binds, strings.Trim(labels[j], "`")+": "+v)
		}
		fmt.Fprintf(&b, "            guard %s else { return nil }\n", strings.Join(guards, ",\n                  "))
		fmt.Fprintf(&b, "            return .%s(%s)\n", strings.Trim(cases[i], "`"), strings.Join(binds, ", "))
	}
	b.WriteString("        default:\n            return nil\n        }\n    }\n\n")

	b.WriteString("    /// The code, as on the wire.\n    public var code: String {\n        switch self {\n")
	for i, e := range g.m.Texts {
		fmt.Fprintf(&b, "        case .%s: return %s\n", strings.Trim(cases[i], "`"), strconv.Quote(e.Code))
	}
	b.WriteString("        case .unknown(let t): return t.code\n        }\n    }\n\n")
	b.WriteString("    /// The English template of the code; nil for `.unknown`.\n    public var englishTemplate: String? {\n")
	b.WriteString("        if case .unknown = self { return nil }\n")
	fmt.Fprintf(&b, "        return %s.englishTemplates[code]\n    }\n}\n\n", catalogTextName)
	fmt.Fprintf(&b, "extension %s {\n    /// The text as a case of the catalog, or `.unknown` with this text.\n", tt)
	fmt.Fprintf(&b, "    public var catalog: %s { %s(self) }\n}\n", catalogTextName, catalogTextName)
	return b.String(), nil
}

// --- Kotlin ---

// kotlinTextReserved are the members of CatalogText a case or an argument
// must not take.
var kotlinTextReserved = map[string]bool{
	"Unknown": true, "Companion": true, "code": true, "englishTemplate": true, "arguments": true,
}

// kotlinTextArgs is how Kotlin types and reads an argument in a case.
var kotlinTextArgs = textArgSpelling{
	types: [4]string{"kotlin.String", "kotlin.Long", catalogTextName, "kotlin.collections.List<" + catalogTextName + ">"},
	call:  func(helper, key string) string { return "t." + helper + "(" + kotlinQuote(key) + ")" },
	then:  [4]string{"", "", "?.let(::of)", "?.map(::of)"},
}

func (g *kotlinGen) textsFile() (string, error) {
	cat, err := newTextCatalog(g.m, "Kotlin", Name.Pascal, kotlinTextReserved, kotlinMember, kotlinTextReserved)
	if err != nil {
		return "", err
	}
	classes := cat.cases
	tt := g.types["Text"]
	var b strings.Builder
	generatedHeader(&b, spdxSchema)
	b.WriteString("@file:Suppress(\"RedundantVisibilityModifier\", \"unused\")\n\n")
	fmt.Fprintf(&b, "package %s\n\n", kotlinPackage)
	b.WriteString("/** The kind of an argument of a catalog text, as `texts.yaml` declares it; [wire] is its name there. */\n")
	fmt.Fprintf(&b, "public enum class %sArgumentKind(public val wire: kotlin.String) {\n", catalogTextName)
	for _, k := range textArgKinds {
		fmt.Fprintf(&b, "    %s(%s),\n", strings.ToUpper(string(k)), kotlinQuote(string(k)))
	}
	b.WriteString("}\n\n")
	b.WriteString("/** An argument of a catalog text: its [name], as in the template's `{name}` and the wire's `args`, and its [kind]. */\n")
	fmt.Fprintf(&b, "public data class %[1]sArgument(val name: kotlin.String, val kind: %[1]sArgumentKind)\n\n", catalogTextName)
	blockDoc(&b, "", fmt.Sprintf("A text of the catalog (`texts.yaml`) with its arguments typed: what a client\n"+
		"translates. Convert a received [%[1]s] with [%[2]s.of] (or [toCatalog]); a code this version\n"+
		"does not know, or one whose arguments do not fit the catalog, is [%[2]s.Unknown] with the\n"+
		"[%[1]s] as it came. Keep the [%[1]s]: its `text` is the English fallback to show when the\n"+
		"client has no translation.\n\n%[3]s", tt, catalogTextName, textKindNote))
	fmt.Fprintf(&b, "public sealed interface %s {\n", catalogTextName)
	b.WriteString("    /** The code, as on the wire. */\n    public val code: kotlin.String\n\n")
	b.WriteString("    /** The English template of the code; null for [Unknown]. */\n")
	b.WriteString("    public val englishTemplate: kotlin.String? get() = if (this is Unknown) null else englishTemplates[code]\n\n")
	for i, e := range g.m.Texts {
		blockDoc(&b, "    ", fmt.Sprintf("`%s`: %s%s", e.Code, e.En, textArgDoc(e)))
		names := cat.args[i]
		if len(e.Args) == 0 {
			fmt.Fprintf(&b, "    public data object %s : %s {\n", classes[i], catalogTextName)
		} else {
			var ps []string
			for j, a := range e.Args {
				typ, _ := kotlinTextArgs.arg(a.Kind, a.Key)
				ps = append(ps, "val "+names[j]+": "+typ)
			}
			fmt.Fprintf(&b, "    public data class %s(%s) : %s {\n", classes[i], strings.Join(ps, ", "), catalogTextName)
		}
		fmt.Fprintf(&b, "        override val code: kotlin.String get() = %s\n    }\n\n", kotlinQuote(e.Code))
	}
	fmt.Fprintf(&b, "    /** A code this version does not know, or one whose arguments do not fit the catalog: the [%s] as it came, whose `text` is the English fallback. */\n", tt)
	fmt.Fprintf(&b, "    public data class Unknown(val text: %s) : %s {\n", tt, catalogTextName)
	b.WriteString("        override val code: kotlin.String get() = text.code\n    }\n\n")

	b.WriteString("    public companion object {\n")
	b.WriteString("        /** The codes of the catalog. */\n")
	b.WriteString("        public val knownCodes: kotlin.collections.List<kotlin.String> = listOf(\n")
	for _, e := range g.m.Texts {
		fmt.Fprintf(&b, "            %s,\n", kotlinQuote(e.Code))
	}
	b.WriteString("        )\n\n")
	b.WriteString("        /** The English template of every code of the catalog; `{name}` stands for an argument. */\n")
	b.WriteString("        public val englishTemplates: kotlin.collections.Map<kotlin.String, kotlin.String> = mapOf(\n")
	for _, e := range g.m.Texts {
		fmt.Fprintf(&b, "            %s to %s,\n", kotlinQuote(e.Code), kotlinQuote(e.En))
	}
	b.WriteString("        )\n\n")
	blockDoc(&b, "        ", textArgumentsDoc)
	fmt.Fprintf(&b, "        public val arguments: kotlin.collections.Map<kotlin.String, kotlin.collections.List<%sArgument>> = mapOf(\n", catalogTextName)
	for _, e := range g.m.Texts {
		var as []string
		for _, a := range e.Args {
			as = append(as, fmt.Sprintf("%sArgument(%s, %sArgumentKind.%s)", catalogTextName, kotlinQuote(a.Key), catalogTextName, strings.ToUpper(string(a.Kind))))
		}
		if len(as) == 0 {
			fmt.Fprintf(&b, "            %s to listOf<%sArgument>(),\n", kotlinQuote(e.Code), catalogTextName)
			continue
		}
		fmt.Fprintf(&b, "            %s to listOf(%s),\n", kotlinQuote(e.Code), strings.Join(as, ", "))
	}
	b.WriteString("        )\n\n")
	fmt.Fprintf(&b, "        /** The case of [text], or [Unknown] with it. */\n")
	fmt.Fprintf(&b, "        public fun of(text: %s): %s = typed(text) ?: Unknown(text)\n\n", tt, catalogTextName)
	fmt.Fprintf(&b, "        private fun typed(t: %s): %s? {\n", tt, catalogTextName)
	if len(g.m.Texts) > 0 {
		b.WriteString("            when (t.code) {\n")
		for i, e := range g.m.Texts {
			if len(e.Args) == 0 {
				fmt.Fprintf(&b, "                %s -> return %s\n", kotlinQuote(e.Code), classes[i])
				continue
			}
			names := cat.args[i]
			fmt.Fprintf(&b, "                %s -> {\n", kotlinQuote(e.Code))
			var binds []string
			for j, a := range e.Args {
				_, read := kotlinTextArgs.arg(a.Kind, a.Key)
				v := "arg" + a.Name.Pascal()
				fmt.Fprintf(&b, "                    val %s = %s ?: return null\n", v, read)
				binds = append(binds, names[j]+" = "+v)
			}
			fmt.Fprintf(&b, "                    return %s(%s)\n                }\n", classes[i], strings.Join(binds, ", "))
		}
		b.WriteString("            }\n")
	}
	b.WriteString("            return null\n        }\n    }\n}\n\n")
	fmt.Fprintf(&b, "/** The text as a case of the catalog, or [%s.Unknown] with this text. */\n", catalogTextName)
	fmt.Fprintf(&b, "public fun %s.toCatalog(): %s = %s.of(this)\n", tt, catalogTextName, catalogTextName)
	return b.String(), nil
}

// --- TypeScript ---

// tsTextReserved are the members of a CatalogText case an argument must not
// take: `code` is the discriminant.
var tsTextReserved = map[string]bool{"code": true}

// tsTextArgs is how TypeScript types and reads an argument in a case; a
// nested text is converted when the case is built.
var tsTextArgs = textArgSpelling{
	types: [4]string{"string", "number", catalogTextName, "readonly " + catalogTextName + "[]"},
	call:  func(helper, key string) string { return helper + "(t, " + tsQuote(key) + ")" },
}

func (g *tsGen) textsFile() (*tsModule, error) {
	cat, err := newTextCatalog(g.m, "TypeScript", Name.Pascal, nil, tsMember, tsTextReserved)
	if err != nil {
		return nil, err
	}
	namesOf := cat.args
	f := newTSModule("texts")
	b := &f.body
	tt := g.ref(f, "Text")
	f.use("../convert", "Unknown")

	blockDoc(b, "", "The kind of an argument of a catalog text, as `texts.yaml` declares it.")
	kinds := make([]string, len(textArgKinds))
	for i, k := range textArgKinds {
		kinds[i] = tsQuote(string(k))
	}
	fmt.Fprintf(b, "export type %sArgumentKind = %s;\n\n", catalogTextName, strings.Join(kinds, " | "))
	b.WriteString("/** An argument of a catalog text: its name, as in the template's `{name}` and the wire's `args`, and its kind. */\n")
	fmt.Fprintf(b, "export interface %[1]sArgument {\n  readonly name: string;\n  readonly kind: %[1]sArgumentKind;\n}\n\n", catalogTextName)

	blockDoc(b, "", fmt.Sprintf("A text of the catalog (`texts.yaml`) with its arguments typed: what a client\n"+
		"translates, discriminated by `code`. Convert a received {@link %[1]s} with `catalogText`; a code\n"+
		"this version does not know, or one whose arguments do not fit the catalog, is the case whose\n"+
		"`code` is `Unknown`, with the {@link %[1]s} as it came. Keep the {@link %[1]s}: its `text` is the\n"+
		"English fallback to show when the client has no translation.\n\n%[2]s\n\n"+
		"An integer argument outside ±(2^53 − 1), which a `number` cannot hold, does not fit.",
		tt, strings.ReplaceAll(textKindNote, "CatalogText", catalogTextName)))
	fmt.Fprintf(b, "export type %s =\n", catalogTextName)
	for i, e := range g.m.Texts {
		blockDoc(b, "  ", fmt.Sprintf("`%s`: %s%s", e.Code, e.En, textArgDoc(e)))
		props := []string{"readonly code: " + tsQuote(e.Code)}
		for j, a := range e.Args {
			typ, _ := tsTextArgs.arg(a.Kind, a.Key)
			props = append(props, "readonly "+namesOf[i][j]+": "+typ)
		}
		fmt.Fprintf(b, "  | { %s }\n", strings.Join(props, "; "))
	}
	fmt.Fprintf(b, "  /** A code this version does not know, or one whose arguments do not fit the catalog: the {@link %s} as it came, whose `text` is the English fallback. */\n", tt)
	fmt.Fprintf(b, "  | { readonly code: typeof Unknown; readonly text: %s };\n\n", tt)

	b.WriteString("/** The codes of the catalog. */\n")
	b.WriteString("export const catalogTextCodes: readonly string[] = [\n")
	for _, e := range g.m.Texts {
		fmt.Fprintf(b, "  %s,\n", tsQuote(e.Code))
	}
	b.WriteString("];\n\n")
	b.WriteString("/** The English template of every code of the catalog; `{name}` stands for an argument. */\n")
	b.WriteString("export const catalogTextEnglishTemplates: ReadonlyMap<string, string> = new Map<string, string>([\n")
	for _, e := range g.m.Texts {
		fmt.Fprintf(b, "  [%s, %s],\n", tsQuote(e.Code), tsQuote(e.En))
	}
	b.WriteString("]);\n\n")
	blockDoc(b, "", textArgumentsDoc)
	fmt.Fprintf(b, "export const catalogTextArguments: ReadonlyMap<string, readonly %[1]sArgument[]> = new Map<string, readonly %[1]sArgument[]>([\n", catalogTextName)
	for _, e := range g.m.Texts {
		var as []string
		for _, a := range e.Args {
			as = append(as, fmt.Sprintf("{ name: %s, kind: %s }", tsQuote(a.Key), tsQuote(string(a.Kind))))
		}
		fmt.Fprintf(b, "  [%s, [%s]],\n", tsQuote(e.Code), strings.Join(as, ", "))
	}
	b.WriteString("]);\n\n")

	fmt.Fprintf(b, "/** The English template of a catalog text; undefined for an unknown one. */\n")
	fmt.Fprintf(b, "export function catalogTextEnglishTemplate(c: %s): string | undefined {\n", catalogTextName)
	b.WriteString("  return c.code === Unknown ? undefined : catalogTextEnglishTemplates.get(c.code);\n}\n\n")
	fmt.Fprintf(b, "/** The wire code of a catalog text (an unknown one's, as it came). */\n")
	fmt.Fprintf(b, "export function catalogTextCode(c: %s): string {\n", catalogTextName)
	b.WriteString("  return c.code === Unknown ? c.text.code : c.code;\n}\n\n")
	fmt.Fprintf(b, "/** The text as a case of the catalog, or the unknown case with this text. */\n")
	fmt.Fprintf(b, "export function catalogText(text: %s): %s {\n", tt, catalogTextName)
	b.WriteString("  return typed(text) ?? { code: Unknown, text };\n}\n\n")
	fmt.Fprintf(b, "function typed(t: %s): %s | undefined {\n", tt, catalogTextName)
	if len(g.m.Texts) > 0 {
		b.WriteString("  switch (t.code) {\n")
		for i, e := range g.m.Texts {
			if len(e.Args) == 0 {
				fmt.Fprintf(b, "    case %s:\n      return { code: %s };\n", tsQuote(e.Code), tsQuote(e.Code))
				continue
			}
			fmt.Fprintf(b, "    case %s: {\n", tsQuote(e.Code))
			var binds, checks []string
			for j, a := range e.Args {
				_, read := tsTextArgs.arg(a.Kind, a.Key)
				f.use("../text", textArgHelpers[classOf(a.Kind)])
				v := fmt.Sprintf("a%d", j)
				fmt.Fprintf(b, "      const %s = %s;\n", v, read)
				checks = append(checks, v+" === undefined")
				switch a.Kind {
				case TextArgText:
					binds = append(binds, fmt.Sprintf("%s: catalogText(%s)", namesOf[i][j], v))
				case TextArgTextList:
					binds = append(binds, fmt.Sprintf("%s: %s.map(catalogText)", namesOf[i][j], v))
				default:
					binds = append(binds, namesOf[i][j]+": "+v)
				}
			}
			fmt.Fprintf(b, "      if (%s) return undefined;\n", strings.Join(checks, " || "))
			fmt.Fprintf(b, "      return { code: %s, %s };\n    }\n", tsQuote(e.Code), strings.Join(binds, ", "))
		}
		b.WriteString("    default:\n      return undefined;\n  }\n")
	} else {
		b.WriteString("  void t;\n  return undefined;\n")
	}
	b.WriteString("}\n")
	return f, nil
}

// --- Docs ---

// textsPage is docs/texts.md.
func (g *docsGen) textsPage() string {
	var b strings.Builder
	b.WriteString(docsHeader)
	fmt.Fprintf(&b, "# Texts\n\nEvery text the engine sends for a person is a [`Text`](defs/Text.md): a code of this catalog, its arguments by name, and `text`, the English rendering. A client translates the code with its own catalog, keyed by the code, and shows `text` for a code it does not know. The catalog's source is [`texts.yaml`](%s); `go run ./cmd/koegen` generates from it this page, the Go constructors (`%s`) and `%s` in Swift, Kotlin and TypeScript.\n\n",
		relLink(docsDir, schemaFolder+"/"+textsFile), textsGoDir, catalogTextName)
	b.WriteString("## Arguments\n\nArguments travel by name, so a translation may put them in any order. The engine writes the English fallback the same way whatever its language, locale or time zone.\n\n")
	b.WriteString("| Kind | On the wire | In the English fallback |\n|---|---|---|\n")
	for _, f := range textFallbackDoc {
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", f.kind, f.wire, cell(f.fallback))
	}
	b.WriteString("\n## Codes\n\n")
	if len(g.m.Texts) == 0 {
		b.WriteString("The catalog is empty.\n")
		return b.String()
	}
	b.WriteString("| Code | Arguments | English | Where |\n|---|---|---|---|\n")
	for _, e := range g.m.Texts {
		var args, where []string
		for _, a := range e.Args {
			args = append(args, fmt.Sprintf("`%s`: %s", a.Key, a.Kind))
		}
		for _, w := range e.Where {
			where = append(where, g.whereLink(w))
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", e.Code, orDash(strings.Join(args, ", ")),
			cell(e.En), orDash(strings.Join(where, ", ")))
	}
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// whereLink links a `where` item to the page of its def, message or method.
func (g *docsGen) whereLink(w string) string {
	owner := w[:strings.LastIndex(w, ".")]
	for _, meth := range g.m.Methods {
		if owner == meth.Method+".params" || owner == meth.Method+".result" {
			return fmt.Sprintf("[`%s`](rpc/%s.md)", w, meth.Method)
		}
	}
	for _, msg := range g.m.Messages {
		if owner == msg.Type {
			return fmt.Sprintf("[`%s`](messages/%s.md)", w, msg.Type)
		}
	}
	for _, d := range g.m.Defs {
		if owner == strings.TrimSuffix(d.File[strings.LastIndex(d.File, "/")+1:], ".json") {
			return fmt.Sprintf("[`%s`](defs/%s.md)", w, d.Name.Pascal())
		}
	}
	return "`" + w + "`"
}
