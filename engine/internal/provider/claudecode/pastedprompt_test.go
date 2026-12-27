// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// pastedPrompt is a prompt the engine typed and the CLI took in part for a
// paste, cut at a line break, as its UserPromptSubmit reported it
// (recorded: testdata/pasted).
func pastedPrompt(t *testing.T) (typed, prompt string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "pasted", "newline-at-the-cut.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct{ Typed, Prompt string }
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	return rec.Typed, rec.Prompt
}

// The CLI took part of a prompt the engine typed for a paste, and cut it at
// a line break (recorded: testdata/pasted): its UserPromptSubmit is still
// the engine's prompt, by its message id. Another text, also one wrapped
// the same way, is not.
func TestPastedPromptCutAtALineBreak(t *testing.T) {
	typed, prompt := pastedPrompt(t)
	var accepted []string
	reg := provenance.New(0)
	host := &provenance.Host{Registry: reg, Accepted: func(_, _ string, e provenance.Entry, ok bool) {
		if !ok {
			e.MessageID = "unknown"
		}
		accepted = append(accepted, e.MessageID)
	}}
	s := hooktest.StartServer(t)
	route, err := s.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Host: host}))
	if err != nil {
		t.Fatal(err)
	}
	reg.Record("S1", typed, provenance.Entry{Origin: provenance.Koe("log"), MessageID: "m1"})
	hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", "\n\n<pasted_content id=\"06c7\">\nother text\n</pasted_content id=\"06c7\">\n\nof the user"))
	hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", prompt))
	if len(accepted) != 2 || accepted[0] != "unknown" || accepted[1] != "m1" {
		t.Fatalf("accepted %q, want the user's unknown and the engine's m1", accepted)
	}
}

// The transcript line of such a prompt pairs with the text the engine
// typed, so the history names it as the live chat does.
func TestPastedPromptPairsWithItsLine(t *testing.T) {
	typed, prompt := pastedPrompt(t)
	turn, ok := ParseTurn([]byte(jl(t, userLine(prompt, "uuid", "u1"))))
	if !ok {
		t.Fatal("the line is no prompt")
	}
	var p promptIDs
	p.submitted("S", "another prompt", "m0")
	p.submitted("S", typed, "m1")
	p.written("S", turn.Text, "u1")
	if got := p.get("u1"); got != "m1" {
		t.Fatalf("the line is the prompt %q, want m1", got)
	}
}
