// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The spoken area: what the voice says aloud (a permission request, «speak now», the test phrase…) and the
// words it understands in an answer («yes», «cancel», «always», the numbers of an option). It follows the
// voice's language, not the interface's, so it has its own list of languages: source/spoken.en.arb names
// them, in order, in "@@x-languages", and each one has its file, source/spoken.<lang>.arb.
//
// The rule for a missing phrase is one, and the generator applies it, so no app repeats it:
//
//   - English and Spanish, the interface's languages, have every phrase; a missing one is a problem.
//   - Another voice language may lack a phrase. Its table then holds the phrase's x-fallback, or the English
//     when the phrase has none.
//   - A language code that is not a voice language gets the fallback table: every phrase's x-fallback or
//     English.
//
// The words are not texts: each file holds its language's in "@@x-words" (affirmative, negative and always
// lists, and the words of the numbers 1 to 5), lowercase, as the apps compare them with what was heard. A voice
// language without words, and a code that is not a voice language, hear the English words first, the table's
// fallbackWords: the same rule as for a phrase, applied here too.

const (
	// SpokenArea is the area of the voice: source/spoken.<lang>.arb.
	SpokenArea = "spoken"
	// SpokenKeyPrefix starts every key of the spoken area, and no other.
	SpokenKeyPrefix = "spoken_"
	// SpokenFile is the name of the generated table, the same for every target.
	SpokenFile = "spoken.json"
	// SpokenMaxNumber is the highest number the words name: the options of a question read aloud.
	SpokenMaxNumber = 5
)

// SpokenWordKinds are the lists of words of a language, in the order the apps test them.
var SpokenWordKinds = []string{"affirmative", "negative", "always"}

// Spoken is the spoken area as read from the source.
type Spoken struct {
	// Languages are the voice's languages, in the order of "@@x-languages": the order the apps test the
	// words of the languages other than the voice's.
	Languages []string
	// Entries are the phrases, in key order, with their text in each language that has it.
	Entries []*Entry
	// Words are each language's words, for the languages that have them.
	Words map[string]*SpokenWords
}

// SpokenWords are a language's words: one list per kind and the words of each number.
type SpokenWords struct {
	Lists   map[string][]string
	Numbers map[int][]string
}

// AllEntries lists the interface keys, then the spoken ones: every key whose text a person reads or hears,
// which the rules of keys, the glossary and the same-text report read.
func (c *Catalog) AllEntries() []*Entry {
	if c.Spoken == nil {
		return c.Entries
	}
	return append(append([]*Entry(nil), c.Entries...), c.Spoken.Entries...)
}

