// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"fmt"
	"strings"
)

// The Android target writes values/strings.xml (the template) and values-<lang>/strings.xml for each other
// language, with <string> and <plurals>. Arguments become %<n>$s (string) and %<n>$d (int), n being the
// order of declaration. Text is escaped as aapt2 reads it: \' \" \\ \n \t, a leading @ or ?, < and &, and
// spaces that aapt2 would collapse or trim. A literal % is %% in a text with arguments; a text without
// arguments that holds one is written with formatted="false".

// AndroidDir is the values folder of a language.
func AndroidDir(lang string) string {
	if lang == Template {
		return "values"
	}
	return "values-" + lang
}

func generateAndroid(cat *Catalog) (Output, error) {
	out := Output{}
	for _, lang := range cat.Languages {
		var b bytes.Buffer
		b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
		b.WriteString("<!-- " + generatedNote + " -->\n<resources>\n")
		for _, e := range entriesFor(cat, "android") {
			ex := e.ExpandFor(lang)
			if ex.Plural == "" {
				segs := ex.Forms[""]
				attr := ""
				if len(e.Placeholders) == 0 && hasPercent(segs) {
					attr = ` formatted="false"`
				}
				fmt.Fprintf(&b, "    <string name=\"%s\"%s>%s</string>\n", e.Key, attr, androidFormat(e, segs))
				continue
			}
			fmt.Fprintf(&b, "    <plurals name=\"%s\">\n", e.Key)
			for _, c := range ex.Categories() {
				fmt.Fprintf(&b, "        <item quantity=\"%s\">%s</item>\n", c, androidFormat(e, ex.Forms[c]))
			}
			b.WriteString("    </plurals>\n")
		}
		b.WriteString("</resources>\n")
		out[AndroidDir(lang)+"/strings.xml"] = b.Bytes()
	}
	return out, nil
}

func androidFormat(e *Entry, segs []Segment) string {
	formatted := len(e.Placeholders) > 0
	var b strings.Builder
	for i, s := range segs {
		if s.Arg != "" {
			pos, p := position(e, s.Arg)
			if p.Type == TypeInt {
				fmt.Fprintf(&b, "%%%d$d", pos)
			} else {
				fmt.Fprintf(&b, "%%%d$s", pos)
			}
			continue
		}
		b.WriteString(androidEscape(s.Text, i == 0, i == len(segs)-1, formatted))
	}
	return b.String()
}

// androidEscape escapes literal text for a strings.xml resource. first and last tell whether the text
// starts or ends the resource.
func androidEscape(text string, first, last, formatted bool) string {
	rs := []rune(text)
	var b strings.Builder
	for i, r := range rs {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '<':
			b.WriteString("&lt;")
		case '&':
			b.WriteString("&amp;")
		case '%':
			if formatted {
				b.WriteString("%%")
			} else {
				b.WriteRune('%')
			}
		case '@', '?':
			if first && i == 0 {
				b.WriteRune('\\')
			}
			b.WriteRune(r)
		case ' ':
			// aapt2 trims spaces at both ends and collapses a run of spaces into one.
			if (first && i == 0) || (last && i == len(rs)-1) || (i > 0 && rs[i-1] == ' ') {
				b.WriteString("\\u0020")
			} else {
				b.WriteRune(' ')
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
