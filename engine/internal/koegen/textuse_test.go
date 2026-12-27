// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFiles writes files (path relative to root → content) under root.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		path := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTextUse: a code counts as used only when engine code calls its
// constructor: not the generated package, not a _test.go, not testdata nor
// a nested module. The error names every unused code and its constructor.
func TestTextUse(t *testing.T) {
	m, err := Load(koewireDir)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{} // code → constructor
	funcs, err := textCodeNames(m, "Go", goName, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range m.Texts {
		codes[e.Code] = funcs[i]
	}
	const imp = `"koecode.ai/engine/internal/wire/koewire/texts"`
	use := func(pkg, alias, fn string) string {
		return "package " + pkg + "\n\nimport " + alias + " " + imp + "\n\nvar _ = " + strings.TrimSpace(alias+"."+fn) + "\n"
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod": "module koecode.ai/engine\n\ngo 1.26.0\n",
		// Used by engine code, through an import alias.
		"internal/a/a.go": "package a\n\nimport tx " + imp + "\n\nfunc f() { _ = tx.AlertPlanAgentHeld(\"Codex\", tx.PlanErrorPlanNotFound()); _ = tx.PlanErrorPlanNotLaunched() }\n",
		// Not engine code.
		"internal/a/a_test.go":                          use("a", "texts", "PlanErrorNoSteps"),
		"internal/wire/koewire/texts/texts_gen.go":      "package texts\n\nvar _ = PlanErrorNoSteps\n",
		"internal/a/testdata/x.go":                      use("x", "texts", "PlanErrorNoSteps"),
		"tools/other/go.mod":                            "module other\n",
		"tools/other/o.go":                              use("o", "texts", "PlanErrorNoSteps"),
		"internal/b/b.go":                               "package b\n\n// texts.PlanErrorNoSteps() is only named in a comment.\n",
		"internal/c/c.go":                               "package c\n\nimport _ " + imp + "\n",
		"internal/d/d.go":                               "package d\n\nfunc PlanErrorNoSteps() {}\n",
		"internal/wire/koewire/texts/fallback_extra.go": "package texts\n\nfunc g() { _ = PlanErrorNoSteps() }\n",
	})
	err = CheckTextUse(root, m)
	want := "plan_error_no_steps (texts." + codes["plan_error_no_steps"] + ")"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("CheckTextUse = %v, want it to name %s", err, want)
	}
	for _, code := range []string{"alert_plan_agent_held", "plan_error_plan_not_found", "plan_error_plan_not_launched"} {
		if strings.Contains(err.Error(), code) {
			t.Errorf("used code %s reported unused: %v", code, err)
		}
	}

	// Used once engine code calls it, here through a dot import. The rest
	// of the catalog, which the files above do not use, is referenced in
	// another file.
	writeFiles(t, root, map[string]string{"internal/e/e.go": "package e\n\nimport . " + imp + "\n\nvar _ = PlanErrorNoSteps()\n"})
	var rest strings.Builder
	rest.WriteString("package e\n\nimport tx " + imp + "\n\n")
	for _, fn := range codes {
		rest.WriteString("var _ = tx." + fn + "\n")
	}
	writeFiles(t, root, map[string]string{"internal/e/rest.go": rest.String()})
	if err := CheckTextUse(root, m); err != nil {
		t.Errorf("all used: %v", err)
	}
}

// TestTextUseNotTheEngine: a root without the engine's go.mod (a copy of
// the schema alone) has no engine code: ErrNoEngineModule.
func TestTextUseNotTheEngine(t *testing.T) {
	m, err := Load(koewireDir)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := CheckTextUse(root, m); !errors.Is(err, ErrNoEngineModule) {
		t.Errorf("no go.mod: %v, want ErrNoEngineModule", err)
	}
	writeFiles(t, root, map[string]string{"go.mod": "module example.com/other\n"})
	if err := CheckTextUse(root, m); !errors.Is(err, ErrNoEngineModule) {
		t.Errorf("another module: %v, want ErrNoEngineModule", err)
	}
}

// TestCheckTextUse: koegen -check on the engine fails when the
// catalog has a code no engine code uses, naming it.
func TestCheckTextUse(t *testing.T) {
	dir := copyKoeWire(t)
	b, err := os.ReadFile(filepath.Join(dir, textsFile))
	if err != nil {
		t.Fatal(err)
	}
	writeTexts(t, dir, string(b)+"\ntest_never_used:\n  en: \"Never used\"\n")
	code, out := runKoegen("-check", "-root", repoRoot, "-schema", dir)
	if code == 0 || !strings.Contains(out, "test_never_used (texts.TestNeverUsed)") {
		t.Fatalf("koegen -check = %d, want a failure naming test_never_used:\n%s", code, out)
	}
	for _, used := range []string{"alert_plan_agent_held", "plan_error_no_steps"} {
		if strings.Contains(out, used+" (") {
			t.Errorf("a used code is reported: %s", out)
		}
	}
}