// readSpoken reads the spoken area's files into the catalog. where holds the interface keys already read,
// for the rule of a key written once in the whole catalog.
func readSpoken(cat *Catalog, files map[string]*arbFile, where map[string]string) Problems {
	var probs Problems
	add := func(file, key, format string, args ...any) {
		probs = append(probs, Problem{File: file, Key: key, Msg: fmt.Sprintf(format, args...)})
	}
	if len(files) == 0 {
		return nil // a catalog without a voice, such as a test's; the repository's must have one (LoadRepo)
	}
	sp := &Spoken{Words: map[string]*SpokenWords{}}
	cat.Spoken = sp
	tmpl := files[Template]
	if tmpl == nil {
		add(FileName(SpokenArea, Template), "", "missing: the voice's phrases are written in English first, with the list of the voice's languages")
		return probs
	}
	// The languages, from the template.
	for _, m := range tmpl.fileMeta {
		if m.Name != "@@x-languages" {
			continue
		}
		if err := json.Unmarshal(m.Raw, &sp.Languages); err != nil {
			add(tmpl.name, "", "@@x-languages must be a list of language codes")
		}
	}
	if sp.Languages == nil {
		add(tmpl.name, "", "the template needs \"@@x-languages\": the voice's languages, in the order the apps test their words")
	}
	seen := map[string]bool{}
	for _, l := range sp.Languages {
		switch {
		case !langRe.MatchString(l):
			add(tmpl.name, "", "@@x-languages: %q is not a language code (two or three lowercase letters)", l)
		case seen[l]:
			add(tmpl.name, "", "@@x-languages names %q twice", l)
		case files[l] == nil:
			add(FileName(SpokenArea, l), "", "missing: every language of @@x-languages has its file")
		}
		seen[l] = true
	}
	for _, l := range cat.Languages {
		if !seen[l] {
			add(tmpl.name, "", "@@x-languages lacks %q: every language of the interface is a language of the voice", l)
		}
	}
	for _, l := range sortedKeys(files) {
		f := files[l]
		if !seen[l] && len(sp.Languages) > 0 {
			add(f.name, "", "%q is not in @@x-languages of %s: add it there, in its place", l, tmpl.name)
		}
		for _, m := range f.fileMeta {
			switch {
			case m.Name == "@@x-words":
				w, wp := readWords(f.name, m.Raw)
				probs = append(probs, wp...)
				if w != nil {
					sp.Words[l] = w
				}
			case m.Name == "@@x-languages" && l == Template:
			case m.Name == "@@x-languages":
				add(f.name, "", "@@x-languages goes only in %s", tmpl.name)
			default:
				add(f.name, "", "unknown field %q: the voice's files have @@x-languages (the template) and @@x-words", m.Name)
			}
		}
	}
	for _, l := range cat.Languages {
		if files[l] != nil && sp.Words[l] == nil {
			add(FileName(SpokenArea, l), "", "missing \"@@x-words\": every language of the interface has the words the voice understands")
		}
	}
	probs = append(probs, checkNumbers(sp)...)

	// The phrases, in the template's order (sorted), with their text in each language.
	langs := append([]string{Template}, sp.Languages...)
	langs = uniq(langs)
	for _, key := range tmpl.order {
		if prev, ok := where[key]; ok {
			add(tmpl.name, key, "the key is also in %s: a key is written once in the whole catalog", prev)
			continue
		}
		where[key] = tmpl.name
		if !strings.HasPrefix(key, SpokenKeyPrefix) {
			add(tmpl.name, key, "a key of the voice starts with %s", SpokenKeyPrefix)
		}
		e := &Entry{Key: key, Area: SpokenArea, Text: map[string]string{Template: tmpl.texts[key]}, Nodes: map[string][]Node{}}
		probs = append(probs, readMeta(tmpl.name, e, tmpl.meta[key], cat.Platforms)...)
		for _, l := range langs[1:] {
			f := files[l]
			if f == nil {
				continue
			}
			if t, ok := f.texts[key]; ok {
				e.Text[l] = t
			} else if contains(cat.Languages, l) {
				add(f.name, key, "missing: a language of the interface has every phrase of %s", tmpl.name)
			}
		}
		sp.Entries = append(sp.Entries, e)
	}
	for _, l := range sortedKeys(files) {
		f := files[l]
		for _, key := range f.order {
			if _, ok := tmpl.texts[key]; !ok {
				add(f.name, key, "not in %s: a translation has only keys of the template", tmpl.name)
			}
		}
	}
	for _, e := range sp.Entries {
		probs = append(probs, checkMessages(e, langs)...)
		probs = append(probs, checkSpokenPlain(e, langs)...)
	}
	return probs
}

