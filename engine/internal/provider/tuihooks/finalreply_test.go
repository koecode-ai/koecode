// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// The final reply on its own, over any reply channel: a Stop emits the
// reply the channel has not given since the turn's prompt, cleaned as the
// agent cleans it; the line read later is paired to it, not emitted; a
// reply the channel gave already is not emitted again; and the boundary is
// the channel's prompt, so the next turn's same text is a reply again.
func TestFinalReplyOverAChannel(t *testing.T) {
	r := FinalReply{Clean: strings.ToLower}
	var emitted []provider.Event
	emit := func(ev provider.Event) { emitted = append(emitted, ev) }
	pairs := map[string]string{}
	paired := func(line, id string) { pairs[line] = id }
	end := provider.Event{Kind: provider.EvProcessingFinished, AgentSessionID: "a"}

	r.PromptRead()
	r.Read(provider.Event{Kind: provider.EvResponse, Text: "uno", ID: "L1"}, emit, paired)
	r.Stopped("  ADIÓS\n", end, emit)
	if len(emitted) != 2 || emitted[1].Text != "adiós" || emitted[1].ID == "" || emitted[1].AgentSessionID != "a" {
		t.Fatalf("emitted %+v, want the line and the Stop's reply", emitted)
	}
	id := emitted[1].ID
	r.Read(provider.Event{Kind: provider.EvResponse, Text: "adiós", ID: "L2"}, emit, paired)
	if len(emitted) != 2 || pairs["L2"] != id {
		t.Fatalf("the Stop's line was emitted again (%d events) or not paired (%v)", len(emitted), pairs)
	}
	r.Stopped("adiós", end, emit)
	if len(emitted) != 2 {
		t.Fatalf("a reply the channel gave was emitted again: %+v", emitted)
	}

	r.PromptRead()
	r.Stopped("adiós", end, emit)
	if len(emitted) != 3 || emitted[2].ID == id {
		t.Fatalf("the next turn's reply: %+v", emitted)
	}
	r.Stopped("", end, emit)
	if len(emitted) != 3 {
		t.Fatal("an empty final reply was emitted")
	}
}
