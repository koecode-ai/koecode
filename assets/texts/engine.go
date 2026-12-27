// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

// The engine area: the texts the engine sends for a person (a `Text`: a code with arguments and an English
// fallback). The engine's own catalog, protocol/schema/koewire/texts.yaml, is the single source of the codes,
// their arguments and their English, and the catalog never copies it: the generator reads texts.yaml each
// time it runs. The catalog holds only the translations, one file per language other than English
// (source/engine.<lang>.arb), keyed by the code itself. Every code has its text in every translation, with
// exactly the code's arguments.
//
// The apps get one engine table per language, keyed engine_text_<code> and with the template as the
// engine writes it ({name} for an argument, filled by name) or, on Android, with %<n>$s for the n-th
// argument of the code.

const (
	// EngineSchema is the engine's catalog of texts, relative to the root of the repository.
	EngineSchema = "protocol/schema/koewire/texts.yaml"
	// EngineArea is the area of the engine's translations: source/engine.<lang>.arb, with no English file.
	EngineArea = "engine"
	// EngineKeyPrefix is the prefix of a code's key in the generated tables. No interface key may start
	// with it.
	EngineKeyPrefix = "engine_text_"
)

// EngineArg is an argument of an engine code: its name and its kind (string, int, duration_ms, time_ms,
// text, text_list), in the order texts.yaml declares them.
type EngineArg struct {
	Name, Kind string
}

// EngineCode is a code of texts.yaml with its English template and its arguments.
type EngineCode struct {
	Code string
	En   string
	Args []EngineArg
}

// Arg finds an argument by name, with its 1-based position.
func (c EngineCode) Arg(name string) (EngineArg, int, bool) {
	for i, a := range c.Args {
		if a.Name == name {
			return a, i + 1, true
		}
	}
	return EngineArg{}, 0, false
}

// EngineText is a code's translations as the catalog holds them.
type EngineText struct {
	Code string
	// Text is the template in each language other than English, and Nodes the same parsed.
	Text  map[string]string
	Nodes map[string][]Node
}

// EngineFileName is the source file of the engine's translation into a language.
func EngineFileName(lang string) string { return FileName(EngineArea, lang) }

var (
	yamlCodeRe  = regexp.MustCompile(`^([a-z][a-z0-9_]*):$`)
	yamlEnRe    = regexp.MustCompile(`^  en: "((?:[^"\\]|\\.)*)"$`)
	yamlArgsRe  = regexp.MustCompile(`^  args: \{ ?(.*?) ?\}$`)
	yamlArgRe   = regexp.MustCompile(`^([a-z][a-z0-9_]*): ([a-z_]+)$`)
	yamlWhereRe = regexp.MustCompile(`^  where: \[[^\]]*\]$`)
)

// engineKinds are the kinds of argument texts.yaml declares.
var engineKinds = []string{"string", "int", "duration_ms", "time_ms", "text", "text_list"}

// LoadEngineCodes reads the codes of texts.yaml, in code order. It reads the form koegen's catalog is
// written in (a code per top-level key, with en, args and where on one line each, and comments) and fails,
// naming the line, on any other: koegen is the one that checks texts.yaml, and a form this reader does not
// know must not pass in silence.
func LoadEngineCodes(path string) ([]EngineCode, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("texts: reading the engine's codes: %w", err)
	}
	return ParseEngineCodes(path, data)
}

