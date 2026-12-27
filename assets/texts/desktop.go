// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// The desktop target writes <lang>.json for each language: an object, sorted by key, whose values are a
// string, or for a plural an object with one string per category ({"one": …, "other": …}) that the app
// picks with Intl.PluralRules. Arguments become {0}, {1}…, the order of declaration.

func generateDesktop(cat *Catalog) (Output, error) {
	out := Output{}
	for _, lang := range cat.Languages {
		var b bytes.Buffer
		b.WriteString("{\n")
		entries := entriesFor(cat, "desktop")
		for i, e := range entries {
			ex := e.ExpandFor(lang)
			fmt.Fprintf(&b, "  %s: ", jsonString(e.Key))
			if ex.Plural == "" {
				b.WriteString(jsonString(desktopFormat(e, ex.Forms[""])))
			} else {
				b.WriteString("{")
				for j, c := range ex.Categories() {
					if j > 0 {
						b.WriteString(", ")
					}
					fmt.Fprintf(&b, "%s: %s", jsonString(c), jsonString(desktopFormat(e, ex.Forms[c])))
				}
				b.WriteString("}")
			}
			if i < len(entries)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString("}\n")
		out[lang+".json"] = b.Bytes()
	}
	return out, nil
}

func desktopFormat(e *Entry, segs []Segment) string {
	var b strings.Builder
	for _, s := range segs {
		if s.Arg == "" {
			b.WriteString(s.Text)
			continue
		}
		pos, _ := position(e, s.Arg)
		fmt.Fprintf(&b, "{%d}", pos-1)
	}
	return b.String()
}

// jsonString encodes a string as JSON without escaping <, > and &.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}
