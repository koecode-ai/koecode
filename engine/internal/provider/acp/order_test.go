// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// orderTools is how many tool calls the turn of TestTurnEndsAfterItsUpdates
// makes: their events overflow the session's event buffer
// (agentkit.EventBuffer), so the handler waits on the engine while the
// session/prompt answer is already read.
const orderTools = 200

// TestTurnEndsAfterItsUpdates: an agent that streams replies between many
// tool calls, the last one in several chunks, and then answers
// session/prompt has its turn end only after all of them: every reply is
// handed whole and every tool reported before EvProcessingFinished, and
// nothing of the turn comes after it. The provider waits for nothing
// after the answer (no Flush, no timer): the connection hands the answer
// after the updates the agent wrote before it.
func TestTurnEndsAfterItsUpdates(t *testing.T) {
	var steps []script.Step
	var want []string
	for i := range orderTools {
		chunk := fmt.Sprintf("part %d.", i)
		want = append(want, chunk)
		id := fmt.Sprintf("tool-%d", i)
		steps = append(steps,
			script.Step{Text: chunk},
			script.Step{ToolCall: &script.ToolCall{ID: id, Title: "Read", Kind: "read", Status: "in_progress"}},
			script.Step{ToolUpdate: &script.ToolCall{ID: id, Status: "completed", Text: "ok"}},
		)
	}
	// The last reply is open when the answer comes: the turn's end hands it.
	last := []string{"the ", "end ", "of ", "the ", "turn."}
	for _, c := range last {
		steps = append(steps, script.Step{Text: c})
	}
	want = append(want, strings.Join(last, ""))
	r := newRig(t, script.Script{Turns: []script.Turn{{When: "go", Steps: steps}}})
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	if n := len(of(evs, provider.EvToolFinished)); n != orderTools {
		t.Errorf("%d tools finished before the turn ended, want %d", n, orderTools)
	}
	var replies []string
	for _, ev := range of(evs, provider.EvResponse) {
		replies = append(replies, ev.Text)
	}
	if !slices.Equal(replies, want) {
		got := ""
		if len(replies) > 0 {
			got = replies[len(replies)-1]
		}
		t.Errorf("%d replies handed before the end, the last %q; want %d, the last %q", len(replies), got, len(want), want[len(want)-1])
	}
	// The next turn (an echo) gets nothing of the first.
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range until(t, s, provider.EvProcessingFinished) {
		if ev.Kind == provider.EvToolStarted || ev.Kind == provider.EvToolFinished || (ev.Kind == provider.EvResponse && ev.Text != "echo: again") {
			t.Errorf("event of the first turn after its end: %+v", ev)
		}
	}
}

// TestReplayBeforeLoadAnswer: the replay of session/load is handled before
// its answer, so History has every replayed item, and a session that
// reopens the conversation with session/load counts every replayed prompt
// and reply: its next prompt and reply go on from them. No Flush.
func TestReplayBeforeLoadAnswer(t *testing.T) {
	r := newRig(t, script.Script{NoResume: true})
	s := r.mustOpen(provider.SessionConfig{})
	id := until(t, s, provider.EvStarted)[0].AgentSessionID
	texts := []string{"same", "other", "same", "third", "same"}
	for i, text := range texts {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text, MessageID: fmt.Sprintf("m%d", i)}); err != nil {
			t.Fatal(err)
		}
		until(t, s, provider.EvProcessingFinished)
	}
	items, err := s.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2*len(texts) {
		t.Fatalf("history has %d items, want %d: %+v", len(items), 2*len(texts), items)
	}
	for i, text := range texts {
		u, a := items[2*i], items[2*i+1]
		if u.Kind != koewire.ChatItemKindUser || u.ID != fmt.Sprintf("m%d", i) || u.User.Text != text {
			t.Errorf("item %d: %+v", 2*i, u)
		}
		if a.Kind != koewire.ChatItemKindAssistant || a.Assistant.Text != "echo: "+text {
			t.Errorf("item %d: %+v", 2*i+1, a)
		}
	}
	_ = s.Close()

	ps, err := r.Open(r.p, nil, "s2", provider.SessionConfig{Agent: "fake", AgentSessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	until(t, ps, provider.EvStarted)
	if n := len(script.Requests(t, r.log, "session/load")); n != 2 {
		t.Fatalf("session/load sent %d times, want 2 (history, reopen)", n)
	}
	if err := ps.SendPrompt(context.Background(), provider.Prompt{Text: "same"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, ps, provider.EvProcessingFinished)
	// The fourth "same" of the conversation: the reopened numbering
	// counted the three replayed.
	key := promptKey(id, "same", 4)
	if sub := of(evs, provider.EvPromptSubmitted); len(sub) != 1 || sub[0].ID != key {
		t.Fatalf("prompt %+v, want key %s", sub, key)
	}
	rep := of(evs, provider.EvResponse)
	if len(rep) != 1 || rep[0].ID != key+"-r1" {
		t.Fatalf("reply %+v, want id %s-r1", rep, key)
	}
	items, err = ps.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(items); n != 2*len(texts)+2 || items[n-2].ID != key || items[n-1].ID != rep[0].ID {
		t.Errorf("history after the reopen %+v", items)
	}
}