// ParseEngineCodes reads the codes of a texts.yaml held in memory; name is for the errors.
func ParseEngineCodes(name string, data []byte) ([]EngineCode, error) {
	var codes []EngineCode
	seen := map[string]bool{}
	var cur *EngineCode
	fail := func(line int, format string, args ...any) error {
		return fmt.Errorf("texts: %s:%d: %s", name, line, fmt.Sprintf(format, args...))
	}
	finish := func(line int) error {
		if cur == nil {
			return nil
		}
		if cur.En == "" {
			return fail(line, "the code %s has no en", cur.Code)
		}
		codes = append(codes, *cur)
		cur = nil
		return nil
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimRight(sc.Text(), " \t\r")
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case yamlCodeRe.MatchString(line):
			if err := finish(n); err != nil {
				return nil, err
			}
			code := yamlCodeRe.FindStringSubmatch(line)[1]
			if seen[code] {
				return nil, fail(n, "the code %s is written twice", code)
			}
			seen[code] = true
			cur = &EngineCode{Code: code}
		case cur == nil:
			return nil, fail(n, "a line outside a code: %q", line)
		case yamlEnRe.MatchString(line):
			if cur.En != "" {
				return nil, fail(n, "the code %s has two en", cur.Code)
			}
			en, err := unquoteYAML(yamlEnRe.FindStringSubmatch(line)[1])
			if err != nil {
				return nil, fail(n, "%v", err)
			}
			if en == "" {
				return nil, fail(n, "the code %s has an empty en", cur.Code)
			}
			cur.En = en
		case yamlArgsRe.MatchString(line):
			if cur.Args != nil {
				return nil, fail(n, "the code %s has two args", cur.Code)
			}
			cur.Args = []EngineArg{}
			for _, part := range strings.Split(yamlArgsRe.FindStringSubmatch(line)[1], ",") {
				m := yamlArgRe.FindStringSubmatch(strings.TrimSpace(part))
				if m == nil {
					return nil, fail(n, "the code %s: an argument is written <name>: <kind>, not %q", cur.Code, part)
				}
				if _, _, dup := cur.Arg(m[1]); dup {
					return nil, fail(n, "the code %s declares %s twice", cur.Code, m[1])
				}
				if !contains(engineKinds, m[2]) {
					return nil, fail(n, "the code %s: unknown kind %q", cur.Code, m[2])
				}
				cur.Args = append(cur.Args, EngineArg{Name: m[1], Kind: m[2]})
			}
		case yamlWhereRe.MatchString(line):
			// Where the code travels: koegen's business, not the translations'.
		default:
			return nil, fail(n, "a form this reader does not know (it reads code:, en: \"…\", args: { … } and where: [ … ], one per line): %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("texts: %s: %w", name, err)
	}
	if err := finish(n); err != nil {
		return nil, err
	}
	if len(codes) == 0 {
		return nil, fmt.Errorf("texts: %s has no codes", name)
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i].Code < codes[j].Code })
	return codes, nil
}

// unquoteYAML reads the inside of a YAML double-quoted scalar: only \" and \\ are escapes, as texts.yaml
// writes nothing else.
func unquoteYAML(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 == len(s) || (s[i+1] != '"' && s[i+1] != '\\') {
			return "", fmt.Errorf("an escape this reader does not know in %q: only \\\" and \\\\", s)
		}
		i++
		b.WriteByte(s[i])
	}
	return b.String(), nil
}

// engineTemplateSegments splits a template of texts.yaml into literal runs and {name} arguments, which
// is all it has (koegen checks it has no literal braces).
func engineTemplateSegments(tmpl string) []Segment {
	var segs []Segment
	for len(tmpl) > 0 {
		i := strings.IndexByte(tmpl, '{')
		j := strings.IndexByte(tmpl, '}')
		if i < 0 || j < i {
			segs = append(segs, Segment{Text: tmpl})
			break
		}
		if i > 0 {
			segs = append(segs, Segment{Text: tmpl[:i]})
		}
		segs = append(segs, Segment{Arg: tmpl[i+1 : j]})
		tmpl = tmpl[j+1:]
	}
	return segs
}

