// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

// queuedLine is the line the CLI (2.1.325) writes for a prompt the user
// wrote while the agent worked: no "user" line and no UserPromptSubmit,
// only this attachment, when the running turn takes the prompt.
func queuedLine(uuid string, prompt string) string {
	return `{"parentUuid":"p","isSidechain":false,"attachment":{"type":"queued_command","prompt":` + prompt +
		`,"source_uuid":"s","delivery_id":"d","commandMode":"prompt","origin":{"kind":"human"},"timestamp":"2026-11-15T17:29:57.626Z","humanTurn":true},` +
		`"type":"attachment","uuid":"` + uuid + `","timestamp":"2026-11-15T17:29:57.626Z","rendered":[{"content":"<system-reminder>…</system-reminder>"}],"renderedRole":"system"}`
}

const taskNotificationLine = `{"isSidechain":false,"attachment":{"type":"queued_command","prompt":"<task-notification>\n<task-id>b1</task-id>\n</task-notification>",` +
	`"commandMode":"task-notification","origin":{"kind":"task-notification","producer":"session-task"}},"type":"attachment","uuid":"tn","timestamp":"2026-11-15T17:29:58Z"}`

func TestQueuedPromptInTranscript(t *testing.T) {
	evs := ParseTranscriptLine([]byte(queuedLine("q1", `"no, en android no"`)), time.Time{})
	if len(evs) != 1 || evs[0].Kind != TranscriptUserPrompt || !evs[0].Queued || evs[0].Text != "no, en android no" || evs[0].ID != "q1" {
		t.Fatalf("queued prompt = %+v", evs)
	}
	// With an image, the prompt is its text blocks.
	evs = ParseTranscriptLine([]byte(queuedLine("q2", `[{"type":"text","text":"[Image #3] ¿achata las fotos?"},{"type":"image","source":{}}]`)), time.Time{})
	if len(evs) != 1 || evs[0].Text != "[Image #3] ¿achata las fotos?" {
		t.Fatalf("queued prompt with an image = %+v", evs)
	}
	// What the app typed while the agent worked is not the user's.
	evs = ParseTranscriptLine([]byte(queuedLine("q3", `"`+provenance.AppMessageTag+` Wake digest"`)), time.Time{})
	if len(evs) != 1 || evs[0].Kind != TranscriptPeerMessage || !evs[0].Queued || evs[0].PeerKind != koewire.ChatPeerKindApp || evs[0].Peer.Body != "Wake digest" {
		t.Fatalf("queued app message = %+v", evs)
	}
	// A queued task notification is no prompt: it only says the task ended.
	if evs := ParseTranscriptLine([]byte(taskNotificationLine), time.Time{}); len(evs) != 1 || evs[0].Kind != TranscriptTaskEnded || evs[0].ID != "b1" {
		t.Fatalf("task notification = %+v", evs)
	}
}

func TestQueuedPromptInHistory(t *testing.T) {
	jsonl := strings.Join([]string{
		`{"type":"user","uuid":"u1","timestamp":"2026-11-15T17:29:51Z","message":{"role":"user","content":"creo que en android si se ve"}}`,
		queuedLine("q1", `"no, en android no"`),
		taskNotificationLine,
		queuedLine("q2", `"solo si salgo y entro"`),
	}, "\n")
	promptID := func(uuid string) string {
		if uuid == "q2" {
			return "m2"
		}
		return ""
	}
	items := ParseHistory([]byte(jsonl), "S", "", 100, promptID)
	var got []string
	for _, it := range items {
		if it.User != nil {
			got = append(got, it.ID+":"+it.User.Text)
		}
	}
	want := []string{"u1:creo que en android si se ve", "q1:no, en android no", "m2:solo si salgo y entro"}
	if strings.Join(got, "|") != strings.Join(want, "|") || len(items) != 3 {
		t.Fatalf("history = %v (%d items)", got, len(items))
	}
}

// A prompt the running turn took gets its client id from the engine's
// provenance (consumed, as by the hook), or its line's uuid; the history
// names it the same way. One the hook already reported is not repeated.
func TestQueuedPromptAbsorbed(t *testing.T) {
	reg := provenance.New(0)
	s := newHookTestSession(t)
	defer s.Close()
	s.p = &Provider{}
	s.Host = &provenance.Host{Registry: reg}

	reg.Record("S", "solo si salgo y entro", provenance.Entry{Origin: provenance.Device("mac", "Mac"), MessageID: "m2"})
	s.onTranscript(TranscriptEvent{Kind: TranscriptUserPrompt, Text: "solo si salgo y entro", ID: "q2", Queued: true})
	ev, ok := nextEvent(t, s, time.Second)
	if !ok || ev.Kind != provider.EvPromptAbsorbed || ev.MessageID != "m2" || ev.Text != "solo si salgo y entro" {
		t.Fatalf("sent with an id: %+v (%v)", ev, ok)
	}
	if reg.Len("S") != 0 || s.prompts().get("q2") != "m2" {
		t.Fatalf("provenance %d, history id %q", reg.Len("S"), s.prompts().get("q2"))
	}

	s.onTranscript(TranscriptEvent{Kind: TranscriptUserPrompt, Text: "no, en android no", ID: "q1", Queued: true})
	if ev, ok := nextEvent(t, s, time.Second); !ok || ev.Kind != provider.EvPromptAbsorbed || ev.MessageID != "q1" {
		t.Fatalf("typed in the terminal: %+v (%v)", ev, ok)
	}

	s.prompts().submitted("S", "ya lo dijo el hook", "h1")
	s.onTranscript(TranscriptEvent{Kind: TranscriptUserPrompt, Text: "ya lo dijo el hook", ID: "q3", Queued: true})
	if ev, ok := nextEvent(t, s, 100*time.Millisecond); ok {
		t.Fatalf("a prompt the hook reported came again: %+v", ev)
	}
	if s.prompts().get("q3") != "h1" {
		t.Fatalf("history id %q", s.prompts().get("q3"))
	}
}

// A prompt typed in the terminal has no client id: the hook's event gets a
// new one, and its transcript line the same one in the history.
func TestTypedPromptGetsAnID(t *testing.T) {
	s := newHookTestSession(t)
	defer s.Close()
	s.p = &Provider{}
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "desde el terminal", Raw: []byte(`{"hook_event_name":"UserPromptSubmit"}`)})
	var submitted provider.Event
	for submitted.Kind != provider.EvPromptSubmitted {
		ev, ok := nextEvent(t, s, time.Second)
		if !ok {
			t.Fatal("no prompt event")
		}
		submitted = ev
	}
	if submitted.MessageID == "" {
		t.Fatal("the typed prompt has no id")
	}
	s.onTranscript(TranscriptEvent{Kind: TranscriptUserPrompt, Text: "desde el terminal", ID: "u1"})
	if got := s.prompts().get("u1"); got != submitted.MessageID {
		t.Fatalf("history id %q, live %q", got, submitted.MessageID)
	}
}
