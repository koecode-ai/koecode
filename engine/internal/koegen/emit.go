// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"fmt"
	"strings"
)

// The pieces the language emitters share: how a language spells a schema
// type (its type name, its converter), how Swift and Kotlin build a KoeValue,
// and the naming and typing of the text catalog's CatalogText.

// spelling is how a language writes something per schema type, its type
// name or its converter: a table of the primitive kinds and how arrays, maps
// and the rest (structs, enums, and any primitive the table leaves out) are
// written. One recursion serves every language.
type spelling struct {
	prims map[Kind]string
	// array and dict wrap the spelling of the element (e) of an array or a
	// map; elem is the element's type.
	array, dict func(elem *Type, e string) string
	// other spells a kind that is neither in prims nor an array or a map.
	other func(t *Type) string
}

func (s spelling) of(t *Type) string {
	if p, ok := s.prims[t.Kind]; ok {
		return p
	}
	switch t.Kind {
	case KArray:
		return s.array(t.Elem, s.of(t.Elem))
	case KMap:
		return s.dict(t.Elem, s.of(t.Elem))
	}
	return s.other(t)
}

// wrap returns a composite spelling that writes the element's between
// prefix and suffix: wrap("[", "]") spells an array [Elem].
func wrap(prefix, suffix string) func(*Type, string) string {
	return func(_ *Type, e string) string { return prefix + e + suffix }
}

// kcConv is the converter table of the Swift and Kotlin runtimes (KC.*);
// structs and enums are read by other.
func kcConv(other func(t *Type) string) spelling {
	return spelling{
		prims: map[Kind]string{KString: "KC.string", KInt: "KC.int", KBool: "KC.bool", KBytes: "KC.bytes", KAny: "KC.any"},
		array: wrap("KC.array(", ")"),
		dict:  wrap("KC.map(", ")"),
		other: other,
	}
}

// valueEnc writes, in Swift or Kotlin, the expression that turns a value of
// a schema type into a KoeValue.
type valueEnc struct {
	// ctor is the KoeValue constructor of each kind: KString, KInt, KBool,
	// KBytes, KArray and KMap. An enum is written as its string.
	ctor map[Kind]string
	// lambda is the head of the closure that maps the elements of an array or
	// the values of a map (after the opening brace) and its parameter; depth
	// counts the closures already open.
	lambda func(isMap bool, depth int) (head, param string)
}

func (v valueEnc) enc(t *Type, expr string, depth int) string {
	switch t.Kind {
	case KAny:
		return expr
	case KArray, KMap:
		c := v.ctor[t.Kind]
		if t.Elem.Kind == KAny {
			return c + "(" + expr + ")"
		}
		fn := "map"
		if t.Kind == KMap {
			fn = "mapValues"
		}
		head, param := v.lambda(t.Kind == KMap, depth)
		return fmt.Sprintf("%s(%s.%s {%s%s })", c, expr, fn, head, v.enc(t.Elem, param, depth+1))
	case KEnum:
		return v.ctor[KString] + "(" + expr + ".rawValue)"
	case KStruct:
		return expr + ".toValue()"
	}
	return v.ctor[t.Kind] + "(" + expr + ")"
}

// trimFile is the file in b with exactly one newline at its end.
func trimFile(b *strings.Builder) string {
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// blockDoc writes a /** */ doc comment (KDoc, TSDoc); "*/" in the text would
// end it early.
func blockDoc(b *strings.Builder, indent, text string) {
	text = strings.ReplaceAll(strings.TrimSpace(text), "*/", "*&#47;")
	b.WriteString(indent + "/**\n")
	docLines(b, indent, " *", text)
	b.WriteString(indent + " */\n")
}

// --- The text catalog's CatalogText (Swift, Kotlin, TypeScript) ---

// textArgClass groups the argument kinds by how a client reads and types
// them: the integer kinds are all read as an integer.
type textArgClass int

const (
	textArgClassString textArgClass = iota
	textArgClassInt
	textArgClassText
	textArgClassTextList
)

func classOf(k TextArgKind) textArgClass {
	switch k {
	case TextArgString:
		return textArgClassString
	case TextArgInt, TextArgDurationMS, TextArgTimeMS:
		return textArgClassInt
	case TextArgText:
		return textArgClassText
	}
	return textArgClassTextList
}

// textArgHelpers are the runtime helpers that read an argument of each class,
// with the same name in every client.
var textArgHelpers = [...]string{"argString", "argInt", "argText", "argTextList"}

// textArgSpelling is how a language types and reads a CatalogText argument.
type textArgSpelling struct {
	types [4]string // the case's type of each class
	// call reads the argument key with a runtime helper.
	call func(helper, key string) string
	// then follows the read of each class: the conversion to CatalogText.
	then [4]string
}

func (s textArgSpelling) arg(k TextArgKind, key string) (typ, read string) {
	c := classOf(k)
	return s.types[c], s.call(textArgHelpers[c], key) + s.then[c]
}

// textCatalog is the naming of CatalogText in a language: each code's case
// and each case's argument names, in the catalog's order.
type textCatalog struct {
	cases []string
	args  [][]string
}

// newTextCatalog names the codes with spellCase and their arguments with
// spellArg, and reports a name that collides or is reserved.
func newTextCatalog(m *Model, lang string, spellCase func(Name) string, caseReserved map[string]bool,
	spellArg func(Name) string, argReserved map[string]bool) (*textCatalog, error) {
	cases, err := textCodeNames(m, lang, spellCase, caseReserved)
	if err != nil {
		return nil, err
	}
	c := &textCatalog{cases: cases, args: make([][]string, len(m.Texts))}
	for i, e := range m.Texts {
		if c.args[i], err = textArgNames(e, lang, spellArg, argReserved); err != nil {
			return nil, err
		}
	}
	return c, nil
}
