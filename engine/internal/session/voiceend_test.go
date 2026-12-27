// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The last prompt a session's agent accepted says whether it was spoken and
// who sent it, from the record the engine made when it typed it: a spoken
// one from a device, then a typed one from another, then the engine's own
// and one nobody sent through the engine. Another session has none.
func TestLastPrompt(t *testing.T) {
	f := newAwaitingFixture(t, false)
	other := newAwaitingFixture(t, false)
	ctx := context.Background()
	phone := provenance.Device("iphone-1", "iPhone")
	mac := provenance.Device("conn-mac", "Mac")

	if _, ok := f.m.LastPrompt(f.id); ok {
		t.Fatal("a last prompt before any")
	}

	send := func(text string, p session.Prompt) {
		t.Helper()
		p.Text = text
		if err := f.m.SendPrompt(ctx, f.id, p); err != nil {
			t.Fatal(err)
		}
	}
	last := func(what string, want session.LastPrompt) {
		t.Helper()
		got, ok := f.m.LastPrompt(f.id)
		if !ok || got != want {
			t.Fatalf("%s: last prompt = %+v %v, want %+v", what, got, ok, want)
		}
	}

	send("qué tal va", session.Prompt{Origin: phone, Voice: true, Language: "es", MessageID: "m1"})
	// Typed into the agent, not accepted yet: nothing was heard.
	if _, ok := f.m.LastPrompt(f.id); ok {
		t.Fatal("a last prompt before the agent accepted it")
	}
	f.accept("qué tal va", false)
	last("spoken", session.LastPrompt{Voice: true, Origin: phone})
	f.finish(t)

	send("sigue", session.Prompt{Origin: mac, MessageID: "m2"})
	f.accept("sigue", false)
	last("typed", session.LastPrompt{Origin: mac})
	f.finish(t)

	send("otra vez por voz", session.Prompt{Origin: phone, Voice: true, MessageID: "m3"})
	f.accept("otra vez por voz", false)
	last("spoken again", session.LastPrompt{Voice: true, Origin: phone})
	f.finish(t)

	// The engine's own message after it: the last one is no longer spoken.
	digest := "[KoeCode] Wake digest"
	send(digest, session.Prompt{Origin: provenance.Digest(), MessageID: "w1"})
	f.accept(digest, true)
	last("digest", session.LastPrompt{Origin: provenance.Digest()})
	f.finish(t)

	// A prompt the engine did not type.
	f.accept("escrito en la terminal", false)
	last("not the engine's", session.LastPrompt{})
	f.finish(t)

	if _, ok := other.m.LastPrompt(other.id); ok {
		t.Fatal("another session has a last prompt")
	}
	if _, ok := f.m.LastPrompt(other.id); ok {
		t.Fatal("a session of another manager has a last prompt")
	}

	// Stopping the session forgets it.
	if err := f.m.Close(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.m.LastPrompt(f.id); ok {
		t.Fatal("a last prompt after the stop")
	}
}

// The chat line of a voice mode the agent turned off: a status item of
// code voice_ended with the catalogue's text, the reason on one line and
// cut to its limit. A session that is not running gets none.
func TestVoiceEndedByAgentLine(t *testing.T) {
	f := newAwaitingFixture(t, false)
	if !f.m.VoiceEndedByAgent(f.id, "  parecía una conversación\ncon otra persona ") {
		t.Fatal("no line for a running session")
	}
	if !f.m.VoiceEndedByAgent(f.id, strings.Repeat("a", 3*session.MaxVoiceEndReason)) {
		t.Fatal("no line for a long reason")
	}
	var lines []koewire.ChatStatus
	for _, it := range chatItems(t, f.m, f.id) {
		if it.Kind == koewire.ChatItemKindStatus && it.Status != nil && it.Status.Code == koewire.ChatStatusCodeVoiceEnded {
			lines = append(lines, *it.Status)
		}
	}
	if len(lines) != 2 {
		t.Fatalf("%d voice_ended lines, want 2", len(lines))
	}
	st := lines[0]
	if st.Message == nil || st.Message.Code != texts.CodeChatVoiceEndedByAgent || st.Message.Args["reason"] != "parecía una conversación con otra persona" {
		t.Fatalf("message = %+v", st.Message)
	}
	if st.Text == nil || *st.Text != "The agent turned voice mode off: parecía una conversación con otra persona" {
		t.Fatalf("fallback = %v", st.Text)
	}
	long, _ := lines[1].Message.Args["reason"].(string)
	if n := utf8.RuneCountInString(long); n != session.MaxVoiceEndReason || !strings.HasSuffix(long, "…") {
		t.Fatalf("long reason of %d characters: %q", n, long)
	}

	if err := f.m.Close(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	if f.m.VoiceEndedByAgent(f.id, "x") {
		t.Fatal("a line for a session that is not running")
	}
}
