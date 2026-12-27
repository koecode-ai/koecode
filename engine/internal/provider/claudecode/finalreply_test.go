// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

const replyMark = "(mark)"

// newReplyTestSession is a hook session with its provider's id record.
func newReplyTestSession(t *testing.T) *session {
	t.Helper()
	s := newHookTestSession(t)
	s.p = &Provider{}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// emitted is what the session emitted so far, without bare hook events: a
// mark is pushed after it, so no clock decides that nothing else came.
func emitted(t *testing.T, s *session) []provider.Event {
	t.Helper()
	s.Queue.Push(provider.Event{Text: replyMark})
	var out []provider.Event
	for {
		ev, ok := nextEvent(t, s, 5*time.Second)
		if !ok {
			t.Fatal("the session's events stopped before the mark")
		}
		switch {
		case ev.Kind == 0 && ev.Text == replyMark:
			return out
		case ev.Kind != 0:
			out = append(out, ev)
		}
	}
}

func readPrompt(s *session, uuid, text string) {
	s.onTranscript(TranscriptEvent{Kind: TranscriptUserPrompt, Text: text, ID: uuid})
}

func readReply(s *session, itemID, text string) {
	s.onTranscript(TranscriptEvent{Kind: TranscriptAssistantText, Text: text, ID: itemID})
}

func stopWith(s *session, final string) {
	s.OnHook(tuihooks.HookEvent{HookEventName: "Stop", LastAssistantMessage: final, Raw: []byte(`{"hook_event_name":"Stop"}`)})
}

// TestStopEmitsTheFinalReplyNotYetRead: the CLI posts Stop before it writes
// the final message to the transcript, but the hook carries it. The Stop
// emits it, and the end of the turn right after, at once, so no reply comes
// after its turn's end.
func TestStopEmitsTheFinalReplyNotYetRead(t *testing.T) {
	s := newReplyTestSession(t)
	readPrompt(s, "P1", "hola")
	readReply(s, "A1", "un intermedio")
	stopWith(s, "  adiós\n")

	got := emitted(t, s)
	if k := eventKinds(got); k != "response,response,procEnd" {
		t.Fatalf("events = %s, want response,response,procEnd", k)
	}
	if got[0].Text != "un intermedio" || got[1].Text != "adiós" || got[1].ID == "" || got[1].HookName != "" {
		t.Fatalf("replies = %+v, %+v", got[0], got[1])
	}
	if got[2].HookName != "Stop" {
		t.Fatalf("the end of the turn is not the Stop's: %+v", got[2])
	}
}

// TestTheFinalReplyLineIsNotASecondReply: the line of a reply emitted from
// Stop, read later, is no second chat item; the live chat and History name
// the reply with the same id.
func TestTheFinalReplyLineIsNotASecondReply(t *testing.T) {
	s := newReplyTestSession(t)
	readPrompt(s, "P1", "hola")
	stopWith(s, "adiós")
	got := emitted(t, s)
	if k := eventKinds(got); k != "response,procEnd" {
		t.Fatalf("events = %s, want response,procEnd", k)
	}
	id := got[0].ID

	readReply(s, "L1", "adiós")
	if got := emitted(t, s); len(got) != 0 {
		t.Fatalf("the reply's line was emitted again: %+v", got)
	}
	if mid := s.prompts().get("L1"); mid != id {
		t.Fatalf("the line is paired to %q, want %q", mid, id)
	}

	jsonl := []byte(`{"type":"user","uuid":"P1","timestamp":"2026-11-21T10:00:00Z","message":{"role":"user","content":"hola"}}
{"type":"assistant","uuid":"L1","parentUuid":"P1","timestamp":"2026-11-21T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"adiós"}]}}
`)
	var replies []koewire.ChatItem
	for _, it := range ParseHistory(jsonl, "S", "", 10, s.prompts().get) {
		if it.Kind == koewire.ChatItemKindAssistant {
			replies = append(replies, it)
		}
	}
	if len(replies) != 1 || replies[0].ID != id || replies[0].Assistant.Text != "adiós" {
		t.Fatalf("History's replies = %+v, want one named %q", replies, id)
	}
}

// TestStopAfterTheFinalReplyWasRead: a final reply the transcript already
// gave is not emitted again by the Stop.
func TestStopAfterTheFinalReplyWasRead(t *testing.T) {
	s := newReplyTestSession(t)
	readPrompt(s, "P1", "hola")
	readReply(s, "A1", "listo")
	stopWith(s, "listo")
	got := emitted(t, s)
	if k := eventKinds(got); k != "response,procEnd" || got[0].ID != "A1" {
		t.Fatalf("events = %s (%+v), want the transcript's reply and the end", k, got)
	}
}

// TestTwoTurnsEndingWithTheSameReply: the boundary is the transcript's
// prompt line, so a turn that ends with the previous turn's text still
// gets its own reply, and a later reply with the same text as a Stop's
// whose line never came is still a reply.
func TestTwoTurnsEndingWithTheSameReply(t *testing.T) {
	s := newReplyTestSession(t)
	readPrompt(s, "P1", "uno")
	readReply(s, "A1", "hecho")
	stopWith(s, "hecho")
	if k := eventKinds(emitted(t, s)); k != "response,procEnd" {
		t.Fatalf("first turn: events = %s", k)
	}

	readPrompt(s, "P2", "dos")
	stopWith(s, "hecho")
	got := emitted(t, s)
	if k := eventKinds(got); k != "response,procEnd" || got[0].ID == "A1" {
		t.Fatalf("second turn: events = %s (%+v), want its own reply from the Stop", k, got)
	}
	readReply(s, "A2", "hecho")
	if got := emitted(t, s); len(got) != 0 {
		t.Fatalf("second turn: the reply's line was emitted again: %+v", got)
	}

	readPrompt(s, "P3", "tres")
	stopWith(s, "otra vez")
	if k := eventKinds(emitted(t, s)); k != "response,procEnd" {
		t.Fatalf("third turn: events = %s", k)
	}
	// The line of «otra vez» never came; the next turn's reply with the
	// same text is its own.
	readPrompt(s, "P4", "cuatro")
	readReply(s, "A4", "otra vez")
	if got := emitted(t, s); eventKinds(got) != "response" || got[0].ID != "A4" {
		t.Fatalf("fourth turn: events = %+v, want its reply", got)
	}
}
