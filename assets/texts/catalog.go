// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package texts reads the single catalog of KoeCode's interface texts (source/), checks it against its
// rules and generates each app's tables from it: the Apple app's .strings and .stringsdict, the Android
// app's strings.xml and the desktop app's JSON.
//
// The catalog is ARB (JSON with ICU MessageFormat), one file per area and language
// (source/<area>.<lang>.arb), English being the template, plus source/glossary.json. The platforms a key
// may be limited to are the guide's (assets/guide/source/index.json). The README next to this file
// documents the format and every rule.
package texts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Paths relative to the root of the repository.
const (
	// SourceDir is the catalog.
	SourceDir = "assets/texts/source"
	// GuideIndex is the guide's index, whose platforms are the ones x-platforms may name.
	GuideIndex = "assets/guide/source/index.json"
	// GlossaryFile is the glossary, inside the source folder.
	GlossaryFile = "glossary.json"
	// Template is the language every key is written in first, with its metadata.
	Template = "en"
)

// Areas are the catalog's areas, one file per language each. A key's area is where it is written; the
// cli area is exclusive to the terminal.
var Areas = []string{
	"common", "sessions", "chat", "plans", "pairing", "engines", "settings", "voice", "files", "git",
	"knowledge", "tasks", "processes", "account", "notifications", "onboarding", "watch", "system", "cli",
}

// Placeholder types.
const (
	TypeString = "string"
	TypeInt    = "int"
)

// Placeholder is a declared argument of a key, in the order of its declaration: the order the apps pass
// the arguments in.
type Placeholder struct {
	Name        string
	Type        string
	Description string
}

// Entry is a key of the catalog with its texts and metadata.
type Entry struct {
	Key  string
	Area string
	// Text is the message in each language, and Nodes the same parsed.
	Text  map[string]string
	Nodes map[string][]Node
	// Metadata, from the template's @key.
	Description     string
	Placeholders    []Placeholder
	Platforms       []string // nil: every platform
	PlatformsReason string
	AppleKey        string // the key's name in Apple's tables when it is not Key
	// SameTextReason says why the key is a piece apart from the other keys with its English text
	// (SameTextGroups).
	SameTextReason string
	// LocKey is the key's x-loc-key: who sends its name in an APNs alert's loc-key, which iOS looks up in the
	// Apple app's table, so that the key is used with no code naming it (usage.go).
	LocKey string
	// Fallback is a spoken key's x-fallback: what a voice language without the phrase says instead of the
	// English (spoken.go).
	Fallback string
}

// Placeholder finds a declared argument by name.
func (e *Entry) Placeholder(name string) (Placeholder, int, bool) {
	for i, p := range e.Placeholders {
		if p.Name == name {
			return p, i, true
		}
	}
	return Placeholder{}, -1, false
}

// For tells whether the key reaches a platform.
func (e *Entry) For(platform string) bool {
	return e.Platforms == nil || contains(e.Platforms, platform)
}

// Catalog is the catalog as read from a source folder.
type Catalog struct {
	// Languages are the catalog's languages, the template first and the rest in alphabetical order.
	Languages []string
	// Platforms are the platform ids of the guide's index.
	Platforms []string
	// Entries are every key, in key order.
	Entries  []*Entry
	Glossary *Glossary
	// Engine are the engine's translations by code (source/engine.<lang>.arb), and EngineCodes the codes
	// of texts.yaml once CheckEngine has run.
	Engine      map[string]*EngineText
	EngineCodes []EngineCode
	engineLangs map[string]bool
	// Spoken is the area of the phrases the voice says and the words it understands, in the voice's
	// languages (spoken.go). Its keys are not in Entries: they reach no interface table.
	Spoken *Spoken
	byKey  map[string]*Entry
}

// Entry finds a key.
func (c *Catalog) Entry(key string) *Entry { return c.byKey[key] }

// Problem is a broken rule, with the file and the key it is about.
type Problem struct {
	File string // relative to the source folder
	Key  string
	Msg  string
}

func (p Problem) String() string {
	var b strings.Builder
	if p.File != "" {
		b.WriteString("source/" + p.File + ": ")
	}
	if p.Key != "" {
		b.WriteString(p.Key + ": ")
	}
	b.WriteString(p.Msg)
	return b.String()
}

// Problems is a list of broken rules; as an error it prints one per line.
type Problems []Problem

func (ps Problems) Error() string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n")
}

var (
	keyRe = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	// placeholderRe is the form of a placeholder's name: the argument's label in the Swift accessor.
	placeholderRe = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	langRe        = regexp.MustCompile(`^[a-z]{2,3}$`)
	fileRe        = regexp.MustCompile(`^([a-z_]+)\.([a-z]+)\.arb$`)
)

