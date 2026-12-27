// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"fmt"
	"sort"
	"strings"
)

// The subset of ICU MessageFormat the catalog accepts: literal text, named arguments `{name}` and plurals
// `{name, plural, one {…} other {…}}` over an int argument, with `#` for the number inside a form. No
// select, no selectordinal, no other argument type, no plural inside a plural, no explicit `=N` forms.
//
// Quoting follows ICU's default apostrophe mode: `''` is one apostrophe, an apostrophe followed by `{` or
// `}` (or by `#` inside a plural form) starts a quoted literal that ends at the next lone apostrophe, and
// any other apostrophe («don't») is literal.

// NodeKind is the kind of a node of a parsed message.
type NodeKind int

const (
	// TextNode is literal text.
	TextNode NodeKind = iota
	// ArgNode is a named argument, `{name}`.
	ArgNode
	// PluralNode is `{name, plural, …}`.
	PluralNode
	// PoundNode is `#` inside a plural form: the plural's number.
	PoundNode
)

// Node is a piece of a parsed message.
type Node struct {
	Kind  NodeKind
	Text  string // TextNode
	Name  string // ArgNode and PluralNode: the argument
	Forms []Form // PluralNode, in the order written
}

// Form is a plural form: its CLDR category and its message.
type Form struct {
	Category string
	Nodes    []Node
}

// PluralCategories are the CLDR plural categories a form may use, in CLDR order.
var PluralCategories = []string{"zero", "one", "two", "few", "many", "other"}

type icuParser struct {
	s   []rune
	pos int
}

// ParseMessage parses a message of the subset. Its errors say what is wrong in words a writer understands.
func ParseMessage(msg string) ([]Node, error) {
	p := &icuParser{s: []rune(msg)}
	nodes, err := p.message(false, 0)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.s) {
		return nil, fmt.Errorf("unexpected «}» at character %d", p.pos+1)
	}
	return nodes, nil
}

// message reads until the end or an unquoted `}` (left unread). depth counts the plurals around it.
func (p *icuParser) message(inPlural bool, depth int) ([]Node, error) {
	var nodes []Node
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			nodes = append(nodes, Node{Kind: TextNode, Text: text.String()})
			text.Reset()
		}
	}
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		switch {
		case c == '\'':
			if p.pos+1 < len(p.s) && p.s[p.pos+1] == '\'' {
				text.WriteRune('\'')
				p.pos += 2
				continue
			}
			if p.pos+1 < len(p.s) && (p.s[p.pos+1] == '{' || p.s[p.pos+1] == '}' || (inPlural && p.s[p.pos+1] == '#')) {
				p.pos++
				for {
					if p.pos >= len(p.s) {
						return nil, fmt.Errorf("a quoted literal opened with an apostrophe is not closed")
					}
					if p.s[p.pos] == '\'' {
						if p.pos+1 < len(p.s) && p.s[p.pos+1] == '\'' {
							text.WriteRune('\'')
							p.pos += 2
							continue
						}
						p.pos++
						break
					}
					text.WriteRune(p.s[p.pos])
					p.pos++
				}
				continue
			}
			text.WriteRune('\'')
			p.pos++
		case c == '#' && inPlural:
			flush()
			nodes = append(nodes, Node{Kind: PoundNode})
			p.pos++
		case c == '{':
			flush()
			n, err := p.argument(depth)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, n)
		case c == '}':
			flush()
			return nodes, nil
		default:
			text.WriteRune(c)
			p.pos++
		}
	}
	flush()
	return nodes, nil
}

func (p *icuParser) skipSpace() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t' || p.s[p.pos] == '\n') {
		p.pos++
	}
}

func isNameRune(c rune) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func (p *icuParser) word() string {
	start := p.pos
	for p.pos < len(p.s) && isNameRune(p.s[p.pos]) {
		p.pos++
	}
	return string(p.s[start:p.pos])
}

