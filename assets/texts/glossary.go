// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// Glossary is source/glossary.json: per language, the terms the catalog does not use, each with the one it
// uses instead, the exceptions (a key whose text keeps a term, with the reason) and the notes that need
// context and that no check evaluates.
type Glossary struct {
	Languages map[string]GlossaryLanguage
}

// GlossaryLanguage is the glossary of a language.
type GlossaryLanguage struct {
	Terms      []GlossaryTerm      `json:"terms"`
	Exceptions []GlossaryException `json:"exceptions"`
	Notes      []GlossaryNote      `json:"notes"`
}

// GlossaryException lets one key keep one forbidden term, for the reason it gives: for example
// «configuración» where it names a configuration file and not the settings. The key is an interface key
// or an engine code; the exception is stale, and an error, once its text no longer has the term.
type GlossaryException struct {
	Key    string `json:"key"`
	Term   string `json:"term"`
	Reason string `json:"reason"`
}

// GlossaryTerm is a forbidden term and the preferred one. A term is a word or a few words, matched whole
// and without regard to case.
type GlossaryTerm struct {
	Forbidden string `json:"forbidden"`
	Preferred string `json:"preferred"`
}

// GlossaryNote is a rule that depends on context: the check does not evaluate it.
type GlossaryNote struct {
	Terms []string `json:"terms"`
	Note  string   `json:"note"`
}

// readGlossary reads glossary.json strictly.
func readGlossary(data []byte, langs []string) (*Glossary, Problems) {
	var probs Problems
	add := func(format string, args ...any) {
		probs = append(probs, Problem{File: GlossaryFile, Msg: fmt.Sprintf(format, args...)})
	}
	var m map[string]GlossaryLanguage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		add("%v", err)
		return &Glossary{}, probs
	}
	for _, lang := range sortedKeys(m) {
		if !contains(langs, lang) {
			add("%q is not a language of the catalog", lang)
		}
		seen := map[string]bool{}
		for _, t := range m[lang].Terms {
			if strings.TrimSpace(t.Forbidden) == "" || strings.TrimSpace(t.Preferred) == "" {
				add("%s: every term has forbidden and preferred", lang)
				continue
			}
			k := strings.ToLower(t.Forbidden)
			if seen[k] {
				add("%s: the term %q is written twice", lang, t.Forbidden)
			}
			seen[k] = true
		}
		excepted := map[string]bool{}
		for _, x := range m[lang].Exceptions {
			if strings.TrimSpace(x.Key) == "" || strings.TrimSpace(x.Term) == "" || strings.TrimSpace(x.Reason) == "" {
				add("%s: every exception has key, term and reason", lang)
				continue
			}
			if !seen[strings.ToLower(x.Term)] {
				add("%s: the exception for %s names %q, which is not a forbidden term of the language", lang, x.Key, x.Term)
			}
			id := x.Key + "\x00" + strings.ToLower(x.Term)
			if excepted[id] {
				add("%s: the exception for %s and %q is written twice", lang, x.Key, x.Term)
			}
			excepted[id] = true
		}
		for _, n := range m[lang].Notes {
			if len(n.Terms) == 0 || strings.TrimSpace(n.Note) == "" {
				add("%s: every note has terms and its note", lang)
			}
		}
	}
	return &Glossary{Languages: m}, probs
}

// Finding is an appearance of a forbidden term in a text.
type Finding struct {
	File, Key              string
	Term, Found, Preferred string
}

// problem is the finding as a broken rule of the catalog: «source/<file>: <key>: «found» → «preferred»: …».
func (f Finding) problem() Problem {
	return Problem{File: f.File, Key: f.Key, Msg: fmt.Sprintf("«%s» → «%s»: the glossary forbids «%s» (an exception goes in %s, with the key and its reason)", f.Found, f.Preferred, f.Term, GlossaryFile)}
}

// glossaryText is a text a person reads, as the glossary reads it: an interface key or an engine code in a
// language, with the file it is in.
type glossaryText struct {
	key, file, text string
}

