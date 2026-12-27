// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// spokenFS is validFS with a small voice: English and Spanish complete, French without the test phrase,
// and Japanese without words.
func spokenFS() fstest.MapFS {
	fs := validFS()
	fs["spoken.en.arb"] = &fstest.MapFile{Data: []byte(`{
  "@@locale": "en",
  "@@x-languages": ["fr", "en", "es", "ja"],
  "@@x-words": {
    "affirmative": ["yes", "of course"],
    "negative": ["no"],
    "always": ["always"],
    "numbers": {"1": ["one"], "2": ["two"]}
  },
  "spoken_permission_read_detail": "I need permission to read {detail}.",
  "@spoken_permission_read_detail": {"placeholders": {"detail": {"type": "string"}}},
  "spoken_test_phrase": "Hello, this is a voice test in English.",
  "@spoken_test_phrase": {"x-fallback": "1, 2, 3."}
}`)}
	fs["spoken.es.arb"] = &fstest.MapFile{Data: []byte(`{
  "@@locale": "es",
  "@@x-words": {
    "affirmative": ["sí", "por supuesto"],
    "negative": ["no"],
    "always": ["siempre"],
    "numbers": {"1": ["uno"], "2": ["dos"]}
  },
  "spoken_permission_read_detail": "Necesito permiso para leer {detail}.",
  "spoken_test_phrase": "Hola, esta es una prueba de voz en español."
}`)}
	fs["spoken.fr.arb"] = &fstest.MapFile{Data: []byte(`{
  "@@locale": "fr",
  "@@x-words": {
    "affirmative": ["oui"],
    "negative": ["non"],
    "always": ["toujours"],
    "numbers": {"1": ["un"], "2": ["deux"]}
  },
  "spoken_permission_read_detail": "J'ai besoin de permission pour lire {detail}."
}`)}
	fs["spoken.ja.arb"] = &fstest.MapFile{Data: []byte(`{
  "@@locale": "ja",
  "spoken_test_phrase": "こんにちは、これは日本語の音声テストです。"
}`)}
	return fs
}

func TestSpokenValid(t *testing.T) {
	cat, probs := load(t, spokenFS())
	if len(probs) > 0 {
		t.Fatalf("unexpected problems:\n%v", probs)
	}
	sp := cat.Spoken
	if want := []string{"fr", "en", "es", "ja"}; !reflect.DeepEqual(sp.Languages, want) {
		t.Fatalf("languages %v, want %v", sp.Languages, want)
	}
	if len(sp.Entries) != 2 || len(cat.Entries) != 5 {
		t.Fatalf("got %d phrases and %d interface keys", len(sp.Entries), len(cat.Entries))
	}
	if got := cat.Languages; !reflect.DeepEqual(got, []string{"en", "es"}) {
		t.Fatalf("the voice's languages are not the interface's: got %v", got)
	}
}

