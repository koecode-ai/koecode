// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package guide

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// catalog is the illustrations' asset catalog, from this folder.
var catalog = filepath.Join("..", "..", "apple", "Shared", "Assets.xcassets", "Guide")

func loadSource(t *testing.T) *Source {
	t.Helper()
	src, err := Load(os.DirFS("source"))
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func generate(t *testing.T, src *Source, target string) Output {
	t.Helper()
	out, err := Generate(src, target)
	if err != nil {
		t.Fatalf("generating %s: %v", target, err)
	}
	return out
}

func TestSourcePassesEveryRule(t *testing.T) {
	for _, p := range Validate(loadSource(t), Options{Assets: catalog}) {
		t.Error(p)
	}
}

func TestEmbeddedSourceIsTheFolder(t *testing.T) {
	embedded, err := Load(Embedded())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(embedded, loadSource(t)) {
		t.Fatal("the embedded source differs from source/: rebuild the package")
	}
	for _, target := range []string{"full", "motor"} {
		out, err := Render(target)
		if err != nil {
			t.Fatal(err)
		}
		if !out.Equal(generate(t, loadSource(t), target)) {
			t.Errorf("Render(%q) differs from generating source/", target)
		}
	}
}

func TestOutputIsDeterministic(t *testing.T) {
	for _, target := range Targets() {
		first := generate(t, loadSource(t), target)
		second := generate(t, loadSource(t), target)
		if !first.Equal(second) {
			t.Errorf("%s: two generations differ", target)
		}
		dir := filepath.Join(t.TempDir(), target)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "guide-old.en.md"), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := WriteDir(dir, first); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != len(first) {
			t.Errorf("%s: WriteDir left %d files for %d outputs (an old page stayed?)", target, len(entries), len(first))
		}
	}
}

func TestEveryTargetHasEveryPageInEachLanguage(t *testing.T) {
	src := loadSource(t)
	for _, target := range Targets() {
		out := generate(t, src, target)
		ix, err := out.Index()
		if err != nil {
			t.Fatal(err)
		}
		if ix.Target != target || ix.Schema != Schema {
			t.Errorf("%s: index says target %q, schema %d", target, ix.Target, ix.Schema)
		}
		want := map[string]bool{OutputIndexFile: true}
		for _, p := range ix.Pages() {
			if p.HasBody() {
				for _, lang := range ix.Languages {
					want[OutputName(p.ID, lang)] = true
				}
			}
		}
		// Every page of the source, but the ones only for platforms the target does not serve.
		served := map[string]bool{}
		for _, p := range ix.Platforms {
			served[p.ID] = true
		}
		for _, p := range src.Index.Pages() {
			reaches := len(p.Platforms) == 0
			for _, platform := range p.Platforms {
				reaches = reaches || served[platform]
			}
			if _, has := ix.Page(p.ID); has != reaches {
				t.Errorf("%s: has %s: %v, want %v", target, p.ID, has, reaches)
			}
		}
		for _, name := range out.Names() {
			if !want[name] {
				t.Errorf("%s: %s is not in its index", target, name)
			}
			delete(want, name)
			text := string(out[name])
			if strings.Contains(text, "\n:::") || strings.HasPrefix(text, ":::") {
				t.Errorf("%s/%s: a block fence reached the output", target, name)
			}
		}
		for name := range want {
			t.Errorf("%s: %s is missing", target, name)
		}
	}
}

func TestTargetsGetOnlyTheirBlocks(t *testing.T) {
	src := loadSource(t)
	all := func(out Output) string {
		var b strings.Builder
		for _, name := range out.Names() {
			b.Write(out[name])
		}
		return b.String()
	}
	apple, android, desktop := all(generate(t, src, "apple")), all(generate(t, src, "android")), all(generate(t, src, "desktop"))
	full, motor := all(generate(t, src, "full")), all(generate(t, src, "motor"))

	// No purchase content in the apps of the stores, nor in the engine's guide.
	for name, text := range map[string]string{"apple": apple, "android": android, "motor": motor} {
		for _, word := range []string{"price", "precio", "trial"} {
			if strings.Contains(strings.ToLower(text), strings.ToLower(word)) {
				t.Errorf("%s: «%s» reached a target without purchase content", name, word)
			}
		}
	}
	// Symbols and extra illustrations: kept where the app draws them, gone without a trace elsewhere.
	for name, text := range map[string]string{"android": android, "desktop": desktop, "motor": motor} {
		if strings.Contains(text, "sf:") || strings.Contains(text, "![") {
			t.Errorf("%s: markup of a symbol or an illustration is left", name)
		}
		if strings.Contains(text, "()") {
			t.Errorf("%s: an icon left empty parentheses", name)
		}
	}
	if !strings.Contains(apple, "![](sf:waveform)") {
		t.Error("apple: the inline symbols are gone")
	}
	// Platform blocks reach only the platforms they name.
	if !strings.Contains(desktop, "Ctrl+Shift+A") || strings.Contains(apple, "Ctrl+Shift+A") || strings.Contains(android, "Ctrl+Shift+A") {
		t.Error("the Ctrl shortcuts must reach the desktop guide only")
	}
	if strings.Contains(desktop, "⌘") || strings.Contains(android, "⌘") {
		t.Error("the ⌘ shortcuts reached a guide outside Apple")
	}
	if !strings.Contains(apple, "⌘?") || !strings.Contains(full, "⌘?") {
		t.Error("the Mac's shortcuts are missing from the Apple or the full guide")
	}
	// Labels: only where a target serves more platforms than a block covers.
	if strings.Contains(android, "**Android**") || strings.Contains(desktop, "**Windows and Linux**") {
		t.Error("a single-platform target got a platform label")
	}
	if !strings.Contains(full, "\n**Windows and Linux**\n") || !strings.Contains(apple, "\n**Mac**\n") {
		t.Error("the multi-platform targets have no platform labels")
	}
	if strings.Contains(apple, "Windows and Linux**") {
		t.Error("apple: a label names a platform the target does not serve")
	}
}

