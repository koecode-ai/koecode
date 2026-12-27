// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package protogen turns the definitions of a JSON schema into Go types:
// structs, string enums, tagged unions and raw unions, with what they
// reach, formatted with gofmt. It is the shared core of the generators of
// the agents' protocols (Codex's app-server, ACP); each one reads its
// schema's own shape, asks for its roots (Need) and writes its header and
// method constants (Source).
package protogen

import (
	"bytes"
	"fmt"
	"go/format"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Node is a JSON schema (sub)document.
type Node = map[string]any

// Generator turns a schema's definitions into Go declarations.
type Generator struct {
	defs map[string]Node
	// marker in a description marks what is not stable ("EXPERIMENTAL"):
	// it is left out; empty marks nothing.
	marker string
	// decls are the generated declarations by type name.
	decls map[string]string
	// pending are the definitions still to generate.
	pending []string
	// unions are the types whose zero value is omitted with omitzero
	// (they are structs).
	unions map[string]bool
	// skipped are the marked definitions a stable type reached and left
	// out, for the file's header.
	skipped map[string]bool
}

// New is a generator of the definitions defs (by name, as $ref names
// them); a definition, field or variant whose description contains
// marker is left out.
func New(defs map[string]Node, marker string) *Generator {
	return &Generator{defs: defs, marker: marker, decls: map[string]string{}, unions: map[string]bool{}, skipped: map[string]bool{}}
}

// Def is the definition name, nil when there is none.
func (g *Generator) Def(name string) Node { return g.defs[name] }

// Marked reports whether s's description carries the marker.
func (g *Generator) Marked(s Node) bool {
	return g.marker != "" && strings.Contains(Desc(s), g.marker)
}

// Source is the Go file: head (licence, package, import of encoding/json
// and the caller's constants), the marked definitions that were left out,
// and the declarations of everything asked for with Need and what it
// reaches, in name order, formatted.
func (g *Generator) Source(head string) ([]byte, error) {
	for len(g.pending) > 0 {
		name := g.pending[0]
		g.pending = g.pending[1:]
		if _, done := g.decls[name]; done {
			continue
		}
		g.decls[name] = "" // reserved: recursive types refer to it
		code, err := g.named(name, g.defs[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		g.decls[name] = code
	}
	var b bytes.Buffer
	b.WriteString(head)
	if len(g.skipped) > 0 {
		b.WriteString("\n// Left out as " + g.marker + " (fields and variants that reach them too):\n")
		for _, n := range SortedKeys(g.skipped) {
			b.WriteString("//   - " + n + "\n")
		}
	}
	for _, name := range SortedKeys(g.decls) {
		b.WriteString("\n")
		b.WriteString(g.decls[name])
	}
	out, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gofmt: %w\n%s", err, b.Bytes())
	}
	return out, nil
}

// Need asks for the definition name to be generated, with what it
// reaches.
func (g *Generator) Need(name string) {
	if _, ok := g.decls[name]; ok {
		return
	}
	if slices.Contains(g.pending, name) {
		return
	}
	g.pending = append(g.pending, name)
}

// stable reports whether the definition name exists and is not marked,
// recording a marked one as left out.
func (g *Generator) stable(name string) bool {
	d, ok := g.defs[name]
	if !ok {
		return false
	}
	if g.Marked(d) {
		g.skipped[name] = true
		return false
	}
	return true
}

// named is the declaration of the definition name.
func (g *Generator) named(name string, s Node) (string, error) {
	if s == nil {
		return "", fmt.Errorf("undefined")
	}
	s, _ = nonNull(s)
	doc := comment(Desc(s))
	if r := RefName(s); r != "" {
		if !g.stable(r) {
			return doc + fmt.Sprintf("type %s = json.RawMessage\n", name), nil
		}
		g.Need(r)
		return doc + fmt.Sprintf("type %s = %s\n", name, r), nil
	}
	if len(Branches(s)) > 0 {
		return g.union(name, s)
	}
	if enum, ok := s["enum"].([]any); ok {
		return g.enum(name, s, enum), nil
	}
	if props, _ := s["properties"].(Node); props != nil {
		return g.structDecl(name, s, nil)
	}
	t, err := g.goType(name+"Value", s)
	if err != nil {
		return "", err
	}
	return doc + fmt.Sprintf("type %s %s\n", name, t), nil
}

// enum is a string type with a constant per value.
func (g *Generator) enum(name string, s Node, values []any) string {
	var b strings.Builder
	b.WriteString(comment(Desc(s)))
	fmt.Fprintf(&b, "type %s string\n\nconst (\n", name)
	seen := map[string]bool{}
	for _, v := range values {
		str, ok := v.(string)
		if !ok {
			continue
		}
		cname := name + pascal(str)
		for i := 2; seen[cname]; i++ {
			cname = fmt.Sprintf("%s%s%d", name, pascal(str), i)
		}
		seen[cname] = true
		fmt.Fprintf(&b, "\t%s %s = %q\n", cname, name, str)
	}
	b.WriteString(")\n")
	return b.String()
}

// structDecl is a struct with a field per property of s, and the
// properties of extra (alternatives nested in a union's variant) as
// optional fields.
func (g *Generator) structDecl(name string, s Node, extra []Node) (string, error) {
	props := map[string]Node{}
	required := map[string]bool{}
	if p, _ := s["properties"].(Node); p != nil {
		for k, v := range p {
			props[k] = asNode(v)
		}
	}
	for _, r := range asList(s["required"]) {
		required[r.(string)] = true
	}
	for _, e := range extra {
		if p, _ := e["properties"].(Node); p != nil {
			for k, v := range p {
				if _, ok := props[k]; !ok {
					props[k] = asNode(v)
				}
			}
		}
	}
	var b strings.Builder
	b.WriteString(comment(Desc(s)))
	fmt.Fprintf(&b, "type %s struct {\n", name)
	for _, key := range SortedKeys(props) {
		p := props[key]
		if g.Marked(p) {
			continue
		}
		inner, nullable := nonNull(p)
		if r := RefName(inner); r != "" && !g.stable(r) {
			continue
		}
		field := GoName(key)
		t, err := g.goType(name+field, inner)
		if err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}
		optional := !required[key] || nullable
		tag := key
		switch {
		case !optional:
		case strings.HasPrefix(t, "[]") || strings.HasPrefix(t, "map[") || t == "json.RawMessage" || t == "any":
			tag += ",omitempty"
		case g.unions[t] || g.isUnion(t):
			tag += ",omitzero"
		default:
			t = "*" + t
			tag += ",omitempty"
		}
		b.WriteString(indent(comment(Desc(p))))
		fmt.Fprintf(&b, "\t%s %s `json:%q`\n", field, t, tag)
	}
	b.WriteString("}\n")
	return b.String(), nil
}

// isUnion reports whether the definition name is generated as a union
// struct (so before it is generated).
func (g *Generator) isUnion(name string) bool {
	d, ok := g.defs[name]
	if !ok {
		return false
	}
	d, _ = nonNull(d)
	if len(Branches(d)) == 0 {
		return false
	}
	_, enumOnly := g.enumBranches(d)
	return !enumOnly
}

// goType is the Go type of the schema s; a type it needs a name for (an
// inline object, enum or union) is declared as ctx.
func (g *Generator) goType(ctx string, s Node) (string, error) {
	s, _ = nonNull(s)
	if r := RefName(s); r != "" {
		if !g.stable(r) {
			return "json.RawMessage", nil
		}
		g.Need(r)
		return r, nil
	}
	if len(Branches(s)) > 0 {
		ctx = g.inlineName(ctx)
		code, err := g.union(ctx, s)
		if err != nil {
			return "", err
		}
		g.decls[ctx] = code
		return ctx, nil
	}
	if enum, ok := s["enum"].([]any); ok {
		if len(enum) == 1 {
			return "string", nil
		}
		ctx = g.inlineName(ctx)
		g.decls[ctx] = g.enum(ctx, s, enum)
		return ctx, nil
	}
	types := typeList(s)
	if len(types) != 1 {
		return "json.RawMessage", nil
	}
	switch types[0] {
	case "string":
		return "string", nil
	case "integer":
		return "int64", nil
	case "number":
		return "float64", nil
	case "boolean":
		return "bool", nil
	case "array":
		items, _ := s["items"].(Node)
		if items == nil {
			return "[]json.RawMessage", nil
		}
		t, err := g.goType(ctx+"Item", items)
		if err != nil {
			return "", err
		}
		return "[]" + t, nil
	case "object":
		if p, _ := s["properties"].(Node); len(p) > 0 {
			ctx = g.inlineName(ctx)
			code, err := g.structDecl(ctx, s, nil)
			if err != nil {
				return "", err
			}
			g.decls[ctx] = code
			return ctx, nil
		}
		if ap, ok := s["additionalProperties"].(Node); ok {
			t, err := g.goType(ctx+"Value", ap)
			if err != nil {
				return "", err
			}
			return "map[string]" + t, nil
		}
		return "map[string]any", nil
	}
	return "json.RawMessage", nil
}

// inlineName is ctx, or ctx with a suffix when a definition or another
// declaration has that name.
func (g *Generator) inlineName(ctx string) string {
	name := ctx
	for i := 2; g.defs[name] != nil || g.decls[name] != ""; i++ {
		name = fmt.Sprintf("%s%d", ctx, i)
	}
	return name
}

// enumBranches are the values of a union whose branches are all string
// enums, and whether it is one.
func (g *Generator) enumBranches(s Node) ([]any, bool) {
	var values []any
	for _, br := range Branches(s) {
		br = g.resolve(br)
		enum, ok := br["enum"].([]any)
		if !ok {
			return nil, false
		}
		values = append(values, enum...)
	}
	return values, true
}

// resolve is the definition s refers to, or s.
func (g *Generator) resolve(s Node) Node {
	if r := RefName(s); r != "" {
		if d, ok := g.defs[r]; ok {
			return d
		}
	}
	return s
}

// union declares name for a oneOf/anyOf: a string type when every branch
// is a string enum; a tagged union when every branch is an object with a
// single-valued tag property; otherwise the raw JSON, with the
// definitions its branches name.
func (g *Generator) union(name string, s Node) (string, error) {
	if values, ok := g.enumBranches(s); ok {
		return g.enum(name, s, values), nil
	}
	g.unions[name] = true
	brs := Branches(s)
	if tag := g.discriminator(brs); tag != "" {
		return g.tagged(name, s, tag, brs)
	}
	// The branches that name a definition are generated, so that a value
	// of the union can be built from one of them (New<name>).
	var shapes []string
	for _, br := range brs {
		if r := RefName(br); r != "" && g.stable(r) {
			g.Need(r)
			shapes = append(shapes, r)
		}
	}
	var b strings.Builder
	b.WriteString(comment(Desc(s)))
	fmt.Fprintf(&b, "//\n// It is one of several shapes, kept as raw JSON (New%s builds one).\n", name)
	if len(shapes) > 0 {
		fmt.Fprintf(&b, "// Its named shapes: %s.\n", strings.Join(shapes, ", "))
	}
	fmt.Fprintf(&b, "type %s struct{ json.RawMessage }\n\n", name)
	fmt.Fprintf(&b, "// New%s is v as a %s.\nfunc New%s(v any) %s {\n\traw, _ := json.Marshal(v)\n\treturn %s{raw}\n}\n", name, name, name, name, name)
	var consts []string
	for _, br := range brs {
		for _, v := range asList(g.resolve(br)["enum"]) {
			if str, ok := v.(string); ok {
				consts = append(consts, fmt.Sprintf("\t%s%s = %q\n", name, pascal(str), str))
			}
		}
	}
	if len(consts) > 0 {
		fmt.Fprintf(&b, "\n// The string values a %s can be.\nconst (\n%s)\n", name, strings.Join(consts, ""))
	}
	return b.String(), nil
}

// discriminator is the property every branch has with a single value
// ("type" first), "" when there is none.
func (g *Generator) discriminator(brs []Node) string {
	counts := map[string]int{}
	for _, br := range brs {
		br = g.resolve(br)
		props, _ := br["properties"].(Node)
		for k, v := range props {
			if enum, ok := asNode(v)["enum"].([]any); ok && len(enum) == 1 {
				counts[k]++
			}
		}
	}
	if counts["type"] == len(brs) {
		return "type"
	}
	for _, k := range SortedKeys(counts) {
		if counts[k] == len(brs) {
			return k
		}
	}
	return ""
}

func tagValue(br Node, tag string) string {
	props, _ := br["properties"].(Node)
	p, _ := props[tag].(Node)
	enum, _ := p["enum"].([]any)
	if len(enum) == 1 {
		s, _ := enum[0].(string)
		return s
	}
	return ""
}

// tagged declares a tagged union: the tag and the raw value, an As method
// per stable variant and, on each variant, a method that wraps it, named
// after the union (To<Union> when the tag field has the union's name, as
// ACP's SessionUpdate.sessionUpdate).
func (g *Generator) tagged(name string, s Node, tag string, brs []Node) (string, error) {
	field := GoName(tag)
	wrap := name
	if wrap == field {
		wrap = "To" + name
	}
	var b strings.Builder
	b.WriteString(comment(Desc(s)))
	fmt.Fprintf(&b, "//\n// The variant is told by %s; As<Variant> decodes it.\n", tag)
	fmt.Fprintf(&b, "type %s struct {\n\t%s string\n\tRaw json.RawMessage\n}\n\n", name, field)
	fmt.Fprintf(&b, "// UnmarshalJSON keeps the value and reads its tag.\nfunc (u *%s) UnmarshalJSON(b []byte) error {\n", name)
	fmt.Fprintf(&b, "\tvar t struct {\n\t\tTag string `json:%q`\n\t}\n\tif err := json.Unmarshal(b, &t); err != nil {\n\t\treturn err\n\t}\n", tag)
	fmt.Fprintf(&b, "\tu.%s, u.Raw = t.Tag, append(json.RawMessage(nil), b...)\n\treturn nil\n}\n\n", field)
	fmt.Fprintf(&b, "// MarshalJSON is the raw value.\nfunc (u %s) MarshalJSON() ([]byte, error) {\n\tif u.Raw == nil {\n\t\treturn []byte(\"null\"), nil\n\t}\n\treturn u.Raw, nil\n}\n", name)
	var consts strings.Builder
	seen := map[string]bool{}
	for _, br := range brs {
		def := g.resolve(br)
		value := tagValue(def, tag)
		cname := name + pascal(field) + pascal(value)
		for i := 2; seen[cname]; i++ {
			cname = fmt.Sprintf("%s%s%s%d", name, pascal(field), pascal(value), i)
		}
		seen[cname] = true
		if g.Marked(br) || g.Marked(def) {
			fmt.Fprintf(&consts, "\t// %s is %s: no variant type.\n\t%s = %q\n", cname, g.marker, cname, value)
			continue
		}
		fmt.Fprintf(&consts, "\t%s = %q\n", cname, value)
		variant := RefName(br)
		if variant != "" {
			g.Need(variant)
		} else {
			variant, _ = br["title"].(string)
			if variant == "" {
				variant = name + pascal(value)
			}
			variant = g.inlineName(variant)
			code, err := g.structDecl(variant, br, Branches(br))
			if err != nil {
				return "", fmt.Errorf("%s: %w", variant, err)
			}
			g.decls[variant] = code
		}
		fmt.Fprintf(&b, "\n// As%s decodes u when it is a %s.\nfunc (u %s) As%s() (%s, bool) {\n", variant, variant, name, variant, variant)
		fmt.Fprintf(&b, "\tvar v %s\n\tif u.%s != %s || json.Unmarshal(u.Raw, &v) != nil {\n\t\treturn v, false\n\t}\n\treturn v, true\n}\n", variant, field, cname)
		fmt.Fprintf(&b, "\n// %s is v as a %s, its tag set.\nfunc (v %s) %s() %s {\n\tv.%s = %s\n\traw, _ := json.Marshal(v)\n\treturn %s{%s: %s, Raw: raw}\n}\n",
			wrap, name, variant, wrap, name, field, cname, name, field, cname)
	}
	fmt.Fprintf(&b, "\n// The values of %s.%s.\nconst (\n%s)\n", name, field, consts.String())
	return b.String(), nil
}

// Branches are the alternatives of a oneOf or anyOf, without null.
func Branches(s Node) []Node {
	var out []Node
	for _, key := range []string{"oneOf", "anyOf"} {
		for _, v := range asList(s[key]) {
			br, _ := v.(Node)
			if br == nil || isNull(br) {
				continue
			}
			out = append(out, br)
		}
	}
	return out
}

func isNull(s Node) bool {
	t := typeList(s)
	return len(t) == 1 && t[0] == "null" && len(s) <= 2
}

// nonNull is s without its null alternative, and whether it had one. An
// allOf of one schema is that schema.
func nonNull(s Node) (Node, bool) {
	if all := asList(s["allOf"]); len(all) == 1 {
		c := Node{}
		for k, v := range asNode(all[0]) {
			c[k] = v
		}
		for k, v := range s {
			if k != "allOf" {
				if _, has := c[k]; !has {
					c[k] = v
				}
			}
		}
		return nonNull(c)
	}
	types := typeList(s)
	if len(types) > 1 && slices.Contains(types, "null") {
		c := Node{}
		for k, v := range s {
			c[k] = v
		}
		rest := slices.DeleteFunc(slices.Clone(types), func(t string) bool { return t == "null" })
		if len(rest) == 1 {
			c["type"] = rest[0]
		} else {
			list := make([]any, len(rest))
			for i, t := range rest {
				list[i] = t
			}
			c["type"] = list
		}
		return c, true
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		list := asList(s[key])
		if len(list) == 2 {
			var other Node
			hasNull := false
			for _, v := range list {
				br, _ := v.(Node)
				if br != nil && isNull(br) {
					hasNull = true
				} else {
					other = br
				}
			}
			if hasNull && other != nil {
				c := Node{}
				for k, v := range other {
					c[k] = v
				}
				if d, ok := s["description"]; ok {
					if _, has := c["description"]; !has {
						c["description"] = d
					}
				}
				return c, true
			}
		}
	}
	return s, false
}

func typeList(s Node) []string {
	switch t := s["type"].(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, v := range t {
			if str, ok := v.(string); ok {
				out = append(out, str)
			}
		}
		return out
	}
	return nil
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// RefName is the definition s refers to, "" when it is not a $ref.
func RefName(s Node) string {
	r, _ := s["$ref"].(string)
	if r == "" {
		return ""
	}
	return r[strings.LastIndex(r, "/")+1:]
}

// Desc is the trimmed description of s.
func Desc(s Node) string {
	d, _ := s["description"].(string)
	return strings.TrimSpace(d)
}

func comment(text string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			b.WriteString("//\n")
			continue
		}
		b.WriteString("// " + line + "\n")
	}
	return b.String()
}

