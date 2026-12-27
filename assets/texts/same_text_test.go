// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"strings"
	"testing"
)

func normalized(t *testing.T, msg string) (string, bool) {
	t.Helper()
	nodes, err := ParseMessage(msg)
	if err != nil {
		t.Fatalf("%q: %v", msg, err)
	}
	return SameText(nodes)
}

// Each rule of the normalization: two texts that differ only in it are the same text.
func TestSameTextNormalization(t *testing.T) {
	same := []struct{ rule, a, b string }{
		{"case", "Show less", "show Less"},
		{"spaces", "Show less", "  Show   less "},
		{"punctuation", "Show less.", "Show less!"},
		{"ellipsis", "Cancel…", "Cancel..."},
		{"ellipsis and none", "Cancel…", "Cancel"},
		{"quotes", "Delete “{name}”?", "Delete \"{name}\""},
		{"apostrophes", "Don’t ask", "Don't ask"},
		{"final colon", "Port:", "Port"},
		{"placeholders without names", "{done} of {total}", "{count} of {limit}"},
		{"plural argument and #", "{count, plural, one {# line} other {# lines}}", "{n, plural, other {{n} lines} one {{n} line}}"},
	}
	for _, c := range same {
		a, okA := normalized(t, c.a)
		b, okB := normalized(t, c.b)
		if !okA || !okB || a != b {
			t.Errorf("%s: %q reads %q and %q reads %q, want the same", c.rule, c.a, a, c.b, b)
		}
	}
	different := [][2]string{
		{"Re-pair", "Repair"},
		{"Show less", "Show fewer"},
		{"{name} of {total}", "{name} or {total}"},
		{"{count, plural, one {# line} other {# lines}}", "{count} lines"},
	}
	for _, c := range different {
		a, _ := normalized(t, c[0])
		b, _ := normalized(t, c[1])
		if a == b {
			t.Errorf("%q and %q both read %q, want them apart", c[0], c[1], a)
		}
	}
	// A format with no letter outside its markers is left out; one with a unit is not.
	for msg, want := range map[string]bool{"{position}/{total}": false, "+{count}": false, "{n} 1": false, "{n} ms": true, "{count, plural, one {#} other {#}}": false} {
		if _, ok := normalized(t, msg); ok != want {
			t.Errorf("%q: has letters %v, want %v", msg, ok, want)
		}
	}
}

func TestSameTextGroupWithoutReason(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_cancel": "Cancel…",
  "plan_start": "Start plan"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_cancel": "Cancelar…",
  "plan_start": "Lanzar plan"`)
	cat, probs := load(t, fs)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	groups := SameTextGroups(cat)
	if len(groups) != 1 || groups[0].Reasoned() || len(groups[0].Entries) != 2 || groups[0].Entries[0].Key != "cancel" || groups[0].Entries[1].Key != "plan_cancel" {
		t.Fatalf("groups %+v", groups)
	}
	report := SameTextReport(groups)
	if len(report) != 1 || report[0] != "same text without a reason: «Cancel»: cancel, plan_cancel" {
		t.Fatalf("report %q", report)
	}
}

func TestSameTextGroupWithReason(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_cancel": "Cancel:",
  "@plan_cancel": {"x-same-text-reason": "Stops a plan's run."},
  "plan_start": "Start plan"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_cancel": "Detener",
  "plan_start": "Lanzar plan"`)
	cat, probs := load(t, fs)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	// One key with its reason is not enough: the group still lacks the other's.
	report := SameTextReport(SameTextGroups(cat))
	if len(report) != 1 || report[0] != "same text without a reason: «Cancel»: cancel, plan_cancel (no x-same-text-reason: cancel)" {
		t.Fatalf("report %q", report)
	}
	fs = edit(t, fs, "common.en.arb", `"cancel": "Cancel",`, `"cancel": "Cancel",
  "@cancel": {"x-same-text-reason": "The generic button of every dialog."},`)
	cat, probs = load(t, fs)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	groups := SameTextGroups(cat)
	if len(groups) != 1 || !groups[0].Reasoned() {
		t.Fatalf("groups %+v", groups)
	}
	want := []string{
		"same text: «Cancel»: cancel, plan_cancel",
		"  cancel: The generic button of every dialog.",
		"  plan_cancel: Stops a plan's run.",
	}
	if got := SameTextReport(groups); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("report:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A reason on a key that no other key shares its English with is stale, and fails check.
func TestRuleSameTextReasonStale(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan",
  "@plan_start": {"x-same-text-reason": "Starts a plan."}`)
	expect(t, fs, "plans.en.arb", "plan_start", "x-same-text-reason, but no other key has its English text")
	// A format the report leaves out is in no group either.
	fs = edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_position": "{position}/{total}",
  "@plan_position": {"placeholders": {"position": {"type": "int"}, "total": {"type": "int"}}, "x-same-text-reason": "A position."},
  "plan_start": "Start plan"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_position": "{position}/{total}",
  "plan_start": "Lanzar plan"`)
	expect(t, fs, "plans.en.arb", "plan_position", "x-same-text-reason, but no other key has its English text")
	fs = edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan",
  "@plan_start": {"x-same-text-reason": ""}`)
	expect(t, fs, "plans.en.arb", "plan_start", "x-same-text-reason must be a non-empty string")
}
