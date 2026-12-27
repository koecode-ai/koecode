// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"strings"
	"testing"
	"testing/fstest"
)

// Every rule of the README has a test here that breaks it on a small valid catalog and checks that the
// problem names the file and the key.

func platforms(t *testing.T) []string {
	t.Helper()
	ps, err := LoadPlatforms("../guide/source/index.json")
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

const glossaryOK = `{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "notes": [{"terms": ["Iniciar", "Lanzar"], "note": "depends on what starts"}]}}`

// validFS is a small catalog that breaks no rule.
func validFS() fstest.MapFS {
	return fstest.MapFS{
		"common.en.arb": {Data: []byte(`{
  "@@locale": "en",
  "cancel": "Cancel",
  "delete_title": "Delete “{name}”?",
  "@delete_title": {
    "description": "Title of the delete confirmation.",
    "placeholders": {"name": {"type": "string"}}
  },
  "lines_more": "{count, plural, one {… {count} more line} other {… {count} more lines}}",
  "@lines_more": {"placeholders": {"count": {"type": "int"}}},
  "tap_to_open": "Tap to open it.",
  "@tap_to_open": {"x-platforms": ["ios", "android"], "x-platforms-reason": "Touch screens."}
}`)},
		"common.es.arb": {Data: []byte(`{
  "@@locale": "es",
  "cancel": "Cancelar",
  "delete_title": "¿Eliminar «{name}»?",
  "lines_more": "{count, plural, one {… {count} línea más} other {… {count} líneas más}}",
  "tap_to_open": "Toca para abrirla."
}`)},
		"plans.en.arb": {Data: []byte(`{
  "@@locale": "en",
  "plan_start": "Start plan"
}`)},
		"plans.es.arb": {Data: []byte(`{
  "@@locale": "es",
  "plan_start": "Lanzar plan"
}`)},
		"glossary.json": {Data: []byte(glossaryOK)},
	}
}

func load(t *testing.T, fsys fstest.MapFS) (*Catalog, Problems) {
	t.Helper()
	cat, probs, err := Load(fsys, platforms(t))
	if err != nil {
		t.Fatal(err)
	}
	return cat, probs
}

func TestValidCatalog(t *testing.T) {
	cat, probs := load(t, validFS())
	if len(probs) > 0 {
		t.Fatalf("unexpected problems:\n%v", probs)
	}
	if got := len(cat.Entries); got != 5 {
		t.Fatalf("got %d entries, want 5", got)
	}
	if cat.Languages[0] != "en" || cat.Languages[1] != "es" {
		t.Fatalf("languages %v", cat.Languages)
	}
}

// edit replaces old with new in a file of the valid catalog.
func edit(t *testing.T, fsys fstest.MapFS, file, old, new string) fstest.MapFS {
	t.Helper()
	data := string(fsys[file].Data)
	if !strings.Contains(data, old) {
		t.Fatalf("%s has no %q", file, old)
	}
	fsys[file] = &fstest.MapFile{Data: []byte(strings.Replace(data, old, new, 1))}
	return fsys
}

// expect checks that the catalog has a problem naming the file and the key, with words of its message.
func expect(t *testing.T, fsys fstest.MapFS, file, key, words string) {
	t.Helper()
	_, probs := load(t, fsys)
	for _, p := range probs {
		s := p.String()
		if (file == "" || strings.Contains(s, "source/"+file)) && strings.Contains(s, key) && strings.Contains(s, words) {
			return
		}
	}
	t.Fatalf("no problem with %s, %s and %q; got:\n%v", file, key, words, probs)
}

func TestRuleUnexpectedFile(t *testing.T) {
	fs := validFS()
	fs["notes.txt"] = &fstest.MapFile{Data: []byte("x")}
	expect(t, fs, "notes.txt", "", "unexpected file")
	fs = validFS()
	fs["sub/a.en.arb"] = &fstest.MapFile{Data: []byte("{}")}
	expect(t, fs, "sub", "", "not folders")
}

func TestRuleUnknownArea(t *testing.T) {
	fs := validFS()
	fs["panels.en.arb"] = &fstest.MapFile{Data: []byte(`{"@@locale": "en", "panel_x": "X"}`)}
	expect(t, fs, "panels.en.arb", "", "unknown area")
}

func TestRuleEveryLanguage(t *testing.T) {
	fs := validFS()
	delete(fs, "plans.es.arb")
	expect(t, fs, "plans.es.arb", "", "missing")
	fs = validFS()
	delete(fs, "plans.en.arb")
	delete(fs, "common.en.arb")
	expect(t, fs, "", "", "no en file")
}

func TestRuleInvalidJSON(t *testing.T) {
	fs := validFS()
	fs["plans.en.arb"] = &fstest.MapFile{Data: []byte(`{"@@locale": "en", "plan_start": }`)}
	expect(t, fs, "plans.en.arb", "", "not a valid JSON object")
}

func TestRuleLocale(t *testing.T) {
	expect(t, edit(t, validFS(), "plans.es.arb", `"@@locale": "es"`, `"@@locale": "en"`), "plans.es.arb", "", `"@@locale" must be "es"`)
	fs := validFS()
	fs["plans.en.arb"] = &fstest.MapFile{Data: []byte(`{"plan_start": "Start plan", "@@locale": "en"}`)}
	expect(t, fs, "plans.en.arb", "", "first")
}

func TestRuleUnknownField(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", `"@@locale": "en",`, `"@@locale": "en", "@@author": "x",`), "common.en.arb", "", `unknown field "@@author"`)
	expect(t, edit(t, validFS(), "common.en.arb", `"description": "Title`, `"context": "x", "description": "Title`), "common.en.arb", "delete_title", `unknown field "context"`)
	expect(t, edit(t, validFS(), "common.en.arb", `{"type": "string"}`, `{"type": "string", "format": "x"}`), "common.en.arb", "delete_title", `unknown field "format"`)
}

func TestRuleSnakeCase(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start"`, `"planStart"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start"`, `"planStart"`)
	expect(t, fs, "plans.en.arb", "planStart", "snake_case")
}

func TestRuleTextIsAString(t *testing.T) {
	expect(t, edit(t, validFS(), "plans.en.arb", `"Start plan"`, `""`), "plans.en.arb", "plan_start", "empty")
	expect(t, edit(t, validFS(), "plans.en.arb", `"Start plan"`, `3`), "plans.en.arb", "plan_start", "JSON string")
}

func TestRuleSorted(t *testing.T) {
	fs := edit(t, validFS(), "common.es.arb", `  "cancel": "Cancelar",
`, "")
	fs = edit(t, fs, "common.es.arb", `"tap_to_open": "Toca para abrirla."`, `"tap_to_open": "Toca para abrirla.", "cancel": "Cancelar"`)
	expect(t, fs, "common.es.arb", "cancel", "out of order")
}

func TestRuleMetadataFollowsItsText(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan", "@plan_stop": {"description": "x"}`)
	expect(t, fs, "plans.en.arb", "plan_stop", "has no text")
	fs = edit(t, validFS(), "common.en.arb", `"cancel": "Cancel",`, `"@cancel": {"description": "x"}, "cancel": "Cancel",`)
	expect(t, fs, "common.en.arb", "cancel", "has no text")
	fs = edit(t, validFS(), "common.en.arb", `"tap_to_open": "Tap to open it.",`, `"tap_to_open": "Tap to open it.", "zz": "Z",`)
	fs = edit(t, fs, "common.es.arb", `"tap_to_open": "Toca para abrirla."`, `"tap_to_open": "Toca para abrirla.", "zz": "Z"`)
	expect(t, fs, "common.en.arb", "tap_to_open", "right after its key")
}