func indent(s string) string {
	if s == "" {
		return ""
	}
	lines := strings.SplitAfter(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = "\t" + l
		}
	}
	return strings.Join(lines, "")
}

// words splits a JSON name or value into words: at non-alphanumerics and
// at lower-to-upper case changes.
func words(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = nil
		}
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1])):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

// initialisms are written in capitals in Go names.
var initialisms = map[string]string{"id": "ID", "ids": "IDs", "url": "URL", "uri": "URI", "json": "JSON", "api": "API", "http": "HTTP"}

// GoName is a Go name for the JSON name key.
func GoName(key string) string {
	var b strings.Builder
	for _, w := range words(key) {
		if i, ok := initialisms[strings.ToLower(w)]; ok {
			b.WriteString(i)
			continue
		}
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	if b.Len() == 0 {
		return "Empty"
	}
	name := b.String()
	if unicode.IsDigit(rune(name[0])) {
		name = "N" + name
	}
	return name
}

// pascal is a constant name part for an enum value.
func pascal(v string) string { return GoName(v) }

// MethodConst is the constant of a method ("thread/start" →
// MethodThreadStart).
func MethodConst(m string) string { return "Method" + GoName(m) }

// SortedKeys are the keys of m in order.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// asNode is v as a schema: a boolean schema (true) is the empty one.
func asNode(v any) Node {
	n, _ := v.(Node)
	if n == nil {
		return Node{}
	}
	return n
}