// The engine's guide is read by agents: no markup of the apps is left, and a link to another page becomes its
// text and the id app_guide takes, which is a page of the target.
func TestMotorWritesLinksAsPageIDs(t *testing.T) {
	src := loadSource(t)
	out := generate(t, src, "motor")
	ix, err := out.Index()
	if err != nil {
		t.Fatal(err)
	}
	full := generate(t, src, "full")
	link := regexp.MustCompile("\\(→ `([^`]*)`\\)")
	ids := 0
	for _, name := range out.Names() {
		if name == OutputIndexFile {
			continue
		}
		text := string(out[name])
		if strings.Contains(text, "koe-guide:") || strings.Contains(text, "sf:") || strings.Contains(text, "](") {
			t.Errorf("motor %s: markup of the apps is left", name)
		}
		for _, m := range link.FindAllStringSubmatch(text, -1) {
			ids++
			if _, ok := ix.Page(m[1]); !ok {
				t.Errorf("motor %s: the page id %q is not in the target's index", name, m[1])
			}
		}
		if want := strings.Count(string(full[name]), "](koe-guide:"); want != len(link.FindAllString(text, -1)) {
			t.Errorf("motor %s: %d links in the full guide, %d page ids", name, want, len(link.FindAllString(text, -1)))
		}
	}
	if ids == 0 {
		t.Fatal("the source has links between pages: the motor guide shows none")
	}
	if !strings.Contains(string(out["guide-agents.en.md"]), "MCP servers (→ `mcp`)") {
		t.Errorf("agents: want the link to MCP servers as «MCP servers (→ `mcp`)»:\n%s", out["guide-agents.en.md"])
	}
}

// labelSource is a small source to look at the labels closely.
func labelSource(t *testing.T, en string) *Source {
	t.Helper()
	src := loadSource(t)
	src.Files = map[string]string{}
	for _, p := range src.Index.Pages() {
		if p.HasBody() {
			src.Files[FileName(p.ID, "en")] = "Text.\n"
			src.Files[FileName(p.ID, "es")] = "Texto.\n"
		}
	}
	src.Files["koe.en.md"] = en
	src.Files["koe.es.md"] = en
	return src
}

func TestLabelGoesAfterTheHeading(t *testing.T) {
	src := labelSource(t, "Intro.\n- item\n::: mac\n## Title\n\nBody.\n:::\n::: ios\n- phone\n:::\n::: mac ios watch\nEvery Apple device.\n:::\n")
	out := generate(t, src, "apple")
	got := string(out["guide-koe.en.md"])
	want := "Intro.\n- item\n## Title\n\n**Mac**\n\nBody.\n\n**iPhone and iPad**\n\n- phone\nEvery Apple device.\n"
	if got != want {
		t.Errorf("apple:\n%q\nwant\n%q", got, want)
	}
	got = string(generate(t, src, "android")["guide-koe.en.md"])
	if got != "Intro.\n- item\n" {
		t.Errorf("android: %q", got)
	}
}

func TestSymbolsGoWithoutATrace(t *testing.T) {
	cases := map[string]string{
		"the waveform ![](sf:waveform) button":     "the waveform button",
		"![](sf:plus) Add":                         "Add",
		"- ![orange](sf:circle.fill) **Orange**":   "- **Orange**",
		"| **Close** (![](sf:xmark.circle)) | x |": "| **Close** | x |",
		"ends with ![](sf:gear)":                   "ends with",
		"no symbol here  ":                         "no symbol here  ",
	}
	for in, want := range cases {
		if got := stripSymbols(in); got != want {
			t.Errorf("stripSymbols(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPurchaseWordAllowsTheVoiceTest(t *testing.T) {
	for line, want := range map[string]string{
		"Haz la **Prueba de voz** en Configuración.": "",
		"Empieza la prueba de 14 días.":              "prueba de",
		"La prueba de voz y la prueba de la app.":    "prueba de",
		"Buy it from Settings.":                      "Buy",
	} {
		if got := PurchaseWord(line); got != want {
			t.Errorf("PurchaseWord(%q) = %q, want %q", line, got, want)
		}
	}
}
