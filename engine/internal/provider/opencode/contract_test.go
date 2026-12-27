// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// TestContract: OpenCode's sessions keep provider.Session's contract
// (providertest.CheckContract). Two requests are open, each about a tool
// part: each is answered by its id, and an answer naming none is for
// neither.
func TestContract(t *testing.T) {
	providertest.CheckContract(t, providertest.Contract{
		Idle: func(t *testing.T) provider.Session { return (&fakeAPI{}).session(t, provider.SessionConfig{}) },
		Asking: func(t *testing.T) (provider.Session, string, string) {
			s := (&fakeAPI{}).session(t, provider.SessionConfig{})
			s.mapper.mu.Lock()
			defer s.mapper.mu.Unlock()
			for _, r := range []Request{{ID: "per_1", Part: "prt_1"}, {ID: "per_2", Part: "prt_2"}} {
				r.sessionID = testRoot
				s.mapper.ask(r, provider.Event{Kind: provider.EvPermissionRequested})
			}
			return s, "per_1", "per_2"
		},
	})
}

// turnEndEvents is the turn providertest.CheckTurnEnd plays, as OpenCode
// 2's events of session root (user the prompt's message, reply the
// agent's step): the prompt delivered, a tool that ends, two that do not, a
// subagent's session that runs and a reply left open, then the execution's
// end, a late success of a tool the end closed and a step's usage.
func turnEndEvents(t *testing.T, root, user, reply string) []string {
	ev := func(typ string, data map[string]any) string {
		data["sessionID"] = root
		return string(event(t, typ, data))
	}
	tool := func(call string) []string {
		return []string{
			ev(evToolInputStarted, map[string]any{"assistantMessageID": reply, "id": call, "name": "shell"}),
			ev(evToolCalled, map[string]any{"assistantMessageID": reply, "id": call, "input": map[string]any{"command": "ls " + call}}),
		}
	}
	evs := []string{
		ev(evInboxEnqueued, map[string]any{"inboxID": user, "item": map[string]any{"type": "user", "payload": map[string]any{"text": "Run the commands."}}}),
		ev(evExecutionStarted, map[string]any{}),
		ev(evInboxDelivered, map[string]any{"inboxID": user}),
		ev(evStepStarted, map[string]any{"assistantMessageID": reply, "model": map[string]any{"id": "model", "providerID": "scripted"}}),
	}
	evs = append(evs, tool("call_5")...)
	evs = append(evs, ev(evToolSuccess, map[string]any{"assistantMessageID": reply, "id": "call_5", "content": []map[string]any{{"type": "text", "text": "a.txt"}}}))
	evs = append(evs, tool("call_9")...)
	evs = append(evs, tool("call_1")...)
	evs = append(evs,
		string(event(t, evSessionCreated, map[string]any{"sessionID": "ses_child", "parentID": root, "agent": "general"})),
		string(event(t, evExecutionStarted, map[string]any{"sessionID": "ses_child"})),
		ev(evTextDelta, map[string]any{"assistantMessageID": reply, "ordinal": 4, "delta": providertest.TurnEndReply}),
		ev(evStepEnded, map[string]any{"assistantMessageID": reply, "tokens": map[string]any{"input": 12, "output": 8}}),
		ev(evExecutionSucceeded, map[string]any{}),
		ev(evToolSuccess, map[string]any{"assistantMessageID": reply, "id": "call_9", "content": []map[string]any{{"type": "text", "text": "late"}}}),
		ev(evStepEnded, map[string]any{"assistantMessageID": "msg_after", "tokens": map[string]any{"input": 1}}),
	)
	return evs
}

// TestTurnEnd: an OpenCode turn ends as every provider's does
// (providertest.CheckTurnEnd), through the one end of a turn: its reply
// left open, its tools left open failed in the order they started, its
// subagent left running, then processing_finished; the late success of a tool
// it closed reports nothing. Its files come with each step's end, not at
// the turn's.
func TestTurnEnd(t *testing.T) {
	const user = "msg_000000000001TurnEndUser"
	evs := turnEndEvents(t, recordings.Session, user, "msg_000000000002TurnEndReply")
	b := recordings.Script("A turn that ends with a reply, two tools and a subagent open.", user, evs...)
	recording := filepath.Join(t.TempDir(), "turn_end"+recordings.Ext)
	if err := os.WriteFile(recording, b, 0o600); err != nil {
		t.Fatal(err)
	}
	providertest.CheckTurnEnd(t, providertest.TurnEnd{
		Open: func(t *testing.T) provider.Session {
			s, err := newRig(t, script.EnvRecording+"="+recording).open("s1", provider.SessionConfig{Model: "scripted/model"})
			if err != nil {
				t.Fatal(err)
			}
			providertest.NextEvent(t, s)
			return s
		},
		Subagents: true,
		After:     provider.EvUsage,
	})
}

// TestReplies: OpenCode's replies reach the session once and whole
// (providertest.CheckReplies). The scripts are real recordings: text with
// another answer streamed in providertest.MinChunks deltas, and abort (a
// slow answer cut by POST …/interrupt).
func TestReplies(t *testing.T) {
	providertest.CheckReplies(t, providertest.Replies{
		Open: func(t *testing.T, sc providertest.Script) provider.Session {
			var recording string
			switch sc {
			case providertest.ScriptChunked:
				b, err := recordings.Retext("text", recordedReply(t, "text"), providertest.Chunks(providertest.ChunkedReply, providertest.MinChunks))
				if err != nil {
					t.Fatal(err)
				}
				recording = filepath.Join(t.TempDir(), string(sc)+recordings.Ext)
				if err := os.WriteFile(recording, b, 0o600); err != nil {
					t.Fatal(err)
				}
			case providertest.ScriptCut:
				recording = "abort"
			default:
				t.Skip("no recording of OpenCode writing, using a tool and writing again; TestMapperRepliesAroundATool keeps the order")
			}
			r := newRig(t, script.EnvRecording+"="+recording)
			s, err := r.open("s1", provider.SessionConfig{Model: "scripted/model"})
			if err != nil {
				t.Fatal(err)
			}
			providertest.NextEvent(t, s)
			return s
		},
		Sent: func(t *testing.T, ps provider.Session) string {
			s, want := ps.(*session), recordedReply(t, "abort")
			// The cut reply is named by its message and ordinal, as the
			// recording has them.
			rec, err := recordings.Load("abort")
			if err != nil {
				t.Fatal(err)
			}
			d := firstRecorded(t, rec, evTextDelta, func(textDelta) bool { return true })
			cutPart := replyKey(d.AssistantMessageID, d.Ordinal)
			testutil.Eventually(t, "the cut answer's deltas", 5*time.Second, func() bool {
				s.mapper.mu.Lock()
				defer s.mapper.mu.Unlock()
				return s.mapper.turn.Replies.Text(cutPart) == want
			})
			return want
		},
		CutDelivers: true,
	})
}