// glossaryTexts lists every text of a language the glossary reads: each interface key, in key order, then
// each engine translation, in code order.
func glossaryTexts(cat *Catalog, lang string) []glossaryText {
	var out []glossaryText
	for _, e := range cat.AllEntries() {
		if nodes, ok := e.Nodes[lang]; ok {
			out = append(out, glossaryText{e.Key, FileName(e.Area, lang), strings.Join(literalText(nodes), " ")})
		}
	}
	for _, code := range sortedKeys(cat.Engine) {
		if nodes, ok := cat.Engine[code].Nodes[lang]; ok {
			out = append(out, glossaryText{code, EngineFileName(lang), strings.Join(literalText(nodes), " ")})
		}
	}
	return out
}

// checkGlossaryExceptions reads each exception against the catalog: its key must be an interface key or an
// engine code with a text in the language, and that text must still have the term.
func checkGlossaryExceptions(cat *Catalog) Problems {
	if cat.Glossary == nil {
		return nil
	}
	var probs Problems
	for _, lang := range sortedKeys(cat.Glossary.Languages) {
		texts := glossaryTexts(cat, lang)
		for _, x := range cat.Glossary.Languages[lang].Exceptions {
			found, has := false, false
			var files []string
			for _, gt := range texts {
				if gt.key != x.Key {
					continue
				}
				found = true
				files = append(files, "source/"+gt.file)
				if len(findTerm(gt.text, x.Term)) > 0 {
					has = true
				}
			}
			switch {
			case !found:
				probs = append(probs, Problem{File: GlossaryFile, Msg: fmt.Sprintf("%s: the exception names %s, which is neither a key of the catalog nor a code of %s", lang, x.Key, EngineFileName(lang))})
			case !has:
				probs = append(probs, Problem{File: GlossaryFile, Msg: fmt.Sprintf("%s: the exception for %s is stale: its text in %s no longer has «%s»; remove it", lang, x.Key, strings.Join(files, " and "), x.Term)})
			}
		}
	}
	return probs
}

// checkGlossary is the glossary as a rule: every finding is a problem.
func checkGlossary(cat *Catalog) Problems {
	var probs Problems
	for _, f := range glossaryFindings(cat) {
		probs = append(probs, f.problem())
	}
	return probs
}

// glossaryFindings lists every appearance of a forbidden term in what a person reads of the catalog, every
// interface key and every engine translation, less the exceptions: interface keys first, each part in key
// order.
func glossaryFindings(cat *Catalog) []Finding {
	if cat.Glossary == nil {
		return nil
	}
	var out []Finding
	for _, lang := range sortedKeys(cat.Glossary.Languages) {
		gl := cat.Glossary.Languages[lang]
		excepted := map[string]bool{}
		for _, x := range gl.Exceptions {
			excepted[x.Key+"\x00"+strings.ToLower(x.Term)] = true
		}
		for _, gt := range glossaryTexts(cat, lang) {
			for _, t := range gl.Terms {
				if excepted[gt.key+"\x00"+strings.ToLower(t.Forbidden)] {
					continue
				}
				for _, found := range findTerm(gt.text, t.Forbidden) {
					out = append(out, Finding{File: gt.file, Key: gt.key, Term: t.Forbidden, Found: found, Preferred: t.Preferred})
				}
			}
		}
	}
	return out
}

// findTerm returns each whole-word, case-insensitive appearance of a term in a text, as written there.
func findTerm(text, term string) []string {
	rs := []rune(text)
	lower := []rune(strings.ToLower(text))
	t := []rune(strings.ToLower(term))
	if len(lower) != len(rs) || len(t) == 0 {
		return nil
	}
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	var out []string
	for i := 0; i+len(t) <= len(lower); i++ {
		if string(lower[i:i+len(t)]) != string(t) {
			continue
		}
		if i > 0 && isWord(lower[i-1]) {
			continue
		}
		if end := i + len(t); end < len(lower) && isWord(lower[end]) {
			continue
		}
		out = append(out, string(rs[i:i+len(t)]))
	}
	return out
}
