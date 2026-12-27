// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// textsFile is the text catalog, in the schema folder: every text the engine
// sends for a person, as a code with typed arguments and an English template
// (../protocol/schema/koewire/README.md §Texts).
const textsFile = "texts.yaml"

// TextArgKind is the kind of a text argument.
type TextArgKind string

// The six kinds of a text argument.
const (
	TextArgString     TextArgKind = "string"      // shown as it is
	TextArgInt        TextArgKind = "int"         // an integer
	TextArgDurationMS TextArgKind = "duration_ms" // a duration in ms, formatted by the client
	TextArgTimeMS     TextArgKind = "time_ms"     // a unix-ms time, formatted by the client
	TextArgText       TextArgKind = "text"        // a nested Text
	TextArgTextList   TextArgKind = "text_list"   // a list of Text, joined by the client
)

// textArgKinds are the kinds, in documentation order.
var textArgKinds = []TextArgKind{TextArgString, TextArgInt, TextArgDurationMS, TextArgTimeMS, TextArgText, TextArgTextList}

// TextEntry is one code of the text catalog.
type TextEntry struct {
	Code string // snake_case, the wire value of Text.code
	Name Name
	// En is the English template as written; Template is En split into
	// literal text and {argument} placeholders.
	En       string
	Template []TemplatePart
	Args     []*TextArg // in declaration order
	// Where lists the schema fields of type Text that may carry the code, as
	// written: <Def>.<field>, <message.type>.<field> or
	// <method>.params.<field> / <method>.result.<field>. A code used only as
	// another text's argument has none.
	Where []string
}

// TextArg is one argument of a text.
type TextArg struct {
	Key  string // as written in the catalog and on the wire
	Name Name
	Kind TextArgKind
}

// TemplatePart is a piece of an English template: literal text, or the
// placeholder of an argument when Arg is set.
type TemplatePart struct {
	Lit string
	Arg string
}

var (
	// snakeRE is the rule for codes and argument names: lower-case words
	// joined by single underscores.
	snakeRE = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	// textEntryKeys are the keys of a catalog entry.
	textEntryKeys = []string{"en", "args", "where"}
)

// loadTexts reads texts.yaml into the model. Call it after the schema files
// are read, so that `where` can be checked against their fields.
func (l *loader) loadTexts() {
	file := filepath.Join(l.dir, textsFile)
	b, err := os.ReadFile(file)
	if err != nil {
		l.errorf(file, "", "%v", err)
		return
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		l.errorf(file, "", "not valid YAML: %v", err)
		return
	}
	if len(doc.Content) == 0 {
		return // only comments: an empty catalog
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		l.errorf(file, "", "the catalog is a map of code → entry")
		return
	}
	fields := l.textFields()
	seen := map[string]bool{}
	pascal := map[string]string{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		code := k.Value
		switch {
		case k.Kind != yaml.ScalarNode || !snakeRE.MatchString(code):
			l.errorf(file, code, "code %q must be snake_case (%s)", code, snakeRE)
			l.textEntry(file, code, v, fields) // its other problems too
			continue
		case seen[code]:
			l.errorf(file, code, "code %q is defined twice", code)
			continue
		}
		seen[code] = true
		name := splitWords(code)
		if other, dup := pascal[name.Pascal()]; dup {
			l.errorf(file, code, "code %q collides with code %q once cased (%s)", code, other, name.Pascal())
		}
		pascal[name.Pascal()] = code
		if e := l.textEntry(file, code, v, fields); e != nil {
			e.Name = name
			l.model.Texts = append(l.model.Texts, e)
		}
	}
	sort.Slice(l.model.Texts, func(i, j int) bool { return l.model.Texts[i].Code < l.model.Texts[j].Code })
}

// textEntry reads and checks one entry of the catalog.
func (l *loader) textEntry(file, code string, n *yaml.Node, fields map[string]*Type) *TextEntry {
	if n.Kind != yaml.MappingNode {
		l.errorf(file, code, "an entry is a map with en, args and where")
		return nil
	}
	e := &TextEntry{Code: code}
	var en *yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch k.Value {
		case "en":
			en = v
		case "args":
			e.Args = l.textArgs(file, code, v)
		case "where":
			e.Where = l.textWhere(file, code, v, fields)
		default:
			l.errorf(file, joinPath(code, k.Value), "unknown key: an entry has %s", strings.Join(textEntryKeys, ", "))
		}
	}
	if en == nil || en.Kind != yaml.ScalarNode || en.Tag != "!!str" || en.Value == "" {
		l.errorf(file, joinPath(code, "en"), "missing: the English template is a non-empty string")
		return e
	}
	e.En = en.Value
	e.Template = l.textTemplate(file, code, e.En, e.Args)
	return e
}

