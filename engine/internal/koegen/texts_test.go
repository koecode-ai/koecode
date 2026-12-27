// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeTexts replaces texts.yaml in a schema copy.
func writeTexts(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, textsFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestTextsLoad: Load reads the committed catalog into Model.Texts, sorted by
// code, with the arguments in declaration order and the template split into
// literals and placeholders.
func TestTextsLoad(t *testing.T) {
	m, err := Load(koewireDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Texts) == 0 {
		t.Fatal("no texts loaded")
	}
	for i := 1; i < len(m.Texts); i++ {
		if m.Texts[i-1].Code >= m.Texts[i].Code {
			t.Errorf("texts not sorted: %s before %s", m.Texts[i-1].Code, m.Texts[i].Code)
		}
	}

	dir := copyKoeWire(t)
	writeTexts(t, dir, `
zeta_done:
  en: "{who} finished {count} of {tasks} in {elapsed} at {when}."
  args: { who: string, count: int, tasks: text_list, elapsed: duration_ms, when: time_ms }
  where: [RpcError.detail]
alpha_nested:
  en: "{phase}: {phase} again"
  args:
    phase: text
plain:
  en: "No arguments"
`)
	m, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, e := range m.Texts {
		codes = append(codes, e.Code)
	}
	if want := []string{"alpha_nested", "plain", "zeta_done"}; !reflect.DeepEqual(codes, want) {
		t.Fatalf("codes %v, want %v", codes, want)
	}
	z := m.Texts[2]
	var args []string
	for _, a := range z.Args {
		args = append(args, a.Key+":"+string(a.Kind))
	}
	if want := []string{"who:string", "count:int", "tasks:text_list", "elapsed:duration_ms", "when:time_ms"}; !reflect.DeepEqual(args, want) {
		t.Errorf("args %v, want %v", args, want)
	}
	if z.Name.Pascal() != "ZetaDone" || !reflect.DeepEqual(z.Where, []string{"RpcError.detail"}) {
		t.Errorf("name %s, where %v", z.Name.Pascal(), z.Where)
	}
	wantTmpl := []TemplatePart{{Arg: "who"}, {Lit: " finished "}, {Arg: "count"}, {Lit: " of "}, {Arg: "tasks"},
		{Lit: " in "}, {Arg: "elapsed"}, {Lit: " at "}, {Arg: "when"}, {Lit: "."}}
	if !reflect.DeepEqual(z.Template, wantTmpl) {
		t.Errorf("template %+v, want %+v", z.Template, wantTmpl)
	}
	if a := m.Texts[0]; !reflect.DeepEqual(a.Template, []TemplatePart{{Arg: "phase"}, {Lit: ": "}, {Arg: "phase"}, {Lit: " again"}}) || a.Where != nil {
		t.Errorf("alpha_nested: template %+v, where %v", a.Template, a.Where)
	}
	if p := m.Texts[1]; p.Args != nil || !reflect.DeepEqual(p.Template, []TemplatePart{{Lit: "No arguments"}}) {
		t.Errorf("plain: args %v, template %+v", p.Args, p.Template)
	}

	// A catalog with only comments is empty, not an error.
	writeTexts(t, dir, "# nothing yet\n")
	if m, err := Load(dir); err != nil || len(m.Texts) != 0 {
		t.Fatalf("empty catalog: %d texts, err %v", len(m.Texts), err)
	}
}

// TestTextsWhereForms: a where names a Text field of a def, of a message or
// of a method's params or result.
func TestTextsWhereForms(t *testing.T) {
	dir := copyKoeWire(t)
	const textField = `"properties": {
    "note": {
      "$ref": "../defs/Text.json",
      "description": "A note."
    },
    "last_seq": {`
	edit(t, dir, "messages/resync.json", `"properties": {
    "last_seq": {`, textField)
	edit(t, dir, "rpc/engine.ping.json", `"properties": {
        "ts": {`, `"properties": {
        "note": {
          "$ref": "../defs/Text.json",
          "description": "A note."
        },
        "ts": {`)
	writeTexts(t, dir, `
noted:
  en: "Noted"
  where: [RpcError.detail, resync.note, engine.ping.result.note]
`)
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"RpcError.detail", "resync.note", "engine.ping.result.note"}; !reflect.DeepEqual(m.Texts[0].Where, want) {
		t.Errorf("where %v, want %v", m.Texts[0].Where, want)
	}
}

