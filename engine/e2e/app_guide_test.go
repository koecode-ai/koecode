// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// The user guide through `koecode mcp`: a session's agent (fakeclaude)
// reads app_guide from the real binary, built into a temporary folder
// (testbin) and run with the project as its working directory, so the
// guide can only come from what the binary embeds.

import (
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/guide"
)

// purchaseWords are words of buying that no page app_guide serves may
// carry, in either language (the guide's own rule, guide.PurchaseWord,
// is checked as well).
var purchaseWords = []string{"price", "precio", "trial", "get pro", "obtener pro"}

// TestE2EAppGuide: the index, a page in English and in Spanish, an
// unknown page, and every page of the index in both languages without
// purchase content.
func TestE2EAppGuide(t *testing.T) {
	rendered, err := guide.Render("motor")
	if err != nil {
		t.Fatal(err)
	}
	ix, err := rendered.Index()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range ix.Sections {
		for _, p := range s.Pages {
			if p.HasBody() {
				ids = append(ids, p.ID)
			}
		}
	}
	plans, ok := ix.Page("plans")
	if !ok || len(ids) < 2 {
		t.Fatalf("the guide's index has no plans page or too few pages: %v", ids)
	}

	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	calls := []script.MCPToolCall{
		{Name: "app_guide"},
		{Name: "app_guide", Arguments: map[string]any{"page": "plans", "language": "en"}},
		{Name: "app_guide", Arguments: map[string]any{"page": "plans", "language": "es"}},
		{Name: "app_guide", Arguments: map[string]any{"page": "foo"}},
	}
	const fixed = 4
	for _, lang := range []string{"en", "es"} {
		for _, id := range ids {
			calls = append(calls, script.MCPToolCall{Name: "app_guide", Arguments: map[string]any{"page": id, "language": lang}})
		}
	}
	e := startEngine(t, script.Script{Turns: [][]script.Step{{
		{MCP: &script.MCPSession{Out: out, Calls: calls}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}})
	clientJSON[struct{ ID string }](t, e, "project", "create", "Guia", e.cwd)
	s := clientJSON[struct{ ID string }](t, e, "session", "create", "Guia", "--name", "guia")
	e.waitState(t, s.ID, "ready")

	prompt := "Lee la guía"
	turn := clientJSON[client.Turn](t, e, "send", s.ID, prompt, "--wait")
	if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: "+prompt {
		t.Fatalf("turn %+v\n%s", turn, e.logs())
	}

	xs := mcpCalls(t, out, prompt)
	if len(xs) != len(calls) {
		t.Fatalf("%d tools/call recorded, want %d", len(xs), len(calls))
	}
	results := make([]mcpToolResult, len(xs))
	for i, x := range xs {
		if x.Tool != "app_guide" {
			t.Fatalf("call %d is %s, want app_guide", i, x.Tool)
		}
		results[i] = toolResult(t, x)
	}

	// The index: every page with a body, by id, and how to ask for one.
	if r := results[0]; r.IsError || !strings.Contains(r.text(), "- `plans`: "+plans.Title["en"]+"\n") ||
		!strings.Contains(r.text(), "Ask for a page with `page` set to its id") {
		t.Errorf("index: %+v", r)
	}
	for i, lang := range map[int]string{1: "en", 2: "es"} {
		if r := results[i]; r.IsError || !strings.HasPrefix(r.text(), "# "+plans.Title[lang]+"\n\n") {
			t.Errorf("plans (%s): %+v", lang, r)
		}
	}
	if results[1].text() == results[2].text() {
		t.Error("plans is the same text in English and in Spanish")
	}
	if r := results[3]; !r.IsError || !strings.Contains(r.text(), `the guide has no page "foo". Its pages: `) {
		t.Errorf("foo: %+v, want a failure naming it", r)
	}

	// Every page, in both languages: served, and nothing of buying.
	for i, c := range calls[fixed:] {
		r := results[fixed+i]
		page, lang := c.Arguments["page"], c.Arguments["language"]
		if r.IsError || !strings.HasPrefix(r.text(), "# ") {
			t.Errorf("%v (%v): %+v", page, lang, r)
			continue
		}
		low := strings.ToLower(r.text())
		for _, w := range purchaseWords {
			if strings.Contains(low, w) {
				t.Errorf("%v (%v) carries %q:\n%s", page, lang, w, r.text())
			}
		}
		for _, line := range strings.Split(r.text(), "\n") {
			if w := guide.PurchaseWord(line); w != "" {
				t.Errorf("%v (%v) carries the purchase word %q: %s", page, lang, w, line)
			}
		}
	}
}