// textArgs reads the args of an entry: a map of name → kind, in order.
func (l *loader) textArgs(file, code string, n *yaml.Node) []*TextArg {
	path := joinPath(code, "args")
	if n.Kind != yaml.MappingNode {
		l.errorf(file, path, "args is a map of argument name → kind (%s)", kindList())
		return nil
	}
	var args []*TextArg
	seen := map[string]string{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		key := k.Value
		apath := joinPath(path, key)
		if k.Kind != yaml.ScalarNode || !snakeRE.MatchString(key) {
			l.errorf(file, apath, "argument name %q must be snake_case (%s)", key, snakeRE)
			continue
		}
		name := splitWords(key)
		if other, dup := seen[name.Pascal()]; dup {
			if other == key {
				l.errorf(file, apath, "argument %q is declared twice", key)
			} else {
				l.errorf(file, apath, "argument %q collides with argument %q once cased (%s)", key, other, name.Pascal())
			}
			continue
		}
		seen[name.Pascal()] = key
		kind := TextArgKind(v.Value)
		if v.Kind != yaml.ScalarNode || !isTextArgKind(kind) {
			l.errorf(file, apath, "argument %q has kind %q, which is not one of %s", key, v.Value, kindList())
			continue
		}
		args = append(args, &TextArg{Key: key, Name: name, Kind: kind})
	}
	return args
}

func isTextArgKind(k TextArgKind) bool {
	for _, x := range textArgKinds {
		if x == k {
			return true
		}
	}
	return false
}

func kindList() string {
	s := make([]string, len(textArgKinds))
	for i, k := range textArgKinds {
		s[i] = string(k)
	}
	return strings.Join(s, ", ")
}

// textTemplate splits an English template into literals and placeholders,
// and checks that it names exactly the declared arguments. A brace that
// does not open or close a {name} placeholder is an error: templates have no
// literal braces.
func (l *loader) textTemplate(file, code, en string, args []*TextArg) []TemplatePart {
	path := joinPath(code, "en")
	declared := map[string]bool{}
	for _, a := range args {
		declared[a.Key] = true
	}
	used := map[string]bool{}
	var parts []TemplatePart
	var lit strings.Builder
	bad := false
	for rest := en; rest != ""; {
		i := strings.IndexAny(rest, "{}")
		if i < 0 {
			lit.WriteString(rest)
			break
		}
		lit.WriteString(rest[:i])
		if rest[i] == '}' {
			l.errorf(file, path, "a %q closes no placeholder; a placeholder is {argument_name}", "}")
			bad = true
			rest = rest[i+1:]
			continue
		}
		end := strings.IndexAny(rest[i+1:], "{}")
		if end < 0 || rest[i+1+end] != '}' {
			l.errorf(file, path, "a %q opens a placeholder that is not closed; a placeholder is {argument_name}", "{")
			bad = true
			rest = rest[i+1:]
			continue
		}
		arg := rest[i+1 : i+1+end]
		rest = rest[i+1+end+1:]
		if !snakeRE.MatchString(arg) {
			l.errorf(file, path, "placeholder {%s} is not a snake_case argument name", arg)
			bad = true
			continue
		}
		if !declared[arg] {
			l.errorf(file, path, "placeholder {%s} names argument %q, which args does not declare", arg, arg)
			bad = true
		}
		used[arg] = true
		if lit.Len() > 0 {
			parts = append(parts, TemplatePart{Lit: lit.String()})
			lit.Reset()
		}
		parts = append(parts, TemplatePart{Arg: arg})
	}
	if lit.Len() > 0 {
		parts = append(parts, TemplatePart{Lit: lit.String()})
	}
	for _, a := range args {
		if !used[a.Key] {
			l.errorf(file, joinPath(joinPath(code, "args"), a.Key), "argument %q is declared but the template does not use it as {%s}", a.Key, a.Key)
			bad = true
		}
	}
	if bad {
		return nil
	}
	return parts
}

// textWhere reads the where list of an entry: each item names a schema field
// of type Text.
func (l *loader) textWhere(file, code string, n *yaml.Node, fields map[string]*Type) []string {
	path := joinPath(code, "where")
	if n.Kind != yaml.SequenceNode {
		l.errorf(file, path, "where is a list of Text fields (<Def>.<field>, <message.type>.<field>, <method>.params.<field>, <method>.result.<field>)")
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for i, v := range n.Content {
		ipath := fmt.Sprintf("%s[%d]", path, i)
		f := v.Value
		t, ok := fields[f]
		switch {
		case v.Kind != yaml.ScalarNode || f == "":
			l.errorf(file, ipath, "must be the name of a Text field")
		case seen[f]:
			l.errorf(file, ipath, "field %s is listed twice", f)
		case !ok:
			l.errorf(file, ipath, "field %s does not exist in the KoeWire schema", f)
		case t.Kind != KStruct || t.Ref != "Text":
			l.errorf(file, ipath, "field %s is not of type Text", f)
		default:
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// textFields indexes every field of the schema by the name a `where` uses:
// <Def>.<field>, <message.type>.<field>, <method>.params.<field> and
// <method>.result.<field>.
func (l *loader) textFields() map[string]*Type {
	fields := map[string]*Type{}
	add := func(owner string, fs []*Field) {
		for _, f := range fs {
			fields[owner+"."+f.Key] = f.Type
		}
	}
	for _, d := range l.model.Defs {
		add(strings.TrimSuffix(path.Base(d.File), ".json"), d.Fields)
	}
	for _, m := range l.model.Messages {
		add(m.Type, m.Fields)
	}
	for _, m := range l.model.Methods {
		if m.Params != nil {
			add(m.Method+".params", m.Params.Fields)
		}
		if m.Result != nil {
			add(m.Method+".result", m.Result.Fields)
		}
	}
	return fields
}