// The voice's rules are the catalog's: each one broken inside the spoken area is a problem naming the file
// and the key.
func TestSpokenRules(t *testing.T) {
	cases := []struct {
		name, file, old, new, wantFile, key, words string
	}{
		{"marker differs", "spoken.fr.arb", "lire {detail}", "lire {fichier}", "spoken.fr.arb", "spoken_permission_read_detail", "{fichier} is not a placeholder"},
		{"marker missing", "spoken.es.arb", "leer {detail}", "leer", "spoken.es.arb", "spoken_permission_read_detail", "does not use the placeholder {detail}"},
		{"phrase missing in Spanish", "spoken.es.arb", `,
  "spoken_test_phrase": "Hola, esta es una prueba de voz en español."`, "", "spoken.es.arb", "spoken_test_phrase", "missing"},
		{"key not in the template", "spoken.fr.arb", `"spoken_permission_read_detail"`, `"spoken_permission_write_detail"`, "spoken.fr.arb", "spoken_permission_write_detail", "not in spoken.en.arb"},
		{"plural", "spoken.fr.arb", "lire {detail}", "lire {detail, plural, one {#} other {#}}", "spoken.fr.arb", "spoken_permission_read_detail", "no plurals"},
		{"unsorted", "spoken.en.arb", `"spoken_permission_read_detail": "I need`, `"spoken_z": "Z",
  "spoken_permission_read_detail": "I need`, "spoken.en.arb", "spoken_permission_read_detail", "out of order"},
		{"not snake_case", "spoken.en.arb", `"spoken_test_phrase": "Hello`, `"spoken_testPhrase": "Hello`, "spoken.en.arb", "spoken_testPhrase", "snake_case"},
		{"prefix", "spoken.en.arb", `"spoken_permission_read_detail": "I need`, `"permission_read_detail": "I need`, "spoken.en.arb", "permission_read_detail", "starts with spoken_"},
		{"fallback marker", "spoken.en.arb", `"x-fallback": "1, 2, 3."`, `"x-fallback": "1, 2, {three}."`, "spoken.en.arb", "spoken_test_phrase", "{three} is not a placeholder"},
		{"word not lowercase", "spoken.fr.arb", `["oui"]`, `["Oui"]`, "spoken.fr.arb", "", "not lowercase"},
		{"word twice", "spoken.fr.arb", `["non"]`, `["non", "non"]`, "spoken.fr.arb", "", "written twice"},
		{"no words in Spanish", "spoken.es.arb", `"@@x-words": {
    "affirmative": ["sí", "por supuesto"],
    "negative": ["no"],
    "always": ["siempre"],
    "numbers": {"1": ["uno"], "2": ["dos"]}
  },`, "", "spoken.es.arb", "", "missing \"@@x-words\""},
		{"a number in two languages", "spoken.fr.arb", `"2": ["deux"]`, `"2": ["deux", "one"]`, "spoken.fr.arb", "", "a word names one number"},
		{"number out of range", "spoken.fr.arb", `"2": ["deux"]`, `"6": ["six"]`, "spoken.fr.arb", "", "not a number from 1 to 5"},
		{"unknown field", "spoken.fr.arb", `"@@x-words"`, `"@@x-word"`, "spoken.fr.arb", "", "unknown field"},
		{"languages only in the template", "spoken.fr.arb", `"@@locale": "fr",`, `"@@locale": "fr", "@@x-languages": ["fr"],`, "spoken.fr.arb", "", "goes only in spoken.en.arb"},
		{"interface language not a voice language", "spoken.en.arb", `["fr", "en", "es", "ja"]`, `["fr", "en", "ja"]`, "spoken.en.arb", "", "lacks \"es\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expect(t, edit(t, spokenFS(), c.file, c.old, c.new), c.wantFile, c.key, c.words)
		})
	}
}

func TestSpokenUnknownLanguage(t *testing.T) {
	fs := spokenFS()
	fs["spoken.xx.arb"] = &fstest.MapFile{Data: []byte(`{"@@locale": "xx", "spoken_test_phrase": "X"}`)}
	expect(t, fs, "spoken.xx.arb", "", `"xx" is not in @@x-languages`)
	fs = spokenFS()
	delete(fs, "spoken.ja.arb")
	expect(t, fs, "spoken.ja.arb", "", "missing: every language of @@x-languages has its file")
}

func TestSpokenKeyOnceInTheCatalog(t *testing.T) {
	fs := edit(t, spokenFS(), "common.en.arb", `"cancel": "Cancel",`, `"cancel": "Cancel",
  "spoken_test_phrase": "Test",`)
	fs = edit(t, fs, "common.es.arb", `"cancel": "Cancelar",`, `"cancel": "Cancelar",
  "spoken_test_phrase": "Prueba",`)
	expect(t, fs, "common.en.arb", "spoken_test_phrase", "the prefix spoken_ is the voice's")
	expect(t, fs, "spoken.en.arb", "spoken_test_phrase", "the key is also in common.en.arb")
}

func TestSpokenGlossary(t *testing.T) {
	fs := edit(t, spokenFS(), "spoken.es.arb", "leer {detail}", "leer el fichero {detail}")
	expect(t, fs, "spoken.es.arb", "spoken_permission_read_detail", "the glossary forbids «fichero»")
}

func TestSpokenSameText(t *testing.T) {
	fs := edit(t, spokenFS(), "common.en.arb", `"tap_to_open": "Tap to open it.",`, `"listen_test": "Hello, this is a voice test in English.",
  "tap_to_open": "Tap to open it.",`)
	fs = edit(t, fs, "common.es.arb", `"tap_to_open": "Toca`, `"listen_test": "Hola.",
  "tap_to_open": "Toca`)
	cat, probs := load(t, fs)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	for _, g := range SameTextGroups(cat) {
		if len(g.Entries) == 2 && g.Entries[0].Key == "listen_test" && g.Entries[1].Key == "spoken_test_phrase" {
			if g.Reasoned() {
				t.Fatal("the group has no reasons")
			}
			return
		}
	}
	t.Fatalf("no same-text group of listen_test and spoken_test_phrase: %v", SameTextGroups(cat))
}