// CheckEngine checks the engine's translations against the codes of texts.yaml (the engine rule) and
// keeps the codes in the catalog for the engine tables. Every language of the catalog other than English
// has its engine file; it has exactly one text per code, and each text uses every argument of its code
// and no other.
func (c *Catalog) CheckEngine(codes []EngineCode) Problems {
	c.EngineCodes = codes
	var probs Problems
	add := func(file, key, format string, args ...any) {
		probs = append(probs, Problem{File: file, Key: key, Msg: fmt.Sprintf(format, args...)})
	}
	byCode := map[string]EngineCode{}
	for _, code := range codes {
		byCode[code.Code] = code
	}
	for _, lang := range c.Languages[1:] {
		file := EngineFileName(lang)
		if !c.engineLangs[lang] {
			add(file, "", "missing: every language of the catalog has the engine's texts (English is %s's)", EngineSchema)
			continue
		}
		for _, code := range codes {
			if _, ok := c.Engine[code.Code].textIn(lang); !ok {
				add(file, code.Code, "missing: every code of %s has its text in every language", EngineSchema)
			}
		}
	}
	for _, et := range sortedEngine(c.Engine) {
		code, ok := byCode[et.Code]
		for _, lang := range sortedKeys(et.Text) {
			file := EngineFileName(lang)
			if !ok {
				add(file, et.Code, "not a code of %s: the engine's texts are its codes, and no more", EngineSchema)
				continue
			}
			nodes := et.Nodes[lang]
			if nodes == nil {
				continue // the parse already failed: a problem of Load
			}
			used := map[string]bool{}
			argUses(nodes, func(name string) { used[name] = true }, func(name string) { used[name] = true })
			for _, name := range sortedKeys(used) {
				if _, _, ok := code.Arg(name); !ok {
					add(file, et.Code, "{%s} is not an argument of the code in %s", name, EngineSchema)
				}
			}
			for _, a := range code.Args {
				if !used[a.Name] {
					add(file, et.Code, "the text does not use the argument {%s} of the code in %s", a.Name, EngineSchema)
				}
			}
		}
	}
	return probs
}

func (et *EngineText) textIn(lang string) (string, bool) {
	if et == nil {
		return "", false
	}
	t, ok := et.Text[lang]
	return t, ok
}

func sortedEngine(m map[string]*EngineText) []*EngineText {
	out := make([]*EngineText, 0, len(m))
	for _, k := range sortedKeys(m) {
		out = append(out, m[k])
	}
	return out
}

// readEngineFile adds an engine file's texts to the catalog. Its keys are codes (snake_case, sorted) and
// its texts have only literal text and {name} arguments: the apps fill them by name, as the engine does.
func readEngineFile(cat *Catalog, f *arbFile) Problems {
	var probs Problems
	add := func(key, format string, args ...any) {
		probs = append(probs, Problem{File: f.name, Key: key, Msg: fmt.Sprintf(format, args...)})
	}
	if f.lang == Template {
		add("", "the engine's English is %s's: the catalog holds only its translations, never a copy of it", EngineSchema)
		return probs
	}
	for _, key := range sortedKeys(f.meta) {
		add(key, "an engine text has no metadata: its arguments are the code's, in %s", EngineSchema)
	}
	cat.engineLangs[f.lang] = true
	for _, code := range f.order {
		et := cat.Engine[code]
		if et == nil {
			et = &EngineText{Code: code, Text: map[string]string{}, Nodes: map[string][]Node{}}
			cat.Engine[code] = et
		}
		text := f.texts[code]
		et.Text[f.lang] = text
		nodes, err := ParseMessage(text)
		if err != nil {
			add(code, "invalid message: %v", err)
			continue
		}
		plain := true
		for _, n := range nodes {
			if n.Kind != TextNode && n.Kind != ArgNode {
				plain = false
			}
		}
		if !plain {
			add(code, "an engine text has only literal text and {name} arguments: no plurals")
			continue
		}
		if strings.ContainsAny(Literal(nodes), "{}") {
			add(code, "an engine text has no literal braces: the apps read every brace as an argument")
			continue
		}
		et.Nodes[f.lang] = nodes
	}
	return probs
}

// Literal is the literal text of plain nodes (text and arguments), with the arguments left out.
func Literal(nodes []Node) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Kind == TextNode {
			b.WriteString(n.Text)
		}
	}
	return b.String()
}

