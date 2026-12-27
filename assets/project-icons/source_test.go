// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package projecticons

import (
	"os"
	"strings"
	"testing"
)

// TestTheSourceFollowsItsRules: icons.json parses and every icon is named in every language.
func TestTheSourceFollowsItsRules(t *testing.T) {
	data, err := os.ReadFile("icons.json")
	if err != nil {
		t.Fatal(err)
	}
	icons, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(icons) < 2 {
		t.Fatalf("%d icons", len(icons))
	}
	for _, icon := range icons {
		for _, lang := range Languages {
			if icon.Text(lang) == "" {
				t.Errorf("%s has no %s name", icon.Name, lang)
			}
		}
	}
}

// TestTheFirstIconIsTheFolder: the first icon is the default, and folder.fill is
// what projects store without a choice: the engine and the apps write it for a
// new project, and the app's old data (engine/internal/appimport) has it fixed.
// Putting another icon first would change every such project's icon.
func TestTheFirstIconIsTheFolder(t *testing.T) {
	if got := Icons()[0].Symbol; got != "folder.fill" {
		t.Errorf("the first icon is %s, not folder.fill", got)
	}
}

// TestIconsIsTheEmbeddedFile: what the engine reads is the file on disk, in its order, and a copy the caller may
// change.
func TestIconsIsTheEmbeddedFile(t *testing.T) {
	data, _ := os.ReadFile("icons.json")
	onDisk, _ := Parse(data)
	got := Icons()
	if len(got) != len(onDisk) {
		t.Fatalf("%d icons embedded, %d on disk", len(got), len(onDisk))
	}
	for i := range got {
		if got[i] != onDisk[i] {
			t.Errorf("icon %d: %+v embedded, %+v on disk", i+1, got[i], onDisk[i])
		}
	}
	got[0].Name = "changed"
	if Icons()[0].Name == "changed" {
		t.Error("Icons returns the package's own slice")
	}
}

// TestEachRuleRefusesWhatBreaksIt: every rule of Parse catches a sample that breaks it.
func TestEachRuleRefusesWhatBreaksIt(t *testing.T) {
	good := `{"name": "folder", "symbol": "folder.fill", "en": "Folder", "es": "Carpeta"}`
	cases := map[string]struct{ json, want string }{
		"not a list":        {`{}`, "cannot unmarshal"},
		"empty":             {`[]`, "no icon"},
		"unknown field":     {`[{"name": "a", "symbol": "a", "en": "A", "es": "A", "fr": "A"}]`, "unknown field"},
		"two values":        {`[` + good + `] []`, "more than one"},
		"upper-case name":   {`[{"name": "Folder", "symbol": "folder.fill", "en": "Folder", "es": "Carpeta"}]`, "lower-case letters"},
		"name with a digit": {`[{"name": "1st", "symbol": "folder.fill", "en": "Folder", "es": "Carpeta"}]`, "starting with a letter"},
		"keyword":           {`[{"name": "default", "symbol": "folder.fill", "en": "Folder", "es": "Carpeta"}]`, "Swift keyword"},
		"repeated name":     {`[` + good + `, {"name": "folder", "symbol": "doc.fill", "en": "Doc", "es": "Doc"}]`, "icon 1's too"},
		"bad symbol":        {`[{"name": "folder", "symbol": "Folder Fill", "en": "Folder", "es": "Carpeta"}]`, "not an SF Symbol"},
		"repeated symbol":   {`[` + good + `, {"name": "doc", "symbol": "folder.fill", "en": "Doc", "es": "Doc"}]`, "symbol \"folder.fill\" is icon 1's"},
		"no English":        {`[{"name": "folder", "symbol": "folder.fill", "es": "Carpeta"}]`, "en name"},
		"padded Spanish":    {`[{"name": "folder", "symbol": "folder.fill", "en": "Folder", "es": " Carpeta"}]`, "es name"},
		"two lines":         {`[{"name": "folder", "symbol": "folder.fill", "en": "Fol\nder", "es": "Carpeta"}]`, "en name"},
	}
	for name, c := range cases {
		_, err := Parse([]byte(c.json))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", name, err, c.want)
		}
	}
	if _, err := Parse([]byte(`[` + good + `]`)); err != nil {
		t.Errorf("a good list: %v", err)
	}
}