// TestTextsRules: each rule of the catalog fails Load and koegen -check with
// an error that names texts.yaml, the code and, when there is one, the
// argument or the field.
func TestTextsRules(t *testing.T) {
	for _, tc := range []struct {
		name, texts string
		want        []string
	}{
		{"code not snake_case", `
SampleCode:
  en: "Phase"
`, []string{`code "SampleCode" must be snake_case`}},
		{"code with a double underscore", `
plan__phase:
  en: "Phase"
`, []string{`code "plan__phase" must be snake_case`}},
		{"code twice", `
sample_code:
  en: "Phase"
sample_code:
  en: "Stage"
`, []string{`sample_code: code "sample_code" is defined twice`}},
		{"codes collide once cased", `
phase_1:
  en: "One"
phase1:
  en: "Uno"
`, []string{`phase1: code "phase1" collides with code "phase_1"`}},
		{"argument not snake_case", `
step_failed:
  en: "{stepName} failed"
  args: { stepName: string }
`, []string{`step_failed.args.stepName: argument name "stepName" must be snake_case`}},
		{"argument twice", `
step_failed:
  en: "{step} failed"
  args: { step: string, step: int }
`, []string{`step_failed.args.step: argument "step" is declared twice`}},
		{"unknown kind", `
step_failed:
  en: "{step} failed after {seconds}"
  args: { step: string, seconds: float }
`, []string{`step_failed.args.seconds: argument "seconds" has kind "float", which is not one of string, int, duration_ms, time_ms, text, text_list`}},
		{"placeholder not declared", `
step_failed:
  en: "{step} failed in {phase}"
  args: { step: string }
`, []string{`step_failed.en: placeholder {phase} names argument "phase", which args does not declare`}},
		{"argument not used", `
step_failed:
  en: "{step} failed"
  args: { step: string, phase: text }
`, []string{`step_failed.args.phase: argument "phase" is declared but the template does not use it`}},
		{"unclosed brace", `
step_failed:
  en: "{step failed"
  args: { step: string }
`, []string{`step_failed.en: a "{" opens a placeholder that is not closed`, `step_failed.args.step: argument "step" is declared but`}},
		{"stray closing brace", `
step_failed:
  en: "{step} failed }"
  args: { step: string }
`, []string{`step_failed.en: a "}" closes no placeholder`}},
		{"nested braces", `
step_failed:
  en: "{{step}} failed"
  args: { step: string }
`, []string{`step_failed.en: a "{" opens a placeholder that is not closed`, `step_failed.en: a "}" closes no placeholder`}},
		{"empty placeholder", `
step_failed:
  en: "{} failed"
`, []string{`step_failed.en: placeholder {} is not a snake_case argument name`}},
		{"placeholder with spaces", `
step_failed:
  en: "{ step } failed"
  args: { step: string }
`, []string{`step_failed.en: placeholder { step } is not a snake_case argument name`}},
		{"no template", `
step_failed:
  args: { step: string }
`, []string{`step_failed.en: missing`}},
		{"unknown key", `
step_failed:
  en: "Failed"
  es: "Falló"
`, []string{`step_failed.es: unknown key`}},
		{"where field missing", `
step_failed:
  en: "Failed"
  where: [RpcError.details]
`, []string{`step_failed.where[0]: field RpcError.details does not exist in the KoeWire schema`}},
		{"where message field missing", `
step_failed:
  en: "Failed"
  where: [engine.notice.title]
`, []string{`step_failed.where[0]: field engine.notice.title does not exist in the KoeWire schema`}},
		{"where field not Text", `
step_failed:
  en: "Failed"
  where: [RpcError.detail, RpcError.message]
`, []string{`step_failed.where[1]: field RpcError.message is not of type Text`}},
		{"where message field not Text", `
step_failed:
  en: "Failed"
  where: [resync.last_seq]
`, []string{`step_failed.where[0]: field resync.last_seq is not of type Text`}},
		{"where method field not Text", `
step_failed:
  en: "Failed"
  where: [engine.ping.result.ts]
`, []string{`step_failed.where[0]: field engine.ping.result.ts is not of type Text`}},
		{"where twice", `
step_failed:
  en: "Failed"
  where: [RpcError.detail, RpcError.detail]
`, []string{`step_failed.where[1]: field RpcError.detail is listed twice`}},
		{"not a map", `
- step_failed
`, []string{"the catalog is a map of code → entry"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyKoeWire(t, ruleFiles...)
			writeTexts(t, dir, tc.texts)
			_, err := Load(dir)
			if err == nil {
				t.Fatal("Load accepted the invalid catalog")
			}
			for _, w := range append([]string{textsFile + ": "}, tc.want...) {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error does not mention %q:\n%v", w, err)
				}
			}
			if code, out := runKoegen("-check", "-root", repoRoot, "-schema", dir); code == 0 || !strings.Contains(out, err.Error()) {
				t.Errorf("koegen -check did not report the catalog error: %s", out)
			}
		})
	}
}

// TestTextsMissing: the catalog is part of the schema; without it Load fails.
func TestTextsMissing(t *testing.T) {
	dir := copyKoeWire(t)
	if err := os.Remove(filepath.Join(dir, textsFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), textsFile) {
		t.Fatalf("got %v, want an error naming %s", err, textsFile)
	}
}
