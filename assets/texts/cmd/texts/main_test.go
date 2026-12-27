// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"koecode.ai/texts"
)

const repo = "../../../.."

func runArgs(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestCheckRealCatalog(t *testing.T) {
	for _, target := range []string{"", "apple", "android", "desktop"} {
		args := []string{"check", "-repo", repo}
		if target != "" {
			args = append(args, "-target", target)
		}
		code, out, errOut := runArgs(args...)
		if code != 0 {
			t.Fatalf("%v: exit %d\n%s", args, code, errOut)
		}
		if !strings.Contains(out, "texts check: the catalog") || !strings.Contains(out, "ok") {
			t.Fatalf("%v: %s", args, out)
		}
	}
}

func TestGenerateWritesTheTarget(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	code, _, errOut := runArgs("generate", "-repo", repo, "-target", "android", "-out", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "values-es", "strings.xml")); err != nil {
		t.Fatal(err)
	}
}

func TestWrongArguments(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"translate"},
		{"check", "-bogus"},
		{"check", "-target", "tv", "-repo", repo},
		{"check", "extra", "-repo", repo},
		{"generate", "-target", "apple", "-repo", repo},
		{"generate", "-out", "x", "-repo", repo},
		{"import", "-app", "x", "-repo", repo},
		{"compare", "-app", "x", "-repo", repo},
		{"compare", "-android", "x", "-repo", repo},
	} {
		if code, _, _ := runArgs(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

// TestNoMigrationModes: the importer and the comparisons with the apps' old tables are gone; the usage
// names neither.
func TestNoMigrationModes(t *testing.T) {
	code, _, errOut := runArgs("import", "-app", "x")
	if code != 2 || !strings.Contains(errOut, `unknown mode "import"`) || !strings.Contains(errOut, "usage:") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if regexp.MustCompile(`\btexts (import|compare)\b`).MatchString(errOut) {
		t.Fatalf("the usage still names a migration mode:\n%s", errOut)
	}
}

// TestCheckFails runs check on a repository whose catalog breaks a rule: exit 1, one line per problem
// naming the file and the key.
func TestCheckFails(t *testing.T) {
	root := t.TempDir()
	index, err := os.ReadFile(filepath.Join(repo, "assets/guide/source/index.json"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"assets/guide/source/index.json":     string(index),
		"assets/texts/source/glossary.json":  `{"es": {"terms": [{"forbidden": "fichero", "preferred": "archivo"}]}}`,
		"assets/texts/source/plans.en.arb":   `{"@@locale": "en", "plan_files": "Plan {files}", "plan_start": "Start plan"}`,
		"assets/texts/source/plans.es.arb":   `{"@@locale": "es", "plan_files": "Fichero del plan {other}", "plan_start": "Lanzar plan"}`,
		"assets/texts/source/engine.es.arb":  `{"@@locale": "es", "plan_step_review": "Revisión"}`,
		"protocol/schema/koewire/texts.yaml": "plan_step_review:\n  en: \"Review\"\n",
	}
	writeSpoken(t, root)
	for name, data := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errOut := runArgs("check", "-repo", root)
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, errOut)
	}
	for _, want := range []string{
		"source/plans.en.arb: plan_files: {files} is not declared",
		"source/plans.es.arb: plan_files: {other} is not a placeholder",
		"source/plans.es.arb: plan_files: «Fichero» → «archivo»",
		"texts check: assets/texts: 3 problems",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	// The glossary alone fails, naming each file, key, term and the preferred one: an area and the engine.
	if err := os.WriteFile(filepath.Join(root, "assets/texts/source/plans.en.arb"), []byte(`{"@@locale": "en", "plan_files": "Plan files", "plan_start": "Start plan"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets/texts/source/plans.es.arb"), []byte(`{"@@locale": "es", "plan_files": "Fichero del plan", "plan_start": "Lanzar plan"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets/texts/source/engine.es.arb"), []byte(`{"@@locale": "es", "plan_step_review": "Revisión del fichero"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runArgs("check", "-repo", root)
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s%s", code, out, errOut)
	}
	for _, want := range []string{
		"source/plans.es.arb: plan_files: «Fichero» → «archivo»",
		"source/engine.es.arb: plan_step_review: «fichero» → «archivo»",
		"texts check: assets/texts: 2 problems",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	code, _, errOut = runArgs("generate", "-repo", root, "-target", "desktop", "-out", filepath.Join(t.TempDir(), "out"))
	if code != 1 || !strings.Contains(errOut, "source/plans.es.arb: plan_files: «Fichero» → «archivo»") {
		t.Fatalf("generate: exit %d, want 1 naming the finding\n%s", code, errOut)
	}
	code, _, errOut = runArgs("engine", "-repo", root, "-target", "desktop", "-out", filepath.Join(t.TempDir(), "out"))
	if code != 1 || !strings.Contains(errOut, "source/engine.es.arb: plan_step_review: «fichero» → «archivo»") {
		t.Fatalf("engine: exit %d, want 1 naming the finding\n%s", code, errOut)
	}
	if err := os.WriteFile(filepath.Join(root, "assets/texts/source/engine.es.arb"), []byte(`{"@@locale": "es", "plan_step_review": "Revisión"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// The same-text report: a group without a reason is listed and counted, and does not fail.
	if err := os.WriteFile(filepath.Join(root, "assets/texts/source/plans.en.arb"), []byte(`{"@@locale": "en", "plan_begin": "Start plan…", "plan_files": "Plan files", "plan_start": "Start plan"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets/texts/source/plans.es.arb"), []byte(`{"@@locale": "es", "plan_begin": "Lanzar plan…", "plan_files": "Archivos del plan", "plan_start": "Lanzar plan"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runArgs("check", "-repo", root)
	if code != 0 || !strings.Contains(out, "same text without a reason: «Start plan…»: plan_begin, plan_start\n") || !strings.Contains(out, "1 groups of keys with the same English, 1 without a reason") {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
}

func TestEngineWritesTheTable(t *testing.T) {
	for target, file := range map[string]string{
		"apple": "es.lproj/EngineTexts.strings", "android": "values-es/engine_texts.xml", "desktop": "es.json",
	} {
		dir := filepath.Join(t.TempDir(), "out")
		code, out, errOut := runArgs("engine", "-repo", repo, "-target", target, "-out", dir)
		if code != 0 || !strings.Contains(out, "engine table of "+target) {
			t.Fatalf("%s: exit %d: %s%s", target, code, out, errOut)
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(data), "engine_text_"); n < 200 {
			t.Errorf("%s: %d engine texts in %s", target, n, file)
		}
	}
}

// A code added to texts.yaml without its Spanish fails check and engine, naming the file and the code.
func TestEngineCodeWithoutSpanishFails(t *testing.T) {
	real, err := os.ReadFile(filepath.Join(repo, "protocol/schema/koewire/texts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	schema := filepath.Join(t.TempDir(), "texts.yaml")
	added := string(real) + "\nplan_step_review_added:\n  en: \"Review of {step}\"\n  args: { step: text }\n"
	if err := os.WriteFile(schema, []byte(added), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "source/engine.es.arb: plan_step_review_added: missing"
	code, _, errOut := runArgs("check", "-repo", repo, "-schema", schema)
	if code != 1 || !strings.Contains(errOut, want) || !strings.Contains(errOut, "assets/texts") {
		t.Fatalf("check: exit %d, want 1 naming %q and assets/texts:\n%s", code, want, errOut)
	}
	code, _, errOut = runArgs("engine", "-repo", repo, "-schema", schema, "-target", "apple", "-out", filepath.Join(t.TempDir(), "out"))
	if code != 1 || !strings.Contains(errOut, want) || !strings.Contains(errOut, "assets/texts") {
		t.Fatalf("engine: exit %d, want 1 naming %q and assets/texts:\n%s", code, want, errOut)
	}
}

// copyRepo writes into root what the catalog needs of the repository besides its interface texts: the
// guide's index, the engine's texts.yaml, source/engine.es.arb and the glossary. Only engine texts retain their glossary
// exceptions because the tests supply their own interface and voice texts.
func copyRepo(t *testing.T, root string) {
	t.Helper()
	writeSpoken(t, root)
	for _, name := range []string{"assets/guide/source/index.json", "protocol/schema/koewire/texts.yaml", "assets/texts/source/engine.es.arb", "assets/texts/source/glossary.json"} {
		data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, "glossary.json") {
			data = engineGlossary(t, data, root)
		}
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSwiftCheck: swift writes the accessors; swift -check passes on them, and fails naming L10n.swift once
// the catalog has a key the file lacks, without writing it.
func TestSwiftCheck(t *testing.T) {
	root := t.TempDir()
	copyRepo(t, root)
	write := func(en, es string) {
		t.Helper()
		for name, data := range map[string]string{"plans.en.arb": en, "plans.es.arb": es} {
			if err := os.WriteFile(filepath.Join(root, "assets/texts/source", name), []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(`{"@@locale": "en", "plan_start": "Start plan"}`, `{"@@locale": "es", "plan_start": "Lanzar plan"}`)
	if code, _, errOut := runArgs("swift", "-repo", root); code != 0 {
		t.Fatalf("swift: exit %d: %s", code, errOut)
	}
	shared := filepath.Join(root, "apple/Shared/Generated/L10n.swift")
	before, err := os.ReadFile(shared)
	if err != nil || !strings.Contains(string(before), "planStart") {
		t.Fatalf("L10n.swift: %v\n%s", err, before)
	}
	if code, out, errOut := runArgs("swift", "-check", "-repo", root); code != 0 || !strings.Contains(out, "up to date") {
		t.Fatalf("swift -check: exit %d: %s%s", code, out, errOut)
	}
	write(`{"@@locale": "en", "plan_start": "Start plan", "plan_stop": "Stop plan"}`, `{"@@locale": "es", "plan_start": "Lanzar plan", "plan_stop": "Parar plan"}`)
	code, _, errOut := runArgs("swift", "-check", "-repo", root)
	if code != 1 || !strings.Contains(errOut, "apple/Shared/Generated/L10n.swift") || strings.Contains(errOut, "L10n+Mac.swift") {
		t.Fatalf("swift -check with a new key: exit %d: %s", code, errOut)
	}
	if after, _ := os.ReadFile(shared); !bytes.Equal(after, before) {
		t.Fatal("swift -check wrote L10n.swift")
	}
}

// TestTypeScriptCheck: typescript writes keys.ts; typescript -check passes on it, and fails naming it once the
// catalog has a key the file lacks, without writing it.
func TestTypeScriptCheck(t *testing.T) {
	root := t.TempDir()
	copyRepo(t, root)
	write := func(en, es string) {
		t.Helper()
		for name, data := range map[string]string{"plans.en.arb": en, "plans.es.arb": es} {
			if err := os.WriteFile(filepath.Join(root, "assets/texts/source", name), []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(`{"@@locale": "en", "plan_start": "Start plan"}`, `{"@@locale": "es", "plan_start": "Lanzar plan"}`)
	if code, _, errOut := runArgs("typescript", "-repo", root); code != 0 {
		t.Fatalf("typescript: exit %d: %s", code, errOut)
	}
	keys := filepath.Join(root, "desktop/packages/texts/src/generated/keys.ts")
	before, err := os.ReadFile(keys)
	if err != nil || !strings.Contains(string(before), `"plan_start": readonly []`) {
		t.Fatalf("keys.ts: %v\n%s", err, before)
	}
	if code, out, errOut := runArgs("typescript", "-check", "-repo", root); code != 0 || !strings.Contains(out, "up to date") {
		t.Fatalf("typescript -check: exit %d: %s%s", code, out, errOut)
	}
	write(`{"@@locale": "en", "plan_start": "Start plan", "plan_stop": "Stop plan"}`, `{"@@locale": "es", "plan_start": "Lanzar plan", "plan_stop": "Parar plan"}`)
	code, _, errOut := runArgs("typescript", "-check", "-repo", root)
	if code != 1 || !strings.Contains(errOut, "desktop/packages/texts/src/generated/keys.ts") {
		t.Fatalf("typescript -check with a new key: exit %d: %s", code, errOut)
	}
	if after, _ := os.ReadFile(keys); !bytes.Equal(after, before) {
		t.Fatal("typescript -check wrote keys.ts")
	}
}

// TestCheckFailsOnATableInApp: check fails, naming the file, when apple/ holds a table of texts of its own.
func TestCheckFailsOnATableInApp(t *testing.T) {
	root := t.TempDir()
	copyRepo(t, root)
	for name, data := range map[string]string{
		"assets/texts/source/plans.en.arb":                     `{"@@locale": "en", "plan_start": "Start plan"}`,
		"assets/texts/source/plans.es.arb":                     `{"@@locale": "es", "plan_start": "Lanzar plan"}`,
		"apple/Shared/Resources/es.lproj/ProjectIcons.strings": `"folder" = "Carpeta";`,
		"apple/Shared/Resources/es.lproj/Localizable.strings":  `"plan_start" = "Lanzar plan";`,
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, _, errOut := runArgs("check", "-repo", root)
	if code != 1 || !strings.Contains(errOut, "apple/Shared/Resources/es.lproj/Localizable.strings: a table of texts in apple/") || strings.Contains(errOut, "ProjectIcons") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if err := os.Remove(filepath.Join(root, "apple/Shared/Resources/es.lproj/Localizable.strings")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runArgs("check", "-repo", root); code != 0 {
		t.Fatalf("without the table: exit %d: %s", code, errOut)
	}
}

// TestCheckFailsOnATableInDesktop: check fails, naming the file, when a package of desktop/packages holds a table of
// texts of its own, the voice's spoken phrases included.
func TestCheckFailsOnATableInDesktop(t *testing.T) {
	root := t.TempDir()
	copyRepo(t, root)
	for name, data := range map[string]string{
		"assets/texts/source/plans.en.arb":              `{"@@locale": "en", "plan_start": "Start plan"}`,
		"assets/texts/source/plans.es.arb":              `{"@@locale": "es", "plan_start": "Lanzar plan"}`,
		"desktop/packages/voice/texts/spoken.es.json":   `{"spoken_speak_now": "Habla ahora"}`,
		"desktop/packages/organization/texts/x.en.json": `{"plan_start": "Start plan"}`,
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, _, errOut := runArgs("check", "-repo", root)
	for _, name := range []string{"desktop/packages/organization/texts/x.en.json", "desktop/packages/voice/texts/spoken.es.json"} {
		if code != 1 || !strings.Contains(errOut, name+": a table of texts in the desktop app") {
			t.Fatalf("%s: exit %d: %s", name, code, errOut)
		}
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, errOut := runArgs("check", "-repo", root); code != 0 {
		t.Fatalf("without the table: exit %d: %s", code, errOut)
	}
}

// TestCheckFailsOnATableInAndroid: check fails naming a strings.xml planted in the Android app's res/, and passes with
// Termux's own strings.xml in third_party/.
func TestCheckFailsOnATableInAndroid(t *testing.T) {
	root := t.TempDir()
	copyRepo(t, root)
	text := `<resources><string name="plan_start">Start plan</string></resources>`
	for name, data := range map[string]string{
		"assets/texts/source/plans.en.arb":                                         `{"@@locale": "en", "plan_start": "Start plan"}`,
		"assets/texts/source/plans.es.arb":                                         `{"@@locale": "es", "plan_start": "Lanzar plan"}`,
		"android/third_party/termux-terminal/view/src/main/res/values/strings.xml": text,
		"android/app/src/main/res/values/strings.xml":                              text,
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, _, errOut := runArgs("check", "-repo", root)
	if code != 1 || !strings.Contains(errOut, "android/app/src/main/res/values/strings.xml: a table of texts in the Android app") ||
		strings.Contains(errOut, "third_party") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if err := os.Remove(filepath.Join(root, "android/app/src/main/res/values/strings.xml")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runArgs("check", "-repo", root); code != 0 {
		t.Fatalf("without the table: exit %d: %s", code, errOut)
	}
}

func engineGlossary(t *testing.T, data []byte, root string) []byte {
	t.Helper()
	var glossary map[string]texts.GlossaryLanguage
	if err := json.Unmarshal(data, &glossary); err != nil {
		t.Fatal(err)
	}
	engine, err := os.ReadFile(filepath.Join(root, "assets/texts/source/engine.es.arb"))
	if err != nil {
		t.Fatal(err)
	}
	var codes map[string]json.RawMessage
	if err := json.Unmarshal(engine, &codes); err != nil {
		t.Fatal(err)
	}
	for lang, rules := range glossary {
		rules.Exceptions = slices.DeleteFunc(rules.Exceptions, func(e texts.GlossaryException) bool {
			return lang != "es" || codes[e.Key] == nil
		})
		glossary[lang] = rules
	}
	out, err := json.Marshal(glossary)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// writeSpoken writes a small voice into root's catalog: the repository's catalog must have one, and the
// real one has reasons that name interface keys the test's catalog does not have. It also writes a file of the
// desktop app that names the keys the tests write, so that none is unused (writeUses).
func writeSpoken(t *testing.T, root string) {
	t.Helper()
	writeUses(t, root, "plan_begin", "plan_files", "plan_start", "plan_stop", "spoken_speak_now")
	for name, data := range map[string]string{
		"spoken.en.arb": `{"@@locale": "en", "@@x-languages": ["en", "es"], "@@x-words": {"affirmative": ["yes"], "negative": ["no"], "always": ["always"]}, "spoken_speak_now": "Speak now, please"}`,
		"spoken.es.arb": `{"@@locale": "es", "@@x-words": {"affirmative": ["sí"], "negative": ["no"], "always": ["siempre"]}, "spoken_speak_now": "Habla ahora"}`,
	} {
		p := filepath.Join(root, "assets/texts/source", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// writeUses writes desktop/packages/uses/src/uses.ts, which names each key in t(…): the keys are used.
func writeUses(t *testing.T, root string, keys ...string) {
	t.Helper()
	var b strings.Builder
	for _, k := range keys {
		b.WriteString("t(\"" + k + "\");\n")
	}
	p := filepath.Join(root, "desktop/packages/uses/src/uses.ts")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCheckFailsOnAnUnusedKey: check fails on a common key no app names and on a key of the desktop the desktop does
// not name, naming the file, the key and the app; with a target, it judges that app alone.
func TestCheckFailsOnAnUnusedKey(t *testing.T) {
	root := t.TempDir()
	copyRepo(t, root)
	for name, data := range map[string]string{
		"assets/texts/source/plans.en.arb": `{"@@locale": "en", "plan_click": "Click it", "@plan_click": {"x-platforms": ["desktop"], "x-platforms-reason": "A pointer."}, "plan_start": "Start plan", "plan_unused": "Never said"}`,
		"assets/texts/source/plans.es.arb": `{"@@locale": "es", "plan_click": "Haz clic", "plan_start": "Lanzar plan", "plan_unused": "Nunca dicho"}`,
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range []string{"", "apple", "android", "desktop"} {
		args := []string{"check", "-repo", root}
		if target != "" {
			args = append(args, "-target", target)
		}
		code, _, errOut := runArgs(args...)
		if code != 1 || !strings.Contains(errOut, "source/plans.en.arb: plan_unused: unused: no app names it (apple (L10n.planUnused)") {
			t.Errorf("%v: exit %d: %s", args, code, errOut)
		}
		desktop := strings.Contains(errOut, "source/plans.en.arb: plan_click: unused by desktop: x-platforms names desktop")
		if desktop != (target == "" || target == "desktop") {
			t.Errorf("%v: plan_click reported %v: %s", args, desktop, errOut)
		}
	}
	writeUses(t, root, "plan_click", "plan_start", "plan_unused", "spoken_speak_now")
	if code, _, errOut := runArgs("check", "-repo", root); code != 0 {
		t.Fatalf("every key used: exit %d: %s", code, errOut)
	}
}

func TestCLICheck(t *testing.T) {
	root := t.TempDir()
	copyRepo(t, root)
	write := func(lang, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "assets/texts/source/cli."+lang+".arb"), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("en", `{"@@locale":"en","cli_pair":"{name} ({id})","@cli_pair":{"placeholders":{"name":{"type":"string"},"id":{"type":"string"}}}}`)
	write("es", `{"@@locale":"es","cli_pair":"{id} {name} 100%"}`)
	if code, _, msg := runArgs("cli", "-repo", root); code != 0 {
		t.Fatal(msg)
	}
	path := filepath.Join(root, "engine/cmd/koecode/cli_texts_gen.go")
	before, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(before), "%[2]s %[1]s 100%%") {
		t.Fatalf("generated messages: %v, %s", err, before)
	}
	if code, _, msg := runArgs("cli", "-check", "-repo", root); code != 0 {
		t.Fatal(msg)
	}
	write("es", `{"@@locale":"es","cli_pair":"{id}: {name}"}`)
	if code, _, msg := runArgs("cli", "-check", "-repo", root); code != 1 || !strings.Contains(msg, "cli_texts_gen.go") {
		t.Fatalf("stale check: %d, %s", code, msg)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("check rewrote the CLI table")
	}
}
