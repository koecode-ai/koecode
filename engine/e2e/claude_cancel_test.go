// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestE2EClaudeCancel: a Claude Code turn cancelled while it replies ends
// on the CLI's interruption record, and one cancelled before any output
// ends when the CLI puts its prompt back in the input box. Neither waits
// on a clock; after each the session takes another turn.
func TestE2EClaudeCancel(t *testing.T) {
	e := startEngine(t, script.Script{Turns: [][]script.Step{
		{script.Say("Empiezo"), script.Sleep(60_000), script.Say("no llega"), script.Stop()},
		script.DefaultTurn(),
		{script.Sleep(60_000), script.Say("tampoco llega"), script.Stop()},
		script.DefaultTurn(),
	}})
	s := e.newSession(t, "cancelar")

	cancel := func(prompt string) {
		t.Helper()
		if code, out, errOut := e.client(t, "send", s.ID, prompt); code != 0 {
			t.Fatalf("send: %d\n%s%s", code, out, errOut)
		}
		e.waitState(t, s.ID, "working")
		if code, out, errOut := e.client(t, "cancel", s.ID); code != 0 || !strings.Contains(out, "Cancelled.") {
			t.Fatalf("cancel: %d\n%s%s", code, out, errOut)
		}
		e.waitState(t, s.ID, "ready")
	}
	again := func(prompt string) {
		t.Helper()
		got := clientJSON[client.Turn](t, e, "send", s.ID, prompt, "--wait")
		if got.Outcome != client.OutcomeFinished || got.Response != "Received: "+prompt {
			t.Fatalf("the turn after the cancel: %+v", got)
		}
	}

	cancel("Cuéntame algo largo")
	var replies []string
	for _, it := range clientJSON[koewire.ChatHistoryResult](t, e, "history", s.ID, "--limit", "500").Items {
		if it.Assistant != nil {
			replies = append(replies, it.Assistant.Text)
		}
	}
	if strings.Join(replies, "|") != "Empiezo" {
		t.Fatalf("replies after the cancel: %q", replies)
	}
	again("sigue")

	// The prompt back in the box ends the turn, and the engine empties
	// the box: the next prompt reaches the agent alone.
	cancel("Antes de responder")
	if log := readFile(e.fakeLog); !strings.Contains(log, "turn dropped") || !strings.Contains(log, "input cleared") {
		t.Fatalf("the dropped turn's box was not emptied:\n%s", log)
	}
	again("otra vez")
}