type spokenTable struct {
	Languages     []string
	Fallback      map[string]string
	Texts         map[string]map[string]string
	FallbackWords map[string][]string
	Words         map[string]map[string][]string
	Numbers       map[string]int
}

func generateSpoken(t *testing.T, cat *Catalog, target string) spokenTable {
	t.Helper()
	out, err := GenerateSpoken(cat, nil, target)
	if err != nil {
		t.Fatal(err)
	}
	var tbl spokenTable
	if err := json.Unmarshal(out[SpokenFile], &tbl); err != nil {
		t.Fatalf("%s is not JSON: %v\n%s", SpokenFile, err, out[SpokenFile])
	}
	return tbl
}

// The rule for a missing phrase: a voice language's own text, else x-fallback, else English; any other
// code speaks the fallback table.
func TestSpokenMissingPhrase(t *testing.T) {
	cat, probs := load(t, spokenFS())
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	tbl := generateSpoken(t, cat, "apple")
	if got := tbl.Texts["fr"]["spoken_test_phrase"]; got != "1, 2, 3." {
		t.Errorf("fr test phrase %q: want the x-fallback", got)
	}
	if got := tbl.Texts["ja"]["spoken_permission_read_detail"]; got != "I need permission to read {detail}." {
		t.Errorf("ja read %q: want the English", got)
	}
	if got := tbl.Texts["fr"]["spoken_permission_read_detail"]; got != "J'ai besoin de permission pour lire {detail}." {
		t.Errorf("fr read %q", got)
	}
	want := map[string]string{"spoken_permission_read_detail": "I need permission to read {detail}.", "spoken_test_phrase": "1, 2, 3."}
	if !reflect.DeepEqual(tbl.Fallback, want) {
		t.Errorf("fallback %v, want %v", tbl.Fallback, want)
	}
	if len(tbl.Texts) != 4 || len(tbl.Words) != 3 || tbl.Words["ja"] != nil {
		t.Errorf("texts in %d languages and words in %d: %v", len(tbl.Texts), len(tbl.Words), tbl.Words)
	}
	if want := map[string]int{"one": 1, "two": 2, "uno": 1, "dos": 2, "un": 1, "deux": 2}; !reflect.DeepEqual(tbl.Numbers, want) {
		t.Errorf("numbers %v, want %v", tbl.Numbers, want)
	}
	if got := tbl.Words["es"]["affirmative"]; !reflect.DeepEqual(got, []string{"sí", "por supuesto"}) {
		t.Errorf("es affirmative %v", got)
	}
	// Japanese, without words, and any other code hear the English words.
	if want := map[string][]string{"affirmative": {"yes", "of course"}, "negative": {"no"}, "always": {"always"}}; !reflect.DeepEqual(tbl.FallbackWords, want) {
		t.Errorf("fallbackWords %v, want %v", tbl.FallbackWords, want)
	}
}

// TestRealSpoken checks the repository's voice: its rules, English and Spanish complete, and the same
// phrases and words for every app, in every language and for every key.
func TestRealSpoken(t *testing.T) {
	repo, err := FindRepo(".")
	if err != nil {
		t.Fatal(err)
	}
	cat, probs, err := LoadRepo(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) > 0 {
		t.Fatalf("the catalog breaks its rules:\n%v", probs)
	}
	sp := cat.Spoken
	for _, e := range sp.Entries {
		for _, l := range cat.Languages {
			if _, ok := e.Text[l]; !ok {
				t.Errorf("%s has no %s", e.Key, l)
			}
		}
	}
	apple := generateSpoken(t, cat, "apple")
	if len(apple.Texts) != len(sp.Languages) || len(apple.Fallback) != len(sp.Entries) {
		t.Fatalf("apple: %d languages and %d phrases, want %d and %d", len(apple.Texts), len(apple.Fallback), len(sp.Languages), len(sp.Entries))
	}
	for _, target := range Targets()[1:] {
		got := generateSpoken(t, cat, target)
		if !reflect.DeepEqual(got, apple) {
			t.Errorf("the %s table of the voice is not apple's: every app says and understands the same", target)
		}
	}
	for l, tbl := range apple.Texts {
		for k, text := range tbl {
			if strings.TrimSpace(text) == "" {
				t.Errorf("%s: %s is empty", l, k)
			}
		}
	}
}