// argument reads `{…}` from its `{`.
func (p *icuParser) argument(depth int) (Node, error) {
	p.pos++ // {
	p.skipSpace()
	name := p.word()
	if name == "" {
		if p.pos >= len(p.s) {
			return Node{}, fmt.Errorf("«{» is not closed")
		}
		return Node{}, fmt.Errorf("«{» must be followed by an argument name (write a literal brace as '{')")
	}
	p.skipSpace()
	if p.pos >= len(p.s) {
		return Node{}, fmt.Errorf("the argument {%s is not closed", name)
	}
	if p.s[p.pos] == '}' {
		p.pos++
		return Node{Kind: ArgNode, Name: name}, nil
	}
	if p.s[p.pos] != ',' {
		return Node{}, fmt.Errorf("unexpected %q in the argument {%s", p.s[p.pos], name)
	}
	p.pos++
	p.skipSpace()
	kind := p.word()
	switch kind {
	case "plural":
	case "select", "selectordinal":
		return Node{}, fmt.Errorf("{%s, %s} is not allowed: the catalog has no %s (write one key per case)", name, kind, kind)
	case "":
		return Node{}, fmt.Errorf("the argument {%s, …} has no type", name)
	default:
		return Node{}, fmt.Errorf("{%s, %s} is not allowed: the only argument type is plural", name, kind)
	}
	if depth > 0 {
		return Node{}, fmt.Errorf("{%s, plural} is inside another plural: plurals do not nest", name)
	}
	p.skipSpace()
	if p.pos >= len(p.s) || p.s[p.pos] != ',' {
		return Node{}, fmt.Errorf("{%s, plural} needs a comma and its forms", name)
	}
	p.pos++
	n := Node{Kind: PluralNode, Name: name}
	seen := map[string]bool{}
	for {
		p.skipSpace()
		if p.pos >= len(p.s) {
			return Node{}, fmt.Errorf("{%s, plural, …} is not closed", name)
		}
		if p.s[p.pos] == '}' {
			p.pos++
			break
		}
		if p.s[p.pos] == '=' {
			return Node{}, fmt.Errorf("{%s, plural} has an explicit =N form: only the CLDR categories (%s) are allowed", name, strings.Join(PluralCategories, ", "))
		}
		cat := p.word()
		if !contains(PluralCategories, cat) {
			if cat == "" && p.pos < len(p.s) {
				cat = string(p.s[p.pos])
			}
			return Node{}, fmt.Errorf("{%s, plural} has an unknown form %q: the forms are %s", name, cat, strings.Join(PluralCategories, ", "))
		}
		if seen[cat] {
			return Node{}, fmt.Errorf("{%s, plural} has the form %s twice", name, cat)
		}
		seen[cat] = true
		p.skipSpace()
		if p.pos >= len(p.s) || p.s[p.pos] != '{' {
			return Node{}, fmt.Errorf("the form %s of {%s, plural} needs its text in braces", cat, name)
		}
		p.pos++
		nodes, err := p.message(true, depth+1)
		if err != nil {
			return Node{}, err
		}
		if p.pos >= len(p.s) {
			return Node{}, fmt.Errorf("the form %s of {%s, plural} is not closed", cat, name)
		}
		p.pos++ // }
		n.Forms = append(n.Forms, Form{Category: cat, Nodes: nodes})
	}
	for _, req := range []string{"one", "other"} {
		if !seen[req] {
			return Node{}, fmt.Errorf("{%s, plural} has no form %s: one and other are required", name, req)
		}
	}
	return n, nil
}

// EscapeICU writes literal text as a message of the subset: it quotes braces (and `#` inside a plural
// form) and doubles the apostrophes that would otherwise start a quote.
func EscapeICU(text string, inPlural bool) string { return EscapeICUBefore(text, inPlural, "") }

// EscapeICUBefore escapes literal text that a brace of the message follows (next is "{" or "}", or ""
// when nothing does): a final apostrophe must not quote that brace.
func EscapeICUBefore(text string, inPlural bool, next string) string {
	special := func(r rune) bool { return r == '{' || r == '}' || (inPlural && r == '#') }
	rs := []rune(text)
	var b strings.Builder
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case special(r):
			// A quoted run: the special characters and the apostrophes that follow them.
			b.WriteByte('\'')
			for ; i < len(rs) && (special(rs[i]) || rs[i] == '\''); i++ {
				if rs[i] == '\'' {
					b.WriteString("''")
				} else {
					b.WriteRune(rs[i])
				}
			}
			b.WriteByte('\'')
			continue
		case r == '\'':
			following := next != ""
			if i+1 < len(rs) {
				following = rs[i+1] == '\'' || special(rs[i+1])
			}
			if following {
				b.WriteString("''")
			} else {
				b.WriteRune('\'')
			}
		default:
			b.WriteRune(r)
		}
		i++
	}
	return b.String()
}

