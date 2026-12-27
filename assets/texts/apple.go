// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

// The Apple target writes, for each platform (mac, ios, watch) and language:
//
//	<platform>/<lang>.lproj/Localizable.strings      the keys without a plural
//	<platform>/<lang>.lproj/Localizable.stringsdict  the keys with a plural
//	<platform>/<lang>.lproj/InfoPlist.strings        mac and ios: the keys of the system area
//
// Arguments become %<n>$@ (string) and %<n>$lld (int), n being the order of declaration. A literal % is
// %% in a text with arguments and stays as it is in a text without them, which Apple shows unformatted.

// AppleInfoPlistPlatforms are the Apple platforms whose app has localized Info.plist texts.
var AppleInfoPlistPlatforms = []string{"mac", "ios"}

// AppleName is the name of a key in Apple's tables.
func (e *Entry) AppleName() string {
	if e.AppleKey != "" {
		return e.AppleKey
	}
	return e.Key
}

func generateApple(cat *Catalog, t Target) (Output, error) {
	out := Output{}
	var probs Problems
	for _, platform := range t.Platforms {
		for _, lang := range cat.Languages {
			dir := platform + "/" + lang + ".lproj/"
			var plain, plural, info []*Entry
			for _, e := range entriesFor(cat, platform) {
				switch {
				case e.Area == "system":
					info = append(info, e)
				case e.IsPlural():
					plural = append(plural, e)
				default:
					plain = append(plain, e)
				}
			}
			name := func(e *Entry) string { return e.AppleName() }
			plain, plural, info = sortedBy(plain, name), sortedBy(plural, name), sortedBy(info, name)
			seen := map[string]string{}
			for _, list := range [][]*Entry{plain, plural} {
				for _, e := range list {
					if prev, ok := seen[e.AppleName()]; ok {
						probs = append(probs, Problem{File: FileName(e.Area, Template), Key: e.Key,
							Msg: fmt.Sprintf("its Apple name %q is also the one of %s on %s", e.AppleName(), prev, platform)})
					}
					seen[e.AppleName()] = e.Key
				}
			}
			out[dir+"Localizable.strings"] = appleStrings(plain, lang)
			out[dir+"Localizable.stringsdict"] = appleStringsdict(plural, lang)
			if contains(AppleInfoPlistPlatforms, platform) {
				out[dir+"InfoPlist.strings"] = appleStrings(info, lang)
			}
		}
	}
	if len(probs) > 0 {
		return nil, probs
	}
	return out, nil
}

// appleFormat writes segments as an Apple format string.
func appleFormat(e *Entry, segs []Segment) string {
	formatted := len(e.Placeholders) > 0
	var b strings.Builder
	for _, s := range segs {
		if s.Arg == "" {
			if formatted {
				b.WriteString(strings.ReplaceAll(s.Text, "%", "%%"))
			} else {
				b.WriteString(s.Text)
			}
			continue
		}
		pos, p := position(e, s.Arg)
		if p.Type == TypeInt {
			fmt.Fprintf(&b, "%%%d$lld", pos)
		} else {
			fmt.Fprintf(&b, "%%%d$@", pos)
		}
	}
	return b.String()
}

func appleStrings(entries []*Entry, lang string) []byte {
	var b bytes.Buffer
	b.WriteString("/* " + generatedNote + " */\n\n")
	for _, e := range entries {
		segs := Expand(e.Nodes[lang]).Forms[""]
		fmt.Fprintf(&b, "%s = %s;\n", quoteStrings(e.AppleName()), quoteStrings(appleFormat(e, segs)))
	}
	return b.Bytes()
}

// quoteStrings quotes a string for a .strings file.
func quoteStrings(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	// EscapeText writes newlines and tabs as character references: plist readers accept them.
	return b.String()
}

func appleStringsdict(entries []*Entry, lang string) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<!-- " + generatedNote + " -->\n")
	b.WriteString(`<plist version="1.0">` + "\n<dict>\n")
	for _, e := range entries {
		ex := e.ExpandFor(lang)
		pos, _ := position(e, ex.Plural)
		fmt.Fprintf(&b, "\t<key>%s</key>\n\t<dict>\n", xmlText(e.AppleName()))
		fmt.Fprintf(&b, "\t\t<key>NSStringLocalizedFormatKey</key>\n\t\t<string>%%%d$#@%s@</string>\n", pos, ex.Plural)
		fmt.Fprintf(&b, "\t\t<key>%s</key>\n\t\t<dict>\n", ex.Plural)
		b.WriteString("\t\t\t<key>NSStringFormatSpecTypeKey</key>\n\t\t\t<string>NSStringPluralRuleType</string>\n")
		b.WriteString("\t\t\t<key>NSStringFormatValueTypeKey</key>\n\t\t\t<string>lld</string>\n")
		for _, c := range ex.Categories() {
			fmt.Fprintf(&b, "\t\t\t<key>%s</key>\n\t\t\t<string>%s</string>\n", c, xmlText(appleFormat(e, ex.Forms[c])))
		}
		b.WriteString("\t\t</dict>\n\t</dict>\n")
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

// StringsPair is a key and its text in a .strings file, in the order written.
type StringsPair struct {
	Key, Value string
}

// ReadStrings reads an Apple .strings file (the text format: comments, "key" = "value"; pairs, and the
// escapes \" \\ \n \t \r \UXXXX). A key written twice is an error.
func ReadStrings(data []byte) ([]StringsPair, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := &stringsReader{s: []rune(string(data))}
	var out []StringsPair
	seen := map[string]bool{}
	for {
		r.skip()
		if r.pos >= len(r.s) {
			return out, nil
		}
		key, err := r.token()
		if err != nil {
			return nil, err
		}
		r.skip()
		if !r.expect('=') {
			return nil, r.errorf("expected = after %q", key)
		}
		r.skip()
		val, err := r.token()
		if err != nil {
			return nil, err
		}
		r.skip()
		if !r.expect(';') {
			return nil, r.errorf("expected ; after the value of %q", key)
		}
		if seen[key] {
			return nil, fmt.Errorf("the key %q is written twice", key)
		}
		seen[key] = true
		out = append(out, StringsPair{Key: key, Value: val})
	}
}

type stringsReader struct {
	s   []rune
	pos int
}

func (r *stringsReader) errorf(format string, args ...any) error {
	line := 1
	for _, c := range r.s[:min(r.pos, len(r.s))] {
		if c == '\n' {
			line++
		}
	}
	return fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...))
}

