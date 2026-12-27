// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"strings"
	"testing"
	"testing/fstest"
)

// The engine area: each rule has a test that breaks it on a small valid catalog with a texts.yaml of its
// own, and checks that the problem names the file and the code.

const engineYAML = `# A texts.yaml of the test.

plan_error_step_order:
  en: "“{previous}” must finish before “{step}” starts."
  args: { previous: text, step: text }
  where: [RpcError.detail]

plan_step_review:
  en: "Review"

chat_command_not_found:
  en: "{agent}'s {command} command was not found"
  args: { agent: string, command: string }
  where: [ChatError.message]

usage_reset:
  en: "100% used: it resets in {in}"
  args: { in: duration_ms }
`

const engineES = `{
  "@@locale": "es",
  "chat_command_not_found": "{agent} no tiene el comando {command}",
  "plan_error_step_order": "Antes de empezar «{step}» debe terminar «{previous}».",
  "plan_step_review": "Revisión",
  "usage_reset": "Usado al 100 %: se renueva en {in}"
}`

func engineCodes(t *testing.T, yaml string) []EngineCode {
	t.Helper()
	codes, err := ParseEngineCodes("texts.yaml", []byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return codes
}

// engineFS is the valid catalog of rules_test.go with the engine's Spanish.
func engineFS(es string) fstest.MapFS {
	fs := validFS()
	fs[EngineFileName("es")] = &fstest.MapFile{Data: []byte(es)}
	return fs
}

func loadEngine(t *testing.T, fsys fstest.MapFS, yaml string) (*Catalog, Problems) {
	t.Helper()
	cat, probs := load(t, fsys)
	return cat, append(probs, cat.CheckEngine(engineCodes(t, yaml))...)
}

func expectEngine(t *testing.T, fsys fstest.MapFS, yaml, file, key, words string) {
	t.Helper()
	_, probs := loadEngine(t, fsys, yaml)
	for _, p := range probs {
		s := p.String()
		if strings.Contains(s, "source/"+file) && strings.Contains(s, key) && strings.Contains(s, words) {
			return
		}
	}
	t.Fatalf("no problem with %s, %s and %q; got:\n%v", file, key, words, probs)
}

func TestEngineValid(t *testing.T) {
	cat, probs := loadEngine(t, engineFS(engineES), engineYAML)
	if len(probs) > 0 {
		t.Fatalf("unexpected problems:\n%v", probs)
	}
	if len(cat.EngineCodes) != 4 || len(cat.Engine) != 4 {
		t.Fatalf("%d codes, %d texts", len(cat.EngineCodes), len(cat.Engine))
	}
	code := cat.EngineCodes[1]
	if code.Code != "plan_error_step_order" || len(code.Args) != 2 || code.Args[0] != (EngineArg{"previous", "text"}) {
		t.Fatalf("parsed %+v", code)
	}
}

func TestEngineRuleCodeWithoutSpanish(t *testing.T) {
	fs := engineFS(strings.Replace(engineES, `  "plan_step_review": "Revisión",`+"\n", "", 1))
	expectEngine(t, fs, engineYAML, "engine.es.arb", "plan_step_review", "missing: every code")
}

func TestEngineRuleLanguageWithoutFile(t *testing.T) {
	fs := validFS()
	expectEngine(t, fs, engineYAML, "engine.es.arb", "", "missing: every language")
}

func TestEngineRuleSpanishWithoutCode(t *testing.T) {
	fs := engineFS(strings.Replace(engineES, `"usage_reset"`, `"usage_renewed": "Renovado",
  "usage_reset"`, 1))
	expectEngine(t, fs, engineYAML, "engine.es.arb", "usage_renewed", "not a code of protocol/schema/koewire/texts.yaml")
}

func TestEngineRuleArgumentMissing(t *testing.T) {
	fs := engineFS(strings.Replace(engineES, "debe terminar «{previous}»", "debe terminar el anterior", 1))
	expectEngine(t, fs, engineYAML, "engine.es.arb", "plan_error_step_order", "does not use the argument {previous}")
}

func TestEngineRuleArgumentUndeclared(t *testing.T) {
	fs := engineFS(strings.Replace(engineES, "el comando {command}", "el comando {name}", 1))
	expectEngine(t, fs, engineYAML, "engine.es.arb", "chat_command_not_found", "{name} is not an argument of the code")
}

func TestEngineRuleNoEnglishFile(t *testing.T) {
	fs := engineFS(engineES)
	fs[EngineFileName("en")] = &fstest.MapFile{Data: []byte(`{"@@locale": "en", "plan_step_review": "Review"}`)}
	expectEngine(t, fs, engineYAML, "engine.en.arb", "", "the engine's English is protocol/schema/koewire/texts.yaml's")
}

func TestEngineRuleOnlyArguments(t *testing.T) {
	fs := engineFS(strings.Replace(engineES, `"Revisión"`, `"{count, plural, one {Revisión} other {Revisiones}}"`, 1))
	expectEngine(t, fs, engineYAML, "engine.es.arb", "plan_step_review", "no plurals")
	fs = engineFS(strings.Replace(engineES, `"Revisión"`, `"Revisión '{'x'}'"`, 1))
	expectEngine(t, fs, engineYAML, "engine.es.arb", "plan_step_review", "no literal braces")
}

func TestEngineRuleFileRules(t *testing.T) {
	// The engine file is an ARB file like the others: sorted, @@locale first.
	fs := engineFS(strings.Replace(engineES, `"usage_reset": "Usado al 100 %: se renueva en {in}"`, `"aaa_first": "x"`, 1))
	expectEngine(t, fs, engineYAML, "engine.es.arb", "aaa_first", "out of order")
}

func TestEngineRuleNoInterfaceKeyWithThePrefix(t *testing.T) {
	fs := edit(t, engineFS(engineES), "plans.en.arb", `"plan_start": "Start plan"`, `"engine_text_plan_start": "Start", "plan_start": "Start plan"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"engine_text_plan_start": "Lanzar", "plan_start": "Lanzar plan"`)
	expectEngine(t, fs, engineYAML, "plans.en.arb", "engine_text_plan_start", "the prefix engine_text_ is the engine's")
}

func TestEngineYAMLForms(t *testing.T) {
	for name, yaml := range map[string]string{
		"a block scalar":   "plan_x:\n  en: >\n    Review\n",
		"a quoted key":     "\"plan_x\":\n  en: \"Review\"\n",
		"single quotes":    "plan_x:\n  en: 'Review'\n",
		"no en":            "plan_x:\n  args: { a: string }\n",
		"an unknown kind":  "plan_x:\n  en: \"{a}\"\n  args: { a: float }\n",
		"an unknown field": "plan_x:\n  en: \"Review\"\n  note: x\n",
		"a code twice":     "plan_x:\n  en: \"A\"\nplan_x:\n  en: \"B\"\n",
		"an escape":        "plan_x:\n  en: \"A\\nB\"\n",
	} {
		if _, err := ParseEngineCodes("texts.yaml", []byte(yaml)); err == nil || !strings.Contains(err.Error(), "texts.yaml:") {
			t.Errorf("%s: got %v, want an error naming the line", name, err)
		}
	}
	codes := engineCodes(t, "plan_x:\n  en: \"Say \\\"{a}\\\" \\\\ {b}\"\n  args: {a: string, b: int}\n")
	if codes[0].En != `Say "{a}" \ {b}` || len(codes[0].Args) != 2 || codes[0].Args[1].Kind != "int" {
		t.Fatalf("parsed %+v", codes[0])
	}
}

func TestEngineTables(t *testing.T) {
	cat, probs := loadEngine(t, engineFS(engineES), engineYAML)
	want := map[string]map[string][]string{
		"apple": {
			"en.lproj/EngineTexts.strings": {
				`"engine_text_chat_command_not_found" = "{agent}'s {command} command was not found";`,
				`"engine_text_plan_error_step_order" = "“{previous}” must finish before “{step}” starts.";`,
			},
			"es.lproj/EngineTexts.strings": {
				`"engine_text_plan_error_step_order" = "Antes de empezar «{step}» debe terminar «{previous}».";`,
				`"engine_text_plan_step_review" = "Revisión";`,
			},
		},
		"android": {
			"values/engine_texts.xml": {
				`<string name="engine_text_chat_command_not_found">%1$s\'s %2$s command was not found</string>`,
				`<string name="engine_text_usage_reset">100%% used: it resets in %1$s</string>`,
			},
			"values-es/engine_texts.xml": {
				`<string name="engine_text_plan_error_step_order">Antes de empezar «%2$s» debe terminar «%1$s».</string>`,
				`<string name="engine_text_plan_step_review">Revisión</string>`,
			},
		},
		"desktop": {
			"en.json": {`  "engine_text_plan_step_review": "Review",`},
			"es.json": {`  "engine_text_usage_reset": "Usado al 100 %: se renueva en {in}"` + "\n}"},
		},
	}
	for target, files := range want {
		out, err := GenerateEngine(cat, probs, target)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != len(files) {
			t.Errorf("%s: files %v", target, out.Names())
		}
		for file, lines := range files {
			for _, line := range lines {
				if !strings.Contains(string(out[file]), line) {
					t.Errorf("%s %s lacks %s:\n%s", target, file, line, out[file])
				}
			}
		}
	}
}

// The English is texts.yaml's when the generator runs: change an en, and every target's English changes.
func TestEngineEnglishIsTheSchemas(t *testing.T) {
	changed := strings.Replace(engineYAML, `en: "Review"`, `en: "Final review"`, 1)
	for _, target := range Targets() {
		var english [2]string
		for i, yaml := range []string{engineYAML, changed} {
			cat, probs := loadEngine(t, engineFS(engineES), yaml)
			out, err := GenerateEngine(cat, probs, target)
			if err != nil {
				t.Fatal(err)
			}
			english[i] = string(out[map[string]string{
				"apple": "en.lproj/EngineTexts.strings", "android": "values/engine_texts.xml", "desktop": "en.json",
			}[target]])
		}
		if strings.Contains(english[0], "Final review") || !strings.Contains(english[1], "Final review") {
			t.Errorf("%s: the English does not follow texts.yaml:\n%s", target, english[1])
		}
	}
}

func TestEngineTablesNeedTheRule(t *testing.T) {
	cat, probs := load(t, engineFS(engineES))
	if _, err := GenerateEngine(cat, probs, "apple"); err == nil {
		t.Fatal("generated an engine table without the codes of texts.yaml")
	}
	fs := engineFS(strings.Replace(engineES, `  "plan_step_review": "Revisión",`+"\n", "", 1))
	cat, probs = loadEngine(t, fs, engineYAML)
	_, err := GenerateEngine(cat, probs, "android")
	if err == nil || !strings.Contains(err.Error(), "source/engine.es.arb: plan_step_review: missing") {
		t.Fatalf("got %v", err)
	}
}

// The glossary reads the engine's translations too, and its exceptions may name a code.
func TestGlossaryReadsTheEngine(t *testing.T) {
	fs := engineFS(strings.Replace(engineES, `"Revisión"`, `"Revisión del fichero"`, 1))
	_, probs := loadEngine(t, fs, engineYAML)
	if len(probs) != 1 || !strings.HasPrefix(probs[0].String(), "source/engine.es.arb: plan_step_review: «fichero» → «archivo»") {
		t.Fatalf("problems %v", probs)
	}
	fs["glossary.json"] = &fstest.MapFile{Data: []byte(`{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}],
  "exceptions": [{"key": "plan_step_review", "term": "fichero", "reason": "A test."}]}}`)}
	if _, probs := loadEngine(t, fs, engineYAML); len(probs) > 0 {
		t.Fatal(probs)
	}
}