// checkSpokenPlain checks that each text of a phrase, and its x-fallback, has only literal text and {name}
// arguments: the apps fill a phrase by name, and nobody hears a plural form chosen for them.
func checkSpokenPlain(e *Entry, langs []string) Problems {
	var probs Problems
	plain := func(file, what string, nodes []Node) {
		for _, n := range nodes {
			if n.Kind != TextNode && n.Kind != ArgNode {
				probs = append(probs, Problem{File: file, Key: e.Key, Msg: what + " has only literal text and {name} arguments: no plurals"})
				return
			}
		}
		if strings.ContainsAny(Literal(nodes), "{}") {
			probs = append(probs, Problem{File: file, Key: e.Key, Msg: what + " has no literal braces: the apps read every brace as an argument"})
		}
	}
	for _, l := range langs {
		if nodes, ok := e.Nodes[l]; ok {
			plain(FileName(SpokenArea, l), "a phrase of the voice", nodes)
		}
	}
	if e.Fallback != "" {
		file := FileName(SpokenArea, Template)
		nodes, err := ParseMessage(e.Fallback)
		if err != nil {
			probs = append(probs, Problem{File: file, Key: e.Key, Msg: fmt.Sprintf("x-fallback: invalid message: %v", err)})
			return probs
		}
		plain(file, "x-fallback", nodes)
		used := map[string]bool{}
		argUses(nodes, func(name string) { used[name] = true }, func(name string) { used[name] = true })
		for _, p := range e.Placeholders {
			if !used[p.Name] {
				probs = append(probs, Problem{File: file, Key: e.Key, Msg: fmt.Sprintf("x-fallback does not use the placeholder {%s}", p.Name)})
			}
			delete(used, p.Name)
		}
		for _, name := range sortedKeys(used) {
			probs = append(probs, Problem{File: file, Key: e.Key, Msg: fmt.Sprintf("x-fallback: {%s} is not a placeholder of the key", name)})
		}
	}
	return probs
}

// readWords reads a file's "@@x-words" strictly.
func readWords(file string, raw json.RawMessage) (*SpokenWords, Problems) {
	var probs Problems
	add := func(format string, args ...any) {
		probs = append(probs, Problem{File: file, Msg: "@@x-words: " + fmt.Sprintf(format, args...)})
	}
	var w struct {
		Affirmative, Negative, Always []string
		Numbers                       map[string][]string
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&w); err != nil {
		add("an object with affirmative, negative, always (lists of words) and numbers (\"1\" to \"%d\", each a list): %v", SpokenMaxNumber, err)
		return nil, probs
	}
	out := &SpokenWords{Lists: map[string][]string{"affirmative": w.Affirmative, "negative": w.Negative, "always": w.Always}, Numbers: map[int][]string{}}
	word := func(where, s string, seen map[string]bool) {
		switch {
		case s == "" || strings.TrimSpace(s) != s || strings.Contains(s, "  "):
			add("%s: %q: a word or phrase without surrounding or double spaces", where, s)
		case strings.ToLower(s) != s:
			add("%s: %q is not lowercase: the apps compare what was heard in lowercase", where, s)
		case seen[s]:
			add("%s: %q is written twice", where, s)
		}
		seen[s] = true
	}
	for _, kind := range SpokenWordKinds {
		if len(out.Lists[kind]) == 0 {
			add("%s is missing or empty", kind)
		}
		seen := map[string]bool{}
		for _, s := range out.Lists[kind] {
			word(kind, s, seen)
		}
	}
	for _, k := range sortedKeys(w.Numbers) {
		n, err := strconv.Atoi(k)
		if err != nil || n < 1 || n > SpokenMaxNumber || strconv.Itoa(n) != k {
			add("numbers: %q is not a number from 1 to %d", k, SpokenMaxNumber)
			continue
		}
		seen := map[string]bool{}
		for _, s := range w.Numbers[k] {
			word("numbers "+k, s, seen)
		}
		out.Numbers[n] = w.Numbers[k]
	}
	return out, probs
}

// checkNumbers checks that a word names the same number in every language: the apps read a number in any
// language, so one word is one number.
func checkNumbers(sp *Spoken) Problems {
	var probs Problems
	first := map[string]string{} // word → language that names it first
	num := map[string]int{}
	for _, l := range sortedKeys(sp.Words) {
		w := sp.Words[l]
		for n := 1; n <= SpokenMaxNumber; n++ {
			for _, s := range w.Numbers[n] {
				if prev, ok := num[s]; ok && prev != n {
					probs = append(probs, Problem{File: FileName(SpokenArea, l), Msg: fmt.Sprintf("@@x-words: %q is %d here and %d in %s: a word names one number in every language", s, n, prev, FileName(SpokenArea, first[s]))})
					continue
				}
				if _, ok := num[s]; !ok {
					num[s], first[s] = n, l
				}
			}
		}
	}
	return probs
}

