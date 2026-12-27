// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// update rewrites the golden outputs: go test -run TestGolden -update. Read the diff before committing it.
var update = flag.Bool("update", false, "rewrite testdata/golden/<target> from the fixture")

const goldenSource = "testdata/golden/source"

func loadGolden(t *testing.T, dir string) *Catalog {
	t.Helper()
	cat, probs, err := Load(os.DirFS(dir), platforms(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) > 0 {
		t.Fatalf("the fixture breaks a rule:\n%v", probs)
	}
	return cat
}

func generate(t *testing.T, cat *Catalog, target string) Output {
	t.Helper()
	out, err := Generate(cat, nil, target)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestGolden compares every target's output for the fixture, byte by byte, with testdata/golden/<target>.
// The fixture has an apostrophe, quotes, a new line, a literal %, a leading @ and ?, < and &, spaces that
// aapt2 would collapse, two placeholders in the reverse order in Spanish, a plural with a # and a
// platform-limited key.
func TestGolden(t *testing.T) {
	cat := loadGolden(t, goldenSource)
	for _, target := range Targets() {
		out := generate(t, cat, target)
		dir := filepath.Join("testdata/golden", target)
		if *update {
			if err := WriteDir(dir, out); err != nil {
				t.Fatal(err)
			}
			continue
		}
		var files []string
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				files = append(files, filepath.ToSlash(rel))
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(files)
		if strings.Join(files, " ") != strings.Join(out.Names(), " ") {
			t.Fatalf("%s: files %v, want %v", target, out.Names(), files)
		}
		for _, name := range files {
			want, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out[name], want) {
				t.Errorf("%s/%s differs from the golden file:\n%s", target, name, out[name])
			}
		}
	}
}

func TestApplePlatformFilter(t *testing.T) {
	cat := loadGolden(t, goldenSource)
	out := generate(t, cat, "apple")
	for _, platform := range []string{"mac", "ios", "watch"} {
		has := bytes.Contains(out[platform+"/en.lproj/Localizable.strings"], []byte(`"click_to_open"`))
		if has != (platform == "mac") {
			t.Errorf("click_to_open, x-platforms [mac], on %s: %v", platform, has)
		}
	}
	for _, target := range []string{"android", "desktop"} {
		for name, data := range generate(t, cat, target) {
			if bytes.Contains(data, []byte("click_to_open")) {
				t.Errorf("%s/%s has click_to_open, a [mac] key", target, name)
			}
		}
	}
	if _, ok := out["watch/en.lproj/InfoPlist.strings"]; ok {
		t.Error("the watch gets no InfoPlist.strings")
	}
}

func TestApplePercent(t *testing.T) {
	cat := loadGolden(t, goldenSource)
	pairs, err := ReadStrings(generate(t, cat, "apple")["ios/en.lproj/Localizable.strings"])
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range pairs {
		got[p.Key] = p.Value
	}
	want := map[string]string{
		"actual_size":  "Actual size (100%)", // no arguments: Apple shows it as written
		"percent_used": "%1$lld%% used",
		"two_args":     "%1$@ moved to %2$@",
		"apostrophe":   `Don't "quote" me`,
		"escapes":      "A < B & C\nNext line",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestStringsdictReadsBack(t *testing.T) {
	cat := loadGolden(t, goldenSource)
	plurals, err := ReadStringsdict(generate(t, cat, "apple")["mac/es.lproj/Localizable.stringsdict"])
	if err != nil {
		t.Fatal(err)
	}
	f := plurals["files_count"]
	if f["one"] != "%2$lld archivo en %1$@" || f["many"] != "%2$lld de archivos en %1$@" || f["other"] != "%2$lld archivos en %1$@" {
		t.Fatalf("files_count reads %v", f)
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	for _, target := range Targets() {
		a := generate(t, loadGolden(t, goldenSource), target)
		b := generate(t, loadGolden(t, goldenSource), target)
		if len(a) != len(b) {
			t.Fatalf("%s: %d and %d files", target, len(a), len(b))
		}
		for name := range a {
			if !bytes.Equal(a[name], b[name]) {
				t.Fatalf("%s/%s differs between two runs", target, name)
			}
		}
	}
}

// TestWriteDirLeavesNothingBehind generates, removes a key from the catalog and generates again in the same
// folder: the key is gone, and so is a file the folder had.
func TestWriteDirLeavesNothingBehind(t *testing.T) {
	src := t.TempDir()
	for _, name := range []string{"common.en.arb", "common.es.arb", "glossary.json"} {
		data, err := os.ReadFile(filepath.Join(goldenSource, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range Targets() {
		out := filepath.Join(t.TempDir(), "out")
		if err := WriteDir(out, generate(t, loadGolden(t, src), target)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "stray.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, lang := range []string{"en", "es"} {
			p := filepath.Join(src, "common."+lang+".arb")
			data, _ := os.ReadFile(p)
			var kept []string
			for _, line := range strings.Split(string(data), "\n") {
				if !strings.HasPrefix(line, `  "question_start"`) {
					kept = append(kept, line)
				}
			}
			_ = os.WriteFile(p, []byte(strings.Join(kept, "\n")), 0o644)
		}
		if err := WriteDir(out, generate(t, loadGolden(t, src), target)); err != nil {
			t.Fatal(err)
		}
		err := filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if d.Name() == "stray.txt" {
				t.Errorf("%s: stray.txt stayed", target)
			}
			data, _ := os.ReadFile(p)
			if bytes.Contains(data, []byte("question_start")) {
				t.Errorf("%s: %s still has question_start", target, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		// Put the key back for the next target.
		for _, lang := range []string{"en", "es"} {
			data, _ := os.ReadFile(filepath.Join(goldenSource, "common."+lang+".arb"))
			_ = os.WriteFile(filepath.Join(src, "common."+lang+".arb"), data, 0o644)
		}
	}
}

func TestGenerateRefusesProblems(t *testing.T) {
	cat, probs := load(t, edit(t, validFS(), "plans.en.arb", `"Start plan"`, `"Start {plan}"`))
	if _, err := Generate(cat, probs, "android"); err == nil || !strings.Contains(err.Error(), "plan_start") {
		t.Fatalf("want the problems, got %v", err)
	}
}

// TestPluralInATranslationOnly gives a plural to the Spanish text of a key whose English text has none:
// every language of every target gets the same kind of resource for it, a plural, the English text
// being its form other.
func TestPluralInATranslationOnly(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan",
  "plan_wait": "Wait {count} min",
  "@plan_wait": {"placeholders": {"count": {"type": "int"}}}`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_start": "Lanzar plan",
  "plan_wait": "{count, plural, one {Espera # minuto} other {Espera # minutos}}"`)
	cat, probs := load(t, fs)
	if len(probs) > 0 {
		t.Fatalf("the catalog breaks a rule:\n%v", probs)
	}

	android := generate(t, cat, "android")
	for _, dir := range []string{"values", "values-es"} {
		xml := string(android[dir+"/strings.xml"])
		if strings.Contains(xml, `<string name="plan_wait"`) || !strings.Contains(xml, `<plurals name="plan_wait">`) {
			t.Errorf("android %s: plan_wait is not a plural:\n%s", dir, xml)
		}
	}
	if !strings.Contains(string(android["values/strings.xml"]), `<plurals name="plan_wait">
        <item quantity="other">Wait %1$d min</item>
    </plurals>`) {
		t.Errorf("android values: the English text is not the form other:\n%s", android["values/strings.xml"])
	}

	desktop := generate(t, cat, "desktop")
	for _, lang := range []string{"en", "es"} {
		var texts map[string]any
		if err := json.Unmarshal(desktop[lang+".json"], &texts); err != nil {
			t.Fatal(err)
		}
		forms, ok := texts["plan_wait"].(map[string]any)
		if !ok {
			t.Errorf("desktop %s.json: plan_wait is %#v, not a plural", lang, texts["plan_wait"])
			continue
		}
		if lang == "en" && (len(forms) != 1 || forms["other"] != "Wait {0} min") {
			t.Errorf("desktop en.json: plan_wait is %v", forms)
		}
	}

	apple := generate(t, cat, "apple")
	for _, lang := range []string{"en", "es"} {
		dir := "mac/" + lang + ".lproj/"
		if bytes.Contains(apple[dir+"Localizable.strings"], []byte(`"plan_wait"`)) ||
			!bytes.Contains(apple[dir+"Localizable.stringsdict"], []byte("<key>plan_wait</key>")) {
			t.Errorf("apple %s: plan_wait is not a plural", dir)
		}
	}
}