func TestRuleTranslationHoldsOnlyTexts(t *testing.T) {
	fs := edit(t, validFS(), "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_start": "Lanzar plan", "@plan_start": {"description": "x"}`)
	expect(t, fs, "plans.es.arb", "plan_start", "only texts")
}

func TestRuleKeyOnceInTheCatalog(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"cancel": "Cancel", "plan_start": "Start plan"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"cancel": "Cancelar", "plan_start": "Lanzar plan"`)
	expect(t, fs, "plans.en.arb", "cancel", "also in common.en.arb")
	fs = edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan", "plan_start": "Start"`)
	expect(t, fs, "plans.en.arb", "plan_start", "twice")
}

func TestRuleSameKeysInEveryLanguage(t *testing.T) {
	expect(t, edit(t, validFS(), "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_start": "Lanzar plan", "plan_stop": "Parar"`), "plans.es.arb", "plan_stop", "not in plans.en.arb")
	expect(t, edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan", "plan_stop": "Stop"`), "plans.es.arb", "plan_stop", "missing")
}

func TestRulePlaceholderUndeclared(t *testing.T) {
	expect(t, edit(t, validFS(), "plans.en.arb", `"Start plan"`, `"Start {plan}"`), "plans.en.arb", "plan_start", "{plan} is not declared")
}