// SpokenText is a phrase as a language speaks it, after the rule for a missing phrase: the language's own
// text, else the x-fallback, else the English. A language that is not a voice language speaks the
// fallback.
func (sp *Spoken) SpokenText(e *Entry, lang string) string {
	if contains(sp.Languages, lang) {
		if t, ok := e.Text[lang]; ok {
			return t
		}
	}
	if e.Fallback != "" {
		return e.Fallback
	}
	return e.Text[Template]
}

// NumberWords are the words of every language and the number each names, sorted by word.
func (sp *Spoken) NumberWords() map[string]int {
	out := map[string]int{}
	for _, w := range sp.Words {
		for n, list := range w.Numbers {
			for _, s := range list {
				out[s] = n
			}
		}
	}
	return out
}

// GenerateSpoken writes a target's spoken table, spoken.json, the same for every target but for the
// phrases x-platforms leaves out:
//
//	{
//	  "languages": ["bg", …],                       // the voice's languages, in order
//	  "fallback": {"spoken_…": "…"},                // what any other code speaks
//	  "texts": {"bg": {"spoken_…": "…"}, …},         // every phrase in every voice language
//	  "fallbackWords": {"affirmative": […], …},     // what a language without words, or any other code, hears
//	  "words": {"bg": {"affirmative": […], "negative": […], "always": […]}, …},
//	  "numbers": {"one": 1, …}                      // every language's words of the numbers
//	}
//
// A phrase is a template with {name} for an argument, which the apps fill by name. The tables are
// complete: the rule for a missing phrase is applied here, once.
func GenerateSpoken(cat *Catalog, probs Problems, target string) (Output, error) {
	if len(probs) > 0 {
		return nil, probs
	}
	t, ok := LookupTarget(target)
	if !ok {
		return nil, fmt.Errorf("texts: unknown target %q", target)
	}
	sp := cat.Spoken
	if sp == nil {
		return nil, fmt.Errorf("texts: the catalog has no %s area", SpokenArea)
	}
	var entries []*Entry
	for _, e := range sp.Entries {
		for _, p := range t.Platforms {
			if e.For(p) {
				entries = append(entries, e)
				break
			}
		}
	}
	var b bytes.Buffer
	table := func(indent string, text func(*Entry) string) {
		b.WriteString("{")
		for i, e := range entries {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "\n%s  %s: %s", indent, jsonString(e.Key), jsonString(text(e)))
		}
		b.WriteString("\n" + indent + "}")
	}
	list := func(items []string) string {
		quoted := make([]string, len(items))
		for i, s := range items {
			quoted[i] = jsonString(s)
		}
		return "[" + strings.Join(quoted, ", ") + "]"
	}
	b.WriteString("{\n  \"languages\": " + list(sp.Languages) + ",\n  \"fallback\": ")
	table("  ", func(e *Entry) string { return sp.SpokenText(e, "") })
	b.WriteString(",\n  \"texts\": {")
	for i, l := range sp.Languages {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n    %s: ", jsonString(l))
		table("    ", func(e *Entry) string { return sp.SpokenText(e, l) })
	}
	words := func(w *SpokenWords) {
		b.WriteString("{")
		for i, kind := range SpokenWordKinds {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s: %s", jsonString(kind), list(w.Lists[kind]))
		}
		b.WriteString("}")
	}
	b.WriteString("\n  },\n  \"fallbackWords\": ")
	if w := sp.Words[Template]; w != nil {
		words(w)
	} else {
		words(&SpokenWords{Lists: map[string][]string{}})
	}
	b.WriteString(",\n  \"words\": {")
	first := true
	for _, l := range sp.Languages {
		w := sp.Words[l]
		if w == nil {
			continue
		}
		if !first {
			b.WriteString(",")
		}
		first = false
		fmt.Fprintf(&b, "\n    %s: ", jsonString(l))
		words(w)
	}
	b.WriteString("\n  },\n  \"numbers\": {")
	nums := sp.NumberWords()
	numberWords := sortedKeys(nums)
	sort.Strings(numberWords)
	for i, s := range numberWords {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n    %s: %d", jsonString(s), nums[s])
	}
	b.WriteString("\n  }\n}\n")
	return Output{SpokenFile: b.Bytes()}, nil
}

func uniq(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range items {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
