// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"regexp"
	"testing"
)

// argNumberName is a placeholder named by its position (arg1, arg2…), which says nothing of what it is.
var argNumberName = regexp.MustCompile(`^arg[0-9]+$`)

// TestRealCatalog checks the catalog of the repository: it breaks no rule, it has the engine's Spanish and
// the voice, no placeholder is named by its position, and every target generates. The catalog is the
// source: nothing in it comes from an app.
func TestRealCatalog(t *testing.T) {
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
	if len(cat.Engine) == 0 {
		t.Errorf("the catalog has no %s", EngineFileName("es"))
	}
	if cat.Spoken == nil || len(cat.Spoken.Entries) == 0 {
		t.Errorf("the catalog has no voice (%s)", FileName(SpokenArea, Template))
	}
	for _, e := range cat.AllEntries() {
		for _, p := range e.Placeholders {
			if argNumberName.MatchString(p.Name) {
				t.Errorf("%s: %s: the placeholder %q says nothing: name it after what it is", FileName(e.Area, Template), e.Key, p.Name)
			}
		}
	}
	for _, target := range Targets() {
		generate(t, cat, target)
		if _, err := GenerateEngine(cat, nil, target); err != nil {
			t.Errorf("engine %s: %v", target, err)
		}
		if _, err := GenerateSpoken(cat, nil, target); err != nil {
			t.Errorf("spoken %s: %v", target, err)
		}
	}
}
