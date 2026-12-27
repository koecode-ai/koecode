// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"slices"
	"testing"

	"koecode.ai/agenticons"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/wire/koewire"
)

// catalogIDs are the ids of the engine's agent catalogue, taken from the engine itself: the native providers
// (Kind of every built-in agent but ACP's, without Describe, which looks at the machine) and the ACP agents it
// ships with (a catalogue without a user file holds only those).
func catalogIDs(t *testing.T) []string {
	t.Helper()
	var ids []string
	for _, a := range Agents(Options{}) {
		if k := a.Kind(); k != koewire.AgentProviderAcp {
			ids = append(ids, string(k))
		}
	}
	cat, err := acp.NewCatalog(acp.CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range cat.Snapshot() {
		if info.Origin == provider.AgentIncluded {
			ids = append(ids, info.ID)
		}
	}
	return ids
}

// uncovered returns the problems of the ids against the icon source: an id that neither has its icon nor is
// recorded as drawing the generic one because of its brand, and an id that takes the reserved name of the generic
// icon.
func uncovered(src *agenticons.Source, ids []string) []string {
	var problems []string
	for _, id := range ids {
		switch {
		case id == agenticons.GenericID:
			problems = append(problems, id+": is the reserved id of the generic icon")
		case !src.Covers(id):
			problems = append(problems, id+": has no icon in assets/agents/icons and no generic decision in its attributions")
		}
	}
	return problems
}

// TestCatalogAgentsHaveIcons: every agent of the catalogue has its icon in the common source, or is recorded there
// as drawing the generic one, so the apps never miss one.
func TestCatalogAgentsHaveIcons(t *testing.T) {
	src, err := agenticons.Load(agenticons.Icons)
	if err != nil {
		t.Fatalf("assets/agents/icons is not valid:\n%v", err)
	}
	ids := catalogIDs(t)
	for _, want := range []string{"claude_code", "opencode", "codex", "gemini"} {
		if !slices.Contains(ids, want) {
			t.Fatalf("the catalogue ids %v miss %q: catalogIDs no longer reads the engine's catalogue", ids, want)
		}
	}
	for _, p := range uncovered(src, ids) {
		t.Error(p)
	}
}

// TestUncoveredNamesTheID: an id the source does not account for (one added to the catalogue without its SVG) and
// the reserved generic id are reported by name.
func TestUncoveredNamesTheID(t *testing.T) {
	src, err := agenticons.Load(agenticons.Icons)
	if err != nil {
		t.Fatal(err)
	}
	got := uncovered(src, []string{"claude_code", "not-an-agent", agenticons.GenericID})
	want := []string{
		"not-an-agent: has no icon in assets/agents/icons and no generic decision in its attributions",
		"generic: is the reserved id of the generic icon",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("uncovered = %q, want %q", got, want)
	}
}