// IsKey tells whether a name is a valid key: snake_case, starting with a letter.
func IsKey(s string) bool { return keyRe.MatchString(s) }

// LoadPlatforms reads the platform ids of the guide's index. It reads only them: the index's own rules are
// the guide's.
func LoadPlatforms(indexFile string) ([]string, error) {
	raw, err := os.ReadFile(indexFile)
	if err != nil {
		return nil, fmt.Errorf("texts: reading the platforms: %w", err)
	}
	var ix struct {
		Platforms []struct {
			ID string `json:"id"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal(raw, &ix); err != nil {
		return nil, fmt.Errorf("texts: %s: %w", indexFile, err)
	}
	var ids []string
	for _, p := range ix.Platforms {
		ids = append(ids, p.ID)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("texts: %s has no platforms", indexFile)
	}
	return ids, nil
}

// FindRepo walks up from a folder to the root of the repository: the first folder holding the catalog.
func FindRepo(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(SourceDir))); err == nil && st.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("texts: no %s above the current folder; pass -repo", SourceDir)
		}
		dir = parent
	}
}

// LoadRepo reads the catalog of a repository with the guide's platforms, and checks the engine's texts
// against the repository's texts.yaml (EngineSchema).
func LoadRepo(repo string) (*Catalog, Problems, error) {
	return LoadRepoSchema(repo, "")
}

// LoadRepoSchema is LoadRepo with the engine's codes read from another texts.yaml; "" is the
// repository's.
func LoadRepoSchema(repo, schema string) (*Catalog, Problems, error) {
	platforms, err := LoadPlatforms(filepath.Join(repo, filepath.FromSlash(GuideIndex)))
	if err != nil {
		return nil, nil, err
	}
	if schema == "" {
		schema = filepath.Join(repo, filepath.FromSlash(EngineSchema))
	}
	codes, err := LoadEngineCodes(schema)
	if err != nil {
		return nil, nil, err
	}
	cat, probs, err := Load(os.DirFS(filepath.Join(repo, filepath.FromSlash(SourceDir))), platforms)
	if err != nil {
		return nil, nil, err
	}
	if cat.Spoken == nil {
		probs = append(probs, Problem{File: FileName(SpokenArea, Template), Msg: "missing: the repository's catalog has the voice's phrases"})
	}
	return cat, append(probs, cat.CheckEngine(codes)...), nil
}

// member is a member of a JSON object, in the order written.
type member struct {
	Name string
	Raw  json.RawMessage
}

// readObject reads a JSON object keeping the order of its members.
func readObject(raw []byte) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("not a JSON object")
	}
	var out []member
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, member{Name: name, Raw: v})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("content after the JSON object")
	}
	return out, nil
}

// file is a source file once read: its texts and, in the template, its metadata.
type arbFile struct {
	name, area, lang string
	texts            map[string]string
	order            []string
	meta             map[string][]member
	// fileMeta are the file's own @@x- fields, which only the spoken area has (spoken.go).
	fileMeta []member
}

// Load reads a source folder strictly and checks every rule of the catalog: what it returns as problems.
// The error is for a folder that cannot be read. A catalog with problems must not be generated.
func Load(fsys fs.FS, platforms []string) (*Catalog, Problems, error) {
	cat := &Catalog{Platforms: platforms, byKey: map[string]*Entry{}, Engine: map[string]*EngineText{}, engineLangs: map[string]bool{}}
	var probs Problems
	add := func(file, key, format string, args ...any) {
		probs = append(probs, Problem{File: file, Key: key, Msg: fmt.Sprintf(format, args...)})
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, nil, fmt.Errorf("texts: reading the source: %w", err)
	}
	files := map[string]map[string]*arbFile{} // area → lang → file
	spoken := map[string]*arbFile{}           // lang → file of the spoken area
	langs := map[string]bool{}
	var glossaryRaw []byte
	for _, d := range entries {
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if d.IsDir() {
			add(name, "", "the source holds only <area>.<lang>.arb files and %s, not folders", GlossaryFile)
			continue
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, nil, fmt.Errorf("texts: reading %s: %w", name, err)
		}
		if name == GlossaryFile {
			glossaryRaw = data
			continue
		}
		m := fileRe.FindStringSubmatch(name)
		if m == nil {
			add(name, "", "unexpected file: the source holds only <area>.<lang>.arb files and %s", GlossaryFile)
			continue
		}
		area, lang := m[1], m[2]
		if area == EngineArea && langRe.MatchString(lang) {
			f, fp := readARB(name, area, lang, data)
			probs = append(probs, fp...)
			if f != nil {
				probs = append(probs, readEngineFile(cat, f)...)
			}
			continue
		}
		if area == SpokenArea && langRe.MatchString(lang) {
			f, fp := readARB(name, area, lang, data)
			probs = append(probs, fp...)
			if f != nil {
				spoken[lang] = f
			}
			continue
		}
		if !contains(Areas, area) {
			add(name, "", "unknown area %q: the areas are %s, and %s for the voice", area, strings.Join(Areas, ", "), SpokenArea)
			continue
		}
		if !langRe.MatchString(lang) {
			add(name, "", "%q is not a language code (two or three lowercase letters)", lang)
			continue
		}
		f, fp := readARB(name, area, lang, data)
		probs = append(probs, fp...)
		if f == nil {
			continue
		}
		for _, m := range f.fileMeta {
			add(name, "", "unknown field %q: only the %s area has fields of its own", m.Name, SpokenArea)
		}
		if files[area] == nil {
			files[area] = map[string]*arbFile{}
		}
		files[area][lang] = f
		langs[lang] = true
	}
	if !langs[Template] {
		add("", "", "the catalog has no %s file: English is the template", Template)
	}
	cat.Languages = append(cat.Languages, Template)
	var others []string
	for l := range langs {
		if l != Template {
			others = append(others, l)
		}
	}
	sort.Strings(others)
	cat.Languages = append(cat.Languages, others...)

	areaNames := make([]string, 0, len(files))
	for a := range files {
		areaNames = append(areaNames, a)
	}
	sort.Strings(areaNames)
	where := map[string]string{} // key → file of the template that has it
	for _, area := range areaNames {
		byLang := files[area]
		for _, l := range cat.Languages {
			if byLang[l] == nil && langs[l] {
				add(area+"."+l+".arb", "", "missing: every area has a file in every language of the catalog")
			}
		}
		tmpl := byLang[Template]
		if tmpl == nil {
			continue
		}
		for _, key := range tmpl.order {
			if prev, ok := where[key]; ok {
				add(tmpl.name, key, "the key is also in %s: a key is written once in the whole catalog", prev)
				continue
			}
			where[key] = tmpl.name
			if strings.HasPrefix(key, EngineKeyPrefix) {
				add(tmpl.name, key, "the prefix %s is the engine's: its texts go in %s, keyed by their code", EngineKeyPrefix, EngineFileName("<lang>"))
			}
			if strings.HasPrefix(key, SpokenKeyPrefix) {
				add(tmpl.name, key, "the prefix %s is the voice's: its phrases go in %s", SpokenKeyPrefix, FileName(SpokenArea, "<lang>"))
			}
			e := &Entry{Key: key, Area: area, Text: map[string]string{}, Nodes: map[string][]Node{}}
			e.Text[Template] = tmpl.texts[key]
			probs = append(probs, readMeta(tmpl.name, e, tmpl.meta[key], platforms)...)
			if area == "cli" {
				if e.Platforms != nil {
					add(tmpl.name, key, "terminal messages cannot target app platforms")
				}
				e.Platforms = []string{"cli"}
			}
			for _, l := range cat.Languages[1:] {
				if f := byLang[l]; f != nil {
					if t, ok := f.texts[key]; ok {
						e.Text[l] = t
					} else {
						add(f.name, key, "missing: the file has exactly the keys of %s", tmpl.name)
					}
				}
			}
			cat.Entries = append(cat.Entries, e)
			cat.byKey[key] = e
		}
		for _, l := range cat.Languages[1:] {
			if f := byLang[l]; f != nil {
				for _, key := range f.order {
					if _, ok := tmpl.texts[key]; !ok {
						add(f.name, key, "not in %s: a translation has exactly the template's keys", tmpl.name)
					}
				}
			}
		}
	}
	sort.Slice(cat.Entries, func(i, j int) bool { return cat.Entries[i].Key < cat.Entries[j].Key })
	for _, e := range cat.Entries {
		probs = append(probs, checkMessages(e, cat.Languages)...)
	}
	probs = append(probs, readSpoken(cat, spoken, where)...)
	if glossaryRaw == nil {
		add(GlossaryFile, "", "missing")
	} else {
		g, gp := readGlossary(glossaryRaw, cat.Languages)
		cat.Glossary = g
		probs = append(probs, gp...)
		probs = append(probs, checkGlossaryExceptions(cat)...)
		probs = append(probs, checkGlossary(cat)...)
	}
	probs = append(probs, checkSameTextReasons(cat)...)
	return cat, probs, nil
}

// FileName is the source file of an area in a language.
func FileName(area, lang string) string { return area + "." + lang + ".arb" }

// readARB reads a file strictly: @@locale first and matching its name, every key in snake_case and in
// order, each @key right after its key and only in the template.
func readARB(name, area, lang string, data []byte) (*arbFile, Problems) {
	var probs Problems
	add := func(key, format string, args ...any) {
		probs = append(probs, Problem{File: name, Key: key, Msg: fmt.Sprintf(format, args...)})
	}
	members, err := readObject(data)
	if err != nil {
		add("", "not a valid JSON object: %v", err)
		return nil, probs
	}
	f := &arbFile{name: name, area: area, lang: lang, texts: map[string]string{}, meta: map[string][]member{}}
	if len(members) == 0 || members[0].Name != "@@locale" {
		add("", "the file must start with \"@@locale\": %q", lang)
	}
	seen := map[string]bool{}
	prev := ""
	for i, m := range members {
		if seen[m.Name] {
			add(strings.TrimPrefix(m.Name, "@"), "%q is written twice in the file", m.Name)
			continue
		}
		seen[m.Name] = true
		switch {
		case m.Name == "@@locale":
			var loc string
			if err := json.Unmarshal(m.Raw, &loc); err != nil || loc != lang {
				add("", "\"@@locale\" must be %q, the language of the file name", lang)
			}
			if i != 0 {
				add("", "\"@@locale\" must be the first member")
			}
		case strings.HasPrefix(m.Name, "@@x-"):
			f.fileMeta = append(f.fileMeta, m)
		case strings.HasPrefix(m.Name, "@@"):
			add("", "unknown field %q", m.Name)
		case strings.HasPrefix(m.Name, "@"):
			key := m.Name[1:]
			if lang != Template {
				add(key, "metadata (%s) goes only in the %s file: a translation holds only texts", m.Name, Template)
				continue
			}
			if _, ok := f.texts[key]; !ok {
				add(key, "%s has no text: metadata follows its key", m.Name)
				continue
			}
			if i == 0 || members[i-1].Name != key {
				add(key, "%s must come right after its key", m.Name)
			}
			obj, err := readObject(m.Raw)
			if err != nil {
				add(key, "%s must be a JSON object: %v", m.Name, err)
				continue
			}
			f.meta[key] = obj
		default:
			if !IsKey(m.Name) {
				add(m.Name, "keys are snake_case: lowercase letters, digits and single underscores, starting with a letter")
			}
			var t string
			if err := json.Unmarshal(m.Raw, &t); err != nil {
				add(m.Name, "the text must be a JSON string")
				continue
			}
			if t == "" {
				add(m.Name, "the text is empty")
			}
			if prev != "" && m.Name <= prev {
				add(m.Name, "out of order: the file is sorted by key, and it comes after %q", prev)
			}
			prev = m.Name
			f.texts[m.Name] = t
			f.order = append(f.order, m.Name)
		}
	}
	return f, probs
}

// readMeta reads a key's @key strictly into the entry.
func readMeta(file string, e *Entry, meta []member, platforms []string) Problems {
	var probs Problems
	add := func(format string, args ...any) {
		probs = append(probs, Problem{File: file, Key: e.Key, Msg: fmt.Sprintf(format, args...)})
	}
	str := func(m member) (string, bool) {
		var s string
		if err := json.Unmarshal(m.Raw, &s); err != nil || strings.TrimSpace(s) == "" {
			add("%s must be a non-empty string", m.Name)
			return "", false
		}
		return s, true
	}
	hasPlatforms := false
	for _, m := range meta {
		switch m.Name {
		case "description":
			e.Description, _ = str(m)
		case "x-platforms-reason":
			e.PlatformsReason, _ = str(m)
		case "x-apple-key":
			e.AppleKey, _ = str(m)
		case "x-same-text-reason":
			e.SameTextReason, _ = str(m)
		case "x-loc-key":
			e.LocKey, _ = str(m)
		case "x-fallback":
			e.Fallback, _ = str(m)
			if e.Area != SpokenArea {
				add("x-fallback is only for a phrase of the %s area", SpokenArea)
			}
		case "x-platforms":
			hasPlatforms = true
			var ids []string
			if err := json.Unmarshal(m.Raw, &ids); err != nil {
				add("x-platforms must be a list of platform ids")
				continue
			}
			if len(ids) == 0 {
				add("x-platforms is empty: leave it out for every platform, or name some")
			}
			seen := map[string]bool{}
			for _, id := range ids {
				if seen[id] {
					add("x-platforms names %q twice", id)
				}
				seen[id] = true
				if !contains(platforms, id) {
					add("x-platforms: unknown platform %q (the platforms are the guide's: %s)", id, strings.Join(platforms, ", "))
				}
			}
			e.Platforms = ids
			if e.Platforms == nil {
				e.Platforms = []string{}
			}
		case "placeholders":
			obj, err := readObject(m.Raw)
			if err != nil {
				add("placeholders must be a JSON object: %v", err)
				continue
			}
			seen := map[string]bool{}
			for _, pm := range obj {
				if seen[pm.Name] {
					add("the placeholder %q is declared twice", pm.Name)
					continue
				}
				seen[pm.Name] = true
				var decl struct {
					Type        string `json:"type"`
					Description string `json:"description"`
					Example     string `json:"example"`
				}
				dec := json.NewDecoder(bytes.NewReader(pm.Raw))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&decl); err != nil {
					add("the placeholder %q: %v", pm.Name, err)
					continue
				}
				if !placeholderRe.MatchString(pm.Name) {
					add("the placeholder %q: placeholder names are lowerCamelCase (letters and digits, starting with a lowercase letter), the apps' argument labels", pm.Name)
				}
				if decl.Type != TypeString && decl.Type != TypeInt {
					add("the placeholder %q has an unknown type %q: the types are string and int", pm.Name, decl.Type)
				}
				e.Placeholders = append(e.Placeholders, Placeholder{Name: pm.Name, Type: decl.Type, Description: decl.Description})
			}
		default:
			add("unknown field %q in @%s", m.Name, e.Key)
		}
	}
	if hasPlatforms && e.PlatformsReason == "" {
		add("x-platforms needs x-platforms-reason: why no text common to every platform fits")
	}
	if !hasPlatforms && e.PlatformsReason != "" {
		add("x-platforms-reason without x-platforms")
	}
	if e.LocKey != "" && !e.For("ios") {
		add("x-loc-key is for a key iOS looks up from an APNs alert: x-platforms leaves iOS out")
	}
	if e.Area == "system" {
		if e.AppleKey == "" {
			add("a key of the system area is an Info.plist text: it needs x-apple-key, its Info.plist key")
		}
		for _, p := range e.Platforms {
			if p != "mac" && p != "ios" {
				add("a key of the system area is an Info.plist text of the Mac or iOS app: x-platforms names %q", p)
			}
		}
		if !hasPlatforms {
			add("a key of the system area is an Info.plist text of one app: it needs x-platforms (mac or ios)")
		}
	}
	return probs
}

// checkMessages parses every text of a key in the given languages and checks its arguments and plurals
// against the template.
func checkMessages(e *Entry, langs []string) Problems {
	var probs Problems
	tmplFile := FileName(e.Area, Template)
	for _, lang := range langs {
		text, ok := e.Text[lang]
		if !ok {
			continue
		}
		file := FileName(e.Area, lang)
		add := func(format string, args ...any) {
			probs = append(probs, Problem{File: file, Key: e.Key, Msg: fmt.Sprintf(format, args...)})
		}
		nodes, err := ParseMessage(text)
		if err != nil {
			add("invalid ICU message: %v", err)
			continue
		}
		e.Nodes[lang] = nodes
		used := map[string]bool{}
		plurals := 0
		argUses(nodes, func(name string) { used[name] = true }, func(name string) {
			used[name] = true
			plurals++
			if p, _, ok := e.Placeholder(name); ok && p.Type != TypeInt {
				add("{%s, plural} is over a %s placeholder: plurals are over an int", name, p.Type)
			}
		})
		if plurals > 1 {
			add("the text has %d plurals: a text has at most one", plurals)
		}
		if lang == Template {
			for _, name := range sortedKeys(used) {
				if _, _, ok := e.Placeholder(name); !ok {
					add("{%s} is not declared in placeholders of @%s", name, e.Key)
				}
			}
			for _, p := range e.Placeholders {
				if !used[p.Name] {
					add("the placeholder %q is declared but the text does not use it", p.Name)
				}
			}
			continue
		}
		for _, name := range sortedKeys(used) {
			if _, _, ok := e.Placeholder(name); !ok {
				add("{%s} is not a placeholder of the key in %s", name, tmplFile)
			}
		}
		for _, p := range e.Placeholders {
			if !used[p.Name] {
				add("the text does not use the placeholder {%s} of %s", p.Name, tmplFile)
			}
		}
	}
	return probs
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
