// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plantemplates_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/plantemplates"
)

// builtIns are the templates the binary carries, by name.
var builtIns = []string{"document", "research", plantemplates.SoftwareFull, "software-light"}

// reviewLevels are the levels of checks the review of each one writes:
// the software's runs the default, and a text's only its contract's.
var reviewLevels = map[string]string{"document": "contract", "research": "contract", plantemplates.SoftwareFull: "", "software-light": ""}

// skeletonStep is what these tests read of a step of a skeleton.
type skeletonStep struct {
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	Template string `json:"template"`
	// Checkpoint is nil when the skeleton does not write it.
	Checkpoint *bool          `json:"checkpoint"`
	CheckLevel string         `json:"check_level"`
	Steps      []skeletonStep `json:"steps"`
}

// walk calls visit with every step of steps, the ones they hold included.
func walk(steps []skeletonStep, visit func(skeletonStep)) {
	for _, s := range steps {
		visit(s)
		walk(s.Steps, visit)
	}
}

// The templates of the binary are read by the reader of all the others,
// and each can be served: a guide of a few lines, when to use it, and a
// skeleton whose steps all carry the template's name, with a contract step
// and a review in it, the contract step with its checkpoint written.
func TestBuiltInTemplatesAreServed(t *testing.T) {
	list, notes := plantemplates.Read(isList, plantemplates.BuiltIn())
	if len(notes) > 0 {
		t.Fatalf("notes %q, want none", notes)
	}
	var names []string
	for _, tpl := range list {
		names = append(names, tpl.Name)
		if tpl.Problem != "" || tpl.Origin != plantemplates.BuiltInOrigin {
			t.Errorf("%s: origin %s, problem %q", tpl.Name, tpl.Origin, tpl.Problem)
			continue
		}
		if lines := strings.Count(tpl.Guide, "\n"); lines > 40 {
			t.Errorf("%s: its guide has %d lines, and it is to be read before planning: up to 40", tpl.Name, lines)
		}
		for _, part := range []string{"## What to adapt", "## What not to remove"} {
			if !strings.Contains(tpl.Guide, part) {
				t.Errorf("%s: its guide has no «%s»", tpl.Name, part)
			}
		}
		var steps []skeletonStep
		if err := json.Unmarshal(tpl.Steps, &steps); err != nil {
			t.Fatalf("%s: %v", tpl.Name, err)
		}
		kinds := map[string]int{}
		walk(steps, func(s skeletonStep) {
			kinds[s.Kind]++
			if s.Template != tpl.Name {
				t.Errorf("%s: its step %q has the template %q, want its own name", tpl.Name, s.Title, s.Template)
			}
			// The checkpoint its guide says not to remove is written in
			// the skeleton, for whoever plans to see what that is; it is
			// also what a contract step has when nothing is said.
			if s.Kind == "contract" && (s.Checkpoint == nil || !*s.Checkpoint) {
				t.Errorf("%s: its contract step %q does not write `checkpoint`: true", tpl.Name, s.Title)
			}
			if s.Kind == "review" && s.CheckLevel != reviewLevels[tpl.Name] {
				t.Errorf("%s: its review %q has `check_level` %q, want %q", tpl.Name, s.Title, s.CheckLevel, reviewLevels[tpl.Name])
			}
		})
		if kinds["contract"] != 1 || kinds["review"] != 1 {
			t.Errorf("%s: %d contract steps and %d reviews, want one of each", tpl.Name, kinds["contract"], kinds["review"])
		}
	}
	if !slices.Equal(names, builtIns) {
		t.Errorf("built-in templates %q, want %q", names, builtIns)
	}
}

// The documents of «software-full» are Spec Kit's three and their licence.
func TestSoftwareFullCarriesItsDocuments(t *testing.T) {
	list, _ := plantemplates.Read(isList, plantemplates.BuiltIn())
	i := slices.IndexFunc(list, func(tpl plantemplates.Template) bool { return tpl.Name == plantemplates.SoftwareFull })
	if i < 0 {
		t.Fatal("no " + plantemplates.SoftwareFull)
	}
	heads := map[string]string{
		"plan-template.md":     "# Implementation Plan",
		"spec-kit-LICENSE.txt": "Vendored from https://github.com/github/spec-kit",
		"spec-template.md":     "# Feature Specification",
		"tasks-template.md":    "---",
	}
	if len(list[i].Documents) != len(heads) {
		t.Fatalf("%d documents, want %d", len(list[i].Documents), len(heads))
	}
	for _, d := range list[i].Documents {
		if head, ok := heads[d.Name]; !ok || !strings.HasPrefix(d.Text, head) {
			t.Errorf("document %s starts with %.40q, want %q", d.Name, d.Text, head)
		}
	}
}