// Segment is a piece of a message once a plural form is chosen: literal text or an argument.
type Segment struct {
	Text string
	Arg  string // the argument's name when it is not literal text
}

// Expanded is a message ready for a platform: without a plural, Forms has one entry under "" ; with one,
// Plural names its argument and Forms holds the whole message for each of its categories, the text around
// the plural included.
type Expanded struct {
	Plural string
	Forms  map[string][]Segment
}

// Categories lists the forms of an expanded plural in CLDR order.
func (e Expanded) Categories() []string {
	var out []string
	for _, c := range PluralCategories {
		if _, ok := e.Forms[c]; ok {
			out = append(out, c)
		}
	}
	return out
}

// ExpandFor expands a key's text in a language. A key whose text has a plural in any language is a plural
// in all of them, so every language and target gives it the same kind of resource: a language without one
// reads the same for every count, its text being the form other.
func (e *Entry) ExpandFor(lang string) Expanded {
	ex := Expand(e.Nodes[lang])
	if ex.Plural != "" {
		return ex
	}
	langs := make([]string, 0, len(e.Nodes))
	for l := range e.Nodes {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	langs = append([]string{Template}, langs...)
	for _, l := range langs {
		if p := Expand(e.Nodes[l]).Plural; p != "" {
			return Expanded{Plural: p, Forms: map[string][]Segment{"other": ex.Forms[""]}}
		}
	}
	return ex
}

// IsPlural tells whether a key's text has a plural in some language.
func (e *Entry) IsPlural() bool {
	return e.ExpandFor(Template).Plural != ""
}

// Expand turns a parsed message into its forms. The catalog allows at most one plural per message.
func Expand(nodes []Node) Expanded {
	var plural *Node
	for i := range nodes {
		if nodes[i].Kind == PluralNode {
			plural = &nodes[i]
			break
		}
	}
	if plural == nil {
		return Expanded{Forms: map[string][]Segment{"": segments(nodes, "")}}
	}
	e := Expanded{Plural: plural.Name, Forms: map[string][]Segment{}}
	for _, f := range plural.Forms {
		var segs []Segment
		for _, n := range nodes {
			if n.Kind == PluralNode {
				segs = append(segs, segments(f.Nodes, plural.Name)...)
			} else {
				segs = append(segs, segments([]Node{n}, "")...)
			}
		}
		e.Forms[f.Category] = merge(segs)
	}
	return e
}

func segments(nodes []Node, pound string) []Segment {
	var out []Segment
	for _, n := range nodes {
		switch n.Kind {
		case TextNode:
			out = append(out, Segment{Text: n.Text})
		case ArgNode:
			out = append(out, Segment{Arg: n.Name})
		case PoundNode:
			out = append(out, Segment{Arg: pound})
		}
	}
	return merge(out)
}

// merge joins consecutive literal segments.
func merge(segs []Segment) []Segment {
	var out []Segment
	for _, s := range segs {
		if s.Arg == "" && len(out) > 0 && out[len(out)-1].Arg == "" {
			out[len(out)-1].Text += s.Text
			continue
		}
		out = append(out, s)
	}
	return out
}

// argUses walks a parsed message and reports every argument it uses, and each plural with its argument.
func argUses(nodes []Node, arg func(name string), plural func(name string)) {
	for _, n := range nodes {
		switch n.Kind {
		case ArgNode:
			arg(n.Name)
		case PluralNode:
			plural(n.Name)
			for _, f := range n.Forms {
				argUses(f.Nodes, arg, plural)
			}
		}
	}
}

// literalText is all the literal text of a message, every form included, for the glossary.
func literalText(nodes []Node) []string {
	var out []string
	for _, n := range nodes {
		switch n.Kind {
		case TextNode:
			out = append(out, n.Text)
		case PluralNode:
			for _, f := range n.Forms {
				out = append(out, literalText(f.Nodes)...)
			}
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
