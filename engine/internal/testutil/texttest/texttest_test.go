// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texttest

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// What is for an agent is found in the engine's own words of a text, and
// not in what its arguments say, at any depth: a path or a title written as
// an identifier is nobody's tool.
func TestTextForAnAgent(t *testing.T) {
	path := "/tmp/a_test_folder/plan_copy"
	cases := []struct {
		name string
		text koewire.Text
		want string
	}{
		{"a path written as an identifier", texts.PlanStopGitFailed(path, "exit status 1: index_lock"), ""},
		{"a nested text's arguments", texts.AlertPlanStepStopped(3, "answer_step", texts.PlanStopGitFailed(path, "skip it")), ""},
		{"a list of nested texts", texts.PlanErrorUnreviewed([]koewire.Text{texts.PlanStepRef(1, "get_plan"), texts.PlanStepRef(2, "`step`")}), ""},
		{"an agent's own words", texts.PlanStopQuestion("Shall I call answer_step?"), ""},
		{"a tool in the engine's words", koewire.Text{Code: "x", Text: "Call answer_step of " + path, Args: map[string]any{"path": path}}, "answer_step"},
		{"a parameter in the engine's words", koewire.Text{Code: "x", Text: "Give `step` in " + path, Args: map[string]any{"path": path}}, "`"},
		{"how a stop is answered", koewire.Text{Code: "x", Text: "It failed. Answer it to try again."}, "Answer it"},
		{"how a stop is skipped", koewire.Text{Code: "x", Text: "It failed: skip it."}, "skip it"},
	}
	for _, c := range cases {
		if got := TextForAnAgent(c.text); got != c.want {
			t.Errorf("%s: %q is for an agent in %q, want %q", c.name, got, c.text.Text, c.want)
		}
	}
	if got := Differs(texts.PlanStepRef(4, "Block"), map[string]any{"number": 4, "title": "Block"}); got != "" {
		t.Errorf("the arguments it has differ: %s", got)
	}
	if got := Differs(texts.PlanStepRef(4, "Block"), map[string]any{"number": 5, "title": "Block", "other": "x"}); got != "number is 4, want 5; other is <nil>, want x" {
		t.Errorf("the arguments that differ: %s", got)
	}
}

// A template is checked without the names of its arguments, which are
// written as identifiers are and no client shows.
func TestTemplateForAnAgent(t *testing.T) {
	if word := TemplateForAnAgent("Step #{number} writes the contract of step #{holder_number} “{holder_title}”."); word != "" {
		t.Errorf("the name of an argument was taken for a parameter: %q", word)
	}
	if word := TemplateForAnAgent("Raise {limit} with max_added_steps."); word != "max_added_steps" {
		t.Errorf("a parameter in a template was not found: %q", word)
	}
}