func TestRulePlaceholderUnused(t *testing.T) {
	fs := edit(t, validFS(), "common.en.arb", `"Delete “{name}”?"`, `"Delete it?"`)
	fs = edit(t, fs, "common.es.arb", `"¿Eliminar «{name}»?"`, `"¿Eliminarlo?"`)
	expect(t, fs, "common.en.arb", "delete_title", `"name" is declared but the text does not use it`)
}

func TestRulePlaceholderName(t *testing.T) {
	fs := edit(t, validFS(), "common.en.arb", `"Delete “{name}”?"`, `"Delete “{file_name}”?"`)
	fs = edit(t, fs, "common.en.arb", `"name": {`, `"file_name": {`)
	fs = edit(t, fs, "common.es.arb", `"¿Eliminar «{name}»?"`, `"¿Eliminar «{file_name}»?"`)
	expect(t, fs, "common.en.arb", "delete_title", `the placeholder "file_name": placeholder names are lowerCamelCase`)
}

func TestRulePlaceholderMissingInTranslation(t *testing.T) {
	expect(t, edit(t, validFS(), "common.es.arb", `"¿Eliminar «{name}»?"`, `"¿Eliminar?"`), "common.es.arb", "delete_title", "does not use the placeholder {name}")
}

func TestRulePlaceholderExtraInTranslation(t *testing.T) {
	expect(t, edit(t, validFS(), "common.es.arb", `"Cancelar"`, `"Cancelar {name}"`), "common.es.arb", "cancel", "{name} is not a placeholder")
}

func TestRulePlaceholderType(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", `{"type": "string"}`, `{"type": "date"}`), "common.en.arb", "delete_title", `unknown type "date"`)
	expect(t, edit(t, validFS(), "common.en.arb", `{"type": "string"}`, `{"type": "double"}`), "common.en.arb", "delete_title", `unknown type "double"`)
}

func TestRuleTranslationsInAnyOrder(t *testing.T) {
	fs := edit(t, validFS(), "common.en.arb", `"Delete “{name}”?"`, `"Delete “{name}” from {place}?"`)
	fs = edit(t, fs, "common.en.arb", `{"name": {"type": "string"}}`, `{"name": {"type": "string"}, "place": {"type": "string"}}`)
	fs = edit(t, fs, "common.es.arb", `"¿Eliminar «{name}»?"`, `"¿Eliminar de {place} «{name}»?"`)
	if _, probs := load(t, fs); len(probs) > 0 {
		t.Fatalf("a translation may use the placeholders in any order:\n%v", probs)
	}
}

func TestRulePluralNeedsOneAndOther(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", ` other {… {count} more lines}`, ""), "common.en.arb", "lines_more", "no form other")
	expect(t, edit(t, validFS(), "common.es.arb", `one {… {count} línea más} `, ""), "common.es.arb", "lines_more", "no form one")
}

func TestRulePluralForms(t *testing.T) {
	if _, probs := load(t, edit(t, validFS(), "common.en.arb", `other {… {count} more lines}`, `other {x} few {y} many {z}`)); len(probs) > 0 {
		t.Fatalf("the other forms are optional:\n%v", probs)
	}
	expect(t, edit(t, validFS(), "common.en.arb", `other {… {count} more lines}`, `other {x} =0 {none}`), "common.en.arb", "lines_more", "explicit =N")
	expect(t, edit(t, validFS(), "common.en.arb", `other {… {count} more lines}`, `other {x} lots {y}`), "common.en.arb", "lines_more", `unknown form "lots"`)
	expect(t, edit(t, validFS(), "common.en.arb", `other {… {count} more lines}`, `other {x} other {y}`), "common.en.arb", "lines_more", "twice")
}

func TestRulePluralOverInt(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", `{"count": {"type": "int"}}`, `{"count": {"type": "string"}}`), "common.en.arb", "lines_more", "over a string placeholder")
}

func TestRuleNoSelect(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", `"Delete “{name}”?"`, `"{name, select, a {A} other {B}}"`), "common.en.arb", "delete_title", "no select")
	expect(t, edit(t, validFS(), "common.en.arb", `"Delete “{name}”?"`, `"{name, selectordinal, one {A} other {B}}"`), "common.en.arb", "delete_title", "no selectordinal")
	expect(t, edit(t, validFS(), "common.en.arb", `"Delete “{name}”?"`, `"{name, number}"`), "common.en.arb", "delete_title", "the only argument type is plural")
}