// engineSegments are a code's template in a language: texts.yaml's for English, the catalog's for the
// rest.
func (c *Catalog) engineSegments(code EngineCode, lang string) []Segment {
	if lang == Template {
		return engineTemplateSegments(code.En)
	}
	var segs []Segment
	for _, n := range c.Engine[code.Code].Nodes[lang] {
		if n.Kind == ArgNode {
			segs = append(segs, Segment{Arg: n.Name})
		} else {
			segs = append(segs, Segment{Text: n.Text})
		}
	}
	return segs
}

// braceTemplate writes segments the way the engine does: {name} for an argument.
func braceTemplate(segs []Segment) string {
	var b strings.Builder
	for _, s := range segs {
		if s.Arg != "" {
			b.WriteString("{" + s.Arg + "}")
		} else {
			b.WriteString(s.Text)
		}
	}
	return b.String()
}

// GenerateEngine writes a target's engine table: one per language, every code of texts.yaml keyed
// engine_text_<code>.
//
//   - apple: <lang>.lproj/EngineTexts.strings, with {name} for an argument;
//   - android: values/engine_texts.xml and values-<lang>/engine_texts.xml, with %<n>$s for the n-th
//     argument of the code (the app formats every argument into a string first);
//   - desktop: <lang>.json, an object sorted by key, with {name} for an argument.
//
// It refuses a catalog with problems, and one whose engine rule has not run (CheckEngine).
func GenerateEngine(cat *Catalog, probs Problems, target string) (Output, error) {
	if len(probs) > 0 {
		return nil, probs
	}
	if _, ok := LookupTarget(target); !ok {
		return nil, fmt.Errorf("texts: unknown target %q", target)
	}
	if cat.EngineCodes == nil {
		return nil, fmt.Errorf("texts: the engine table needs the codes of %s", EngineSchema)
	}
	out := Output{}
	for _, lang := range cat.Languages {
		var b bytes.Buffer
		switch target {
		case "apple":
			b.WriteString("/* " + generatedNote + " The English is " + EngineSchema + "'s. */\n\n")
			for _, code := range cat.EngineCodes {
				fmt.Fprintf(&b, "%s = %s;\n", quoteStrings(EngineKeyPrefix+code.Code), quoteStrings(braceTemplate(cat.engineSegments(code, lang))))
			}
			out[lang+".lproj/EngineTexts.strings"] = b.Bytes()
		case "android":
			b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
			b.WriteString("<!-- " + generatedNote + " The English is " + EngineSchema + "'s. -->\n<resources>\n")
			for _, code := range cat.EngineCodes {
				segs := cat.engineSegments(code, lang)
				attr := ""
				if len(code.Args) == 0 && hasPercent(segs) {
					attr = ` formatted="false"`
				}
				fmt.Fprintf(&b, "    <string name=\"%s\"%s>%s</string>\n", EngineKeyPrefix+code.Code, attr, androidEngineFormat(code, segs))
			}
			b.WriteString("</resources>\n")
			out[AndroidDir(lang)+"/engine_texts.xml"] = b.Bytes()
		default:
			b.WriteString("{\n")
			for i, code := range cat.EngineCodes {
				fmt.Fprintf(&b, "  %s: %s", jsonString(EngineKeyPrefix+code.Code), jsonString(braceTemplate(cat.engineSegments(code, lang))))
				if i < len(cat.EngineCodes)-1 {
					b.WriteString(",")
				}
				b.WriteString("\n")
			}
			b.WriteString("}\n")
			out[lang+".json"] = b.Bytes()
		}
	}
	return out, nil
}

func androidEngineFormat(code EngineCode, segs []Segment) string {
	formatted := len(code.Args) > 0
	var b strings.Builder
	for i, s := range segs {
		if s.Arg != "" {
			_, pos, _ := code.Arg(s.Arg)
			fmt.Fprintf(&b, "%%%d$s", pos)
			continue
		}
		b.WriteString(androidEscape(s.Text, i == 0, i == len(segs)-1, formatted))
	}
	return b.String()
}
