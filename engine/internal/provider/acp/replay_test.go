// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// emptyChunk is an agent_message_chunk with no text and no messageId.
var emptyChunk = json.RawMessage(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":""}}`)

// replayScript is a conversation whose replay holds every case the walk
// numbers: a prompt text repeated, replies with and without the agent's
// messageId, tool calls between reply chunks and an empty, id-less chunk
// after a tool call (followed by another tool call, so counting it would
// shift the next reply's id).
var replayScript = script.Script{NoResume: true, Turns: []script.Turn{
	{When: "same", Steps: []script.Step{
		{Text: "one"},
		{ToolCall: &script.ToolCall{ID: "tool-1", Status: "completed"}},
		{Update: emptyChunk},
		{ToolCall: &script.ToolCall{ID: "tool-2", Status: "completed"}},
		{Text: "two, "},
		{Text: "in two chunks"},
	}},
	{When: "other", Steps: []script.Step{
		{Text: "with ", MessageID: "msg-b"},
		{Text: "an id", MessageID: "msg-b"},
		{ToolCall: &script.ToolCall{ID: "tool-3", Status: "completed"}},
		{Update: emptyChunk},
		{Text: "without"},
		{Text: "another id", MessageID: "msg-c"},
	}},
}}

// TestReplayNumbering: a conversation reopened with session/load and its
// history, both walked by the one replayWalk, name the replayed prompts
// and replies as the live session named them; a reply after the reopen
// goes on from the replay's numbering, and the history read after it has
// it with the same ids.
func TestReplayNumbering(t *testing.T) {
	r := newRig(t, replayScript)
	s := r.mustOpen(provider.SessionConfig{})
	id := until(t, s, provider.EvStarted)[0].AgentSessionID
	texts := []string{"same", "other", "same"}
	type turn struct {
		prompt  string
		replies []provider.Event
		// thread are the turn's replies and tool calls (their start), in
		// order.
		thread []provider.Event
	}
	var live []turn
	for i, text := range texts {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text, MessageID: fmt.Sprintf("m%d", i)}); err != nil {
			t.Fatal(err)
		}
		evs := until(t, s, provider.EvProcessingFinished)
		sub := of(evs, provider.EvPromptSubmitted)
		if len(sub) != 1 {
			t.Fatalf("turn %d: prompts %+v", i, sub)
		}
		var thread []provider.Event
		for _, ev := range evs {
			if ev.Kind == provider.EvResponse || ev.Kind == provider.EvToolStarted {
				thread = append(thread, ev)
			}
		}
		live = append(live, turn{prompt: sub[0].ID, replies: of(evs, provider.EvResponse), thread: thread})
	}
	if n := len(live[0].replies); n != 2 {
		t.Fatalf("first turn: %d replies, want 2: %+v", n, live[0].replies)
	}
	if n := len(live[1].replies); n != 3 || live[1].replies[0].ID != "msg-b" || live[1].replies[2].ID != "msg-c" {
		t.Fatalf("second turn's replies %+v", live[1].replies)
	}
	if live[0].prompt == live[2].prompt {
		t.Fatalf("a repeated prompt text has one key: %s", live[0].prompt)
	}

	// want is the history the live turns make: each prompt (by its
	// message id), its replies by id and text and its tool calls by their
	// toolCallId, in order.
	var want []koewire.ChatItem
	for i, lt := range live {
		want = append(want, koewire.ChatItem{ID: fmt.Sprintf("m%d", i), Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: texts[i]}})
		for _, ev := range lt.thread {
			if ev.Kind == provider.EvToolStarted {
				want = append(want, koewire.ChatItem{ID: ev.ToolUseID, Kind: koewire.ChatItemKindTool})
				continue
			}
			want = append(want, koewire.ChatItem{ID: ev.ID, Kind: koewire.ChatItemKindAssistant, Assistant: &koewire.ChatAssistant{Text: ev.Text}})
		}
	}
	items, err := s.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	checkItems(t, "history", items, want)
	_ = s.Close()

	ps, err := r.Open(r.p, nil, "s2", provider.SessionConfig{Agent: "fake", AgentSessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	until(t, ps, provider.EvStarted)
	if err := ps.SendPrompt(context.Background(), provider.Prompt{Text: "same", MessageID: "m3"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, ps, provider.EvProcessingFinished)
	// The third "same" of the conversation: the reopened numbering counted
	// the two replayed.
	key := promptKey(id, "same", 3)
	if sub := of(evs, provider.EvPromptSubmitted); len(sub) != 1 || sub[0].ID != key {
		t.Fatalf("prompt after the reopen %+v, want key %s", sub, key)
	}
	// The new agent process plays the first turn of the script again (its
	// played turns are its own): two replies around the tool calls.
	rep := of(evs, provider.EvResponse)
	if len(rep) != 2 || rep[0].ID != key+"-r1" || rep[1].ID != key+"-r2" {
		t.Fatalf("replies after the reopen %+v, want ids %s-r1, -r2", rep, key)
	}
	want = append(want, koewire.ChatItem{ID: "m3", Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: "same"}})
	for _, ev := range rep {
		want = append(want, koewire.ChatItem{ID: ev.ID, Kind: koewire.ChatItemKindAssistant, Assistant: &koewire.ChatAssistant{Text: ev.Text}})
	}
	items, err = ps.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	checkItems(t, "history after the reopen", items, want)
}

// checkItems compares the ids, kinds and texts of a history with want.
func checkItems(t *testing.T, what string, got, want []koewire.ChatItem) {
	t.Helper()
	text := func(it koewire.ChatItem) string {
		switch {
		case it.User != nil:
			return it.User.Text
		case it.Assistant != nil:
			return it.Assistant.Text
		}
		return ""
	}
	if len(got) != len(want) {
		t.Fatalf("%s has %d items, want %d: %+v", what, len(got), len(want), got)
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Kind != want[i].Kind || text(got[i]) != text(want[i]) {
			t.Errorf("%s item %d: %s %v %q, want %s %v %q", what, i,
				got[i].ID, got[i].Kind, text(got[i]), want[i].ID, want[i].Kind, text(want[i]))
		}
	}
}