func TestRuleNoNestedPlural(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", `one {… {count} more line}`, `one {{count, plural, one {a} other {b}}}`), "common.en.arb", "lines_more", "do not nest")
}

func TestRuleOnePluralPerText(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", `more lines}}"`, `more lines}} {count, plural, one {x} other {y}}"`), "common.en.arb", "lines_more", "at most one")
}

func TestRuleUnclosedBraces(t *testing.T) {
	expect(t, edit(t, validFS(), "common.en.arb", `"Delete “{name}”?"`, `"Delete “{name”?"`), "common.en.arb", "delete_title", "invalid ICU message")
	expect(t, edit(t, validFS(), "common.es.arb", `línea más} other`, `línea más other`), "common.es.arb", "lines_more", "invalid ICU message")
	expect(t, edit(t, validFS(), "plans.en.arb", `"Start plan"`, `"Start plan}"`), "plans.en.arb", "plan_start", "unexpected «}»")
	expect(t, edit(t, validFS(), "plans.en.arb", `"Start plan"`, `"Start '{plan"`), "plans.en.arb", "plan_start", "not closed")
}

func TestRulePlatforms(t *testing.T) {
	const old = `"x-platforms": ["ios", "android"]`
	expect(t, edit(t, validFS(), "common.en.arb", old, `"x-platforms": ["ios", "tv"]`), "common.en.arb", "tap_to_open", `unknown platform "tv"`)
	expect(t, edit(t, validFS(), "common.en.arb", old, `"x-platforms": []`), "common.en.arb", "tap_to_open", "empty")
	expect(t, edit(t, validFS(), "common.en.arb", old, `"x-platforms": ["ios", "ios"]`), "common.en.arb", "tap_to_open", `names "ios" twice`)
	expect(t, edit(t, validFS(), "common.en.arb", `, "x-platforms-reason": "Touch screens."`, ""), "common.en.arb", "tap_to_open", "needs x-platforms-reason")
	expect(t, edit(t, validFS(), "common.en.arb", old+", ", ""), "common.en.arb", "tap_to_open", "x-platforms-reason without x-platforms")
}

func TestRuleSystemArea(t *testing.T) {
	fs := validFS()
	fs["system.en.arb"] = &fstest.MapFile{Data: []byte(`{"@@locale": "en", "microphone_usage_description_mac": "KoeCode listens.",
  "@microphone_usage_description_mac": {"x-platforms": ["mac", "android"], "x-platforms-reason": "Info.plist."}}`)}
	fs["system.es.arb"] = &fstest.MapFile{Data: []byte(`{"@@locale": "es", "microphone_usage_description_mac": "KoeCode escucha."}`)}
	expect(t, fs, "system.en.arb", "microphone_usage_description_mac", "needs x-apple-key")
	expect(t, fs, "system.en.arb", "microphone_usage_description_mac", `names "android"`)
}

func TestRuleAppleNameOnce(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan", "@plan_start": {"x-apple-key": "cancel"}`)
	cat, probs := load(t, fs)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	_, err := Generate(cat, nil, "apple")
	if err == nil || !strings.Contains(err.Error(), "source/plans.en.arb: plan_start:") || !strings.Contains(err.Error(), `"cancel"`) {
		t.Fatalf("want the Apple name twice, got %v", err)
	}
}

func TestGlossaryStrict(t *testing.T) {
	fs := validFS()
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo", "why": "x"}]}}`)}
	expect(t, fs, "glossary.json", "", `unknown field "why"`)
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"fr": {"terms": []}}`)}
	expect(t, fs, "glossary.json", "", `"fr" is not a language`)
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero"}]}}`)}
	expect(t, fs, "glossary.json", "", "forbidden and preferred")
	delete(fs, "glossary.json")
	expect(t, fs, "glossary.json", "", "missing")
}

