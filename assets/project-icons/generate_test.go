// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package projecticons

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestTheSwiftEnumIsTheListInItsOrder: one case per icon, in the source's order, its raw value the symbol, the first
// one the default, and each name read from the strings table by the icon's name.
func TestTheSwiftEnumIsTheListInItsOrder(t *testing.T) {
	icons := Icons()
	swift := string(GenerateMac(icons).Files[MacSwift])
	cases := regexp.MustCompile(`(?m)^    case (\w+) = "([^"]+)"$`).FindAllStringSubmatch(swift, -1)
	if len(cases) != len(icons) {
		t.Fatalf("%d cases, %d icons", len(cases), len(icons))
	}
	for i, icon := range icons {
		if cases[i][1] != icon.Name || cases[i][2] != icon.Symbol {
			t.Errorf("case %d is %s = %q, want %s = %q", i+1, cases[i][1], cases[i][2], icon.Name, icon.Symbol)
		}
		want := `case .` + icon.Name + `: return String(localized: "` + icon.Name + `", table: "ProjectIcons")`
		if !strings.Contains(swift, want) {
			t.Errorf("no %s", want)
		}
	}
	if !strings.Contains(swift, "ProjectIcon { ."+icons[0].Name+" }") {
		t.Errorf("the default is not the first icon, %s", icons[0].Name)
	}
	for _, header := range []string{"// SPDX-License-Identifier: GPL-3.0-or-later\n", "// Copyright © 2026 Think Big Labs S.L.\n"} {
		if !strings.Contains(swift, header) {
			t.Errorf("the Swift lacks the licence header line %q", header)
		}
	}
}

// TestEachLanguageHasItsStringsTable: a table per language with every icon's name in that language, escaped.
func TestEachLanguageHasItsStringsTable(t *testing.T) {
	icons := []Icon{{Name: "quote", Symbol: "quote.bubble", EN: `Say "hi" \ bye`, ES: "Cita"}}
	out := GenerateMac(icons)
	if got := string(out.Files[MacStrings("en")]); !strings.Contains(got, `"quote" = "Say \"hi\" \\ bye";`) {
		t.Errorf("English table:\n%s", got)
	}
	if got := string(out.Files[MacStrings("es")]); !strings.Contains(got, `"quote" = "Cita";`) {
		t.Errorf("Spanish table:\n%s", got)
	}
	if len(out.Files) != 1+len(Languages) {
		t.Errorf("%d files, want %d", len(out.Files), 1+len(Languages))
	}
	for _, icon := range Icons() {
		for _, lang := range Languages {
			line := `"` + icon.Name + `" = "` + icon.Text(lang) + `";`
			if !strings.Contains(string(GenerateMac(Icons()).Files[MacStrings(lang)]), line) {
				t.Errorf("%s table lacks %s", lang, line)
			}
		}
	}
}

// TestCheckNamesEveryKindOfDifference: after Write, Check finds nothing; then a stale file, a missing one and an
// extra table are each named, and Write puts it all right again.
func TestCheckNamesEveryKindOfDifference(t *testing.T) {
	root := t.TempDir()
	out := GenerateMac(Icons())
	if err := Write(root, out); err != nil {
		t.Fatal(err)
	}
	if problems, err := Check(root, out); err != nil || len(problems) != 0 {
		t.Fatalf("after Write: %v %v", problems, err)
	}
	full := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	if err := os.WriteFile(full(MacSwift), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(full(MacStrings("es"))); err != nil {
		t.Fatal(err)
	}
	extra := MacStrings("fr")
	if err := os.MkdirAll(filepath.Dir(full(extra)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full(extra), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err := Check(root, out)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range problems {
		got = append(got, p.String())
	}
	want := []string{MacSwift + " is stale", MacStrings("es") + " is missing", extra + " is extra"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if err := Write(root, out); err != nil {
		t.Fatal(err)
	}
	if problems, _ := Check(root, out); len(problems) != 0 {
		t.Errorf("after Write again: %v", problems)
	}
}