func (r *stringsReader) expect(c rune) bool {
	if r.pos < len(r.s) && r.s[r.pos] == c {
		r.pos++
		return true
	}
	return false
}

func (r *stringsReader) skip() {
	for r.pos < len(r.s) {
		switch {
		case r.s[r.pos] == ' ' || r.s[r.pos] == '\t' || r.s[r.pos] == '\n' || r.s[r.pos] == '\r':
			r.pos++
		case r.pos+1 < len(r.s) && r.s[r.pos] == '/' && r.s[r.pos+1] == '*':
			r.pos += 2
			for r.pos < len(r.s) && !(r.s[r.pos] == '*' && r.pos+1 < len(r.s) && r.s[r.pos+1] == '/') {
				r.pos++
			}
			r.pos = min(r.pos+2, len(r.s))
		case r.pos+1 < len(r.s) && r.s[r.pos] == '/' && r.s[r.pos+1] == '/':
			for r.pos < len(r.s) && r.s[r.pos] != '\n' {
				r.pos++
			}
		default:
			return
		}
	}
}

func (r *stringsReader) token() (string, error) {
	if r.pos >= len(r.s) {
		return "", r.errorf("unexpected end of file")
	}
	if r.s[r.pos] != '"' {
		start := r.pos
		for r.pos < len(r.s) && (isNameRune(r.s[r.pos]) || r.s[r.pos] == '.' || r.s[r.pos] == '-') {
			r.pos++
		}
		if r.pos == start {
			return "", r.errorf("unexpected %q", r.s[r.pos])
		}
		return string(r.s[start:r.pos]), nil
	}
	r.pos++
	var b strings.Builder
	var pending []uint16 // UTF-16 units of \U escapes, joined into surrogate pairs
	flush := func() {
		if len(pending) > 0 {
			b.WriteString(string(utf16.Decode(pending)))
			pending = nil
		}
	}
	for r.pos < len(r.s) {
		c := r.s[r.pos]
		switch c {
		case '"':
			r.pos++
			flush()
			return b.String(), nil
		case '\\':
			if r.pos+1 >= len(r.s) {
				return "", r.errorf("unfinished escape")
			}
			e := r.s[r.pos+1]
			r.pos += 2
			if e == 'U' || e == 'u' {
				if r.pos+4 > len(r.s) {
					return "", r.errorf("unfinished \\U escape")
				}
				n, err := strconv.ParseUint(string(r.s[r.pos:r.pos+4]), 16, 16)
				if err != nil {
					return "", r.errorf("bad \\U escape")
				}
				pending = append(pending, uint16(n))
				r.pos += 4
				continue
			}
			flush()
			switch e {
			case 'n':
				b.WriteRune('\n')
			case 't':
				b.WriteRune('\t')
			case 'r':
				b.WriteRune('\r')
			default:
				b.WriteRune(e)
			}
		default:
			flush()
			b.WriteRune(c)
			r.pos++
		}
	}
	return "", r.errorf("unterminated string")
}

// ReadStringsdict reads the plural keys of a .stringsdict file: key → category → format, from the first
// variable of each key.
func ReadStringsdict(data []byte) (map[string]map[string]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	type frame struct {
		key   string
		dict  map[string]any
		order []string
	}
	var stack []*frame
	var root map[string]any
	lastKey := ""
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			text.Reset()
			if t.Name.Local == "dict" {
				f := &frame{key: lastKey, dict: map[string]any{}}
				stack = append(stack, f)
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			switch t.Name.Local {
			case "key":
				lastKey = text.String()
			case "string":
				if len(stack) > 0 {
					stack[len(stack)-1].dict[lastKey] = text.String()
				}
			case "dict":
				f := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if len(stack) == 0 {
					root = f.dict
				} else {
					stack[len(stack)-1].dict[f.key] = f.dict
				}
			}
		}
	}
	out := map[string]map[string]string{}
	for key, v := range root {
		d, ok := v.(map[string]any)
		if !ok {
			continue
		}
		format, _ := d["NSStringLocalizedFormatKey"].(string)
		i := strings.Index(format, "#@")
		if i < 0 {
			continue
		}
		rest := format[i+2:]
		j := strings.Index(rest, "@")
		if j < 0 {
			continue
		}
		vars, _ := d[rest[:j]].(map[string]any)
		forms := map[string]string{}
		for _, c := range PluralCategories {
			if s, ok := vars[c].(string); ok {
				forms[c] = s
			}
		}
		out[key] = forms
	}
	return out, nil
}