// A forbidden term is a problem naming the file, the key, the term as written and the preferred one; and
// generate rejects the catalog as for any rule.
func TestGlossaryFinding(t *testing.T) {
	fs := edit(t, validFS(), "common.es.arb", `"Toca para abrirla."`, `"Toca para abrir el Fichero."`)
	cat, probs := load(t, fs)
	if len(probs) != 1 || !strings.HasPrefix(probs[0].String(), "source/common.es.arb: tap_to_open: «Fichero» → «archivo»: the glossary forbids «fichero»") {
		t.Fatalf("problems %v", probs)
	}
	if _, err := Generate(cat, probs, "apple"); err == nil || !strings.Contains(err.Error(), "source/common.es.arb: tap_to_open: «Fichero» → «archivo»") {
		t.Fatalf("generate: %v", err)
	}
	// Every appearance counts.
	fs = edit(t, validFS(), "common.es.arb", `"Toca para abrirla."`, `"Toca el fichero y el fichero."`)
	if _, probs := load(t, fs); len(probs) != 2 {
		t.Fatalf("problems %v", probs)
	}
	// Whole words only.
	fs = edit(t, validFS(), "common.es.arb", `"Toca para abrirla."`, `"Toca los ficheroscopios."`)
	if _, probs := load(t, fs); len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
}

func TestICUQuoting(t *testing.T) {
	cases := map[string]string{
		"don't":              "don't",
		"it''s":              "it's",
		"'{'VARIABLE'}'":     "{VARIABLE}",
		"Use $'{'X'}' in it": "Use ${X} in it",
		"'{literal}'":        "{literal}",
	}
	for in, want := range cases {
		nodes, err := ParseMessage(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got := Expand(nodes).Forms[""]; len(got) != 1 || got[0].Text != want {
			t.Fatalf("%q reads %+v, want %q", in, got, want)
		}
	}
	for _, text := range []string{"don't", "a 'b' c", "x'", "''", "Use ${X}", "'{'", "it's #1"} {
		for _, next := range []string{"", "{", "}"} {
			esc := EscapeICUBefore(text, next == "}", next)
			msg := esc
			switch next {
			case "{":
				msg += "{a}"
			case "}":
				msg = "{n, plural, one {" + esc + "} other {x}}"
			}
			nodes, err := ParseMessage(msg)
			if err != nil {
				t.Fatalf("%q escaped as %q: %v", text, esc, err)
			}
			var lit string
			if next == "}" {
				lit = literalText(nodes[0].Forms[0].Nodes)[0]
			} else {
				lit = literalText(nodes)[0]
			}
			if lit != text {
				t.Fatalf("%q escaped as %q reads back %q", text, esc, lit)
			}
		}
	}
}

func TestGlossaryExceptionAdmitted(t *testing.T) {
	fs := edit(t, validFS(), "common.es.arb", `"Toca para abrirla."`, `"Toca para abrir el fichero."`)
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "exceptions": [{"key": "tap_to_open", "term": "Fichero", "reason": "Names the file the system calls so."}]}}`)}
	if _, probs := load(t, fs); len(probs) > 0 {
		t.Fatal(probs)
	}
	// The exception covers its key only.
	fs = edit(t, fs, "plans.es.arb", `"Lanzar plan"`, `"Lanzar el fichero"`)
	if _, probs := load(t, fs); len(probs) != 1 || probs[0].Key != "plan_start" || probs[0].File != "plans.es.arb" {
		t.Fatalf("problems %v", probs)
	}
}

func TestGlossaryExceptionStale(t *testing.T) {
	fs := validFS()
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "exceptions": [{"key": "tap_to_open", "term": "fichero", "reason": "Names the file the system calls so."}]}}`)}
	expect(t, fs, "glossary.json", "tap_to_open", "is stale: its text in source/common.es.arb no longer has «fichero»")
}

func TestGlossaryExceptionUnknownKey(t *testing.T) {
	fs := validFS()
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "exceptions": [{"key": "tap_to_close", "term": "fichero", "reason": "Names the file the system calls so."}]}}`)}
	expect(t, fs, "glossary.json", "tap_to_close", "neither a key of the catalog nor a code of engine.es.arb")
}

func TestGlossaryExceptionStrict(t *testing.T) {
	fs := validFS()
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "exceptions": [{"key": "tap_to_open", "term": "fichero"}]}}`)}
	expect(t, fs, "glossary.json", "", "every exception has key, term and reason")
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "exceptions": [{"key": "tap_to_open", "term": "carpeta", "reason": "x"}]}}`)}
	expect(t, fs, "glossary.json", "tap_to_open", `"carpeta", which is not a forbidden term`)
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "exceptions": [{"key": "tap_to_open", "term": "fichero", "reason": "x", "until": "never"}]}}`)}
	expect(t, fs, "glossary.json", "", `unknown field "until"`)
}
