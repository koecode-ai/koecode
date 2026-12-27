// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestTurnOpeningByUser(t *testing.T) {
	phone := provenance.Device("iphone-1", "iPhone")
	for _, c := range []struct {
		op   session.TurnOpening
		want bool
	}{
		{session.TurnOpening{Origin: phone}, true},
		{session.TurnOpening{Origin: phone, Mixed: true}, false},
		{session.TurnOpening{Origin: provenance.Local("conn-1", "cli")}, false},
		{session.TurnOpening{Origin: provenance.Digest()}, false},
		{session.TurnOpening{Origin: provenance.Plan("p")}, false},
		{session.TurnOpening{Origin: provenance.Koe("l")}, false},
		{session.TurnOpening{}, false},
	} {
		if got := c.op.ByUser(); got != c.want {
			t.Errorf("%+v.ByUser() = %v", c.op, got)
		}
	}
}

// accept is the agent accepting a prompt the way Claude Code's prompt hook
// does: the engine is asked for its provenance, then the events follow
// (EvPromptSubmitted for the user's, EvBackgroundTurnStarted and the peer
// item for one the user did not write).
func (f *awaitingFixture) accept(text string, injected bool) {
	s := f.p.session(f.id)
	s.host.PromptSubmitted(f.id, text)
	if injected {
		s.emit(provider.Event{Kind: provider.EvBackgroundTurnStarted, Text: text})
		s.emit(provider.Event{Kind: provider.EvProcessingStarted})
		s.emit(provider.Event{Kind: provider.EvPeerMessage, Text: text, PeerKind: koewire.ChatPeerKindApp})
		return
	}
	s.emit(provider.Event{Kind: provider.EvProcessingStarted})
	s.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: text})
}

// waitOpening waits until the session's turn opening is want.
// finish ends the agent's turn and waits until the session has handled it,
// so the next prompt's origin is not cleared by a late end of turn.
func (f *awaitingFixture) finish(t *testing.T) {
	t.Helper()
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	testutil.Eventually(t, "end of turn", 10*time.Second, func() bool {
		st, err := state(f.m, f.id)
		return err == nil && !busy(&st)
	})
}

func (f *awaitingFixture) waitOpening(t *testing.T, what string, want func(session.TurnOpening) bool) session.TurnOpening {
	t.Helper()
	var got session.TurnOpening
	testutil.Eventually(t, what, 10*time.Second, func() bool {
		op, ok := f.m.TurnOpening(f.id)
		got = op
		return ok && want(op)
	})
	return got
}

// TestTurnOpening: a turn counts as the user's only when a device's prompt
// opened it (session.prompt or bytes a paired client typed in the terminal)
// and no message of another session, of the app or of a task arrived within
// it.
func TestTurnOpening(t *testing.T) {
	f := newAwaitingFixture(t, true)
	ctx := context.Background()
	phone := provenance.Device("iphone-1", "iPhone de Ana")

	if _, ok := f.m.TurnOpening(f.id); ok {
		t.Fatal("an opening before any turn")
	}

	// session.prompt from a device.
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "revisa la API", Origin: phone, MessageID: "m1"}); err != nil {
		t.Fatal(err)
	}
	f.accept("revisa la API", false)
	op := f.waitOpening(t, "device turn", func(op session.TurnOpening) bool { return op.Origin == phone })
	if !op.ByUser() || op.Mixed || op.At.IsZero() {
		t.Fatalf("device turn = %+v", op)
	}

	// Another session's message within it: no longer the user's.
	f.emit(provider.Event{Kind: provider.EvPeerMessage, Text: "listo", PeerKind: koewire.ChatPeerKindSession, Source: "API"})
	op = f.waitOpening(t, "mixed turn", func(op session.TurnOpening) bool { return op.Mixed })
	if op.ByUser() || op.Origin != phone {
		t.Fatalf("mixed turn = %+v", op)
	}
	f.finish(t)

	// The digest: the app writing, a background turn.
	digest := "[KoeCode] Wake digest"
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: digest, Origin: provenance.Digest(), MessageID: "w1"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.m.Session(f.id); s.TurnOrigin == nil || *s.TurnOrigin != koewire.TurnOriginBackground {
		t.Fatalf("digest turn origin = %v", s.TurnOrigin)
	}
	f.accept(digest, true)
	op = f.waitOpening(t, "digest turn", func(op session.TurnOpening) bool { return op.Origin.Kind == provenance.KindDigest })
	if op.ByUser() || !op.Mixed {
		t.Fatalf("digest turn = %+v", op)
	}
	f.finish(t)

	// Bytes a paired client typed into the agent's terminal.
	f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("y los tests\r"))
	f.accept("y los tests", false)
	op = f.waitOpening(t, "typed turn", func(op session.TurnOpening) bool { return op.Origin == phone && !op.Mixed })
	if !op.ByUser() {
		t.Fatalf("typed turn = %+v", op)
	}
	f.finish(t)

	// A prompt the engine did not type has no origin.
	f.accept("nadie lo escribió por aquí", false)
	op = f.waitOpening(t, "unknown turn", func(op session.TurnOpening) bool { return op.Origin.Kind == "" })
	if op.ByUser() {
		t.Fatalf("unknown turn = %+v", op)
	}
	f.finish(t)

	// Stopping the session forgets it.
	if err := f.m.Close(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.m.TurnOpening(f.id); ok {
		t.Fatal("an opening after stop")
	}
}

// TestTurnOpeningPromptsAcceptedTogether: the agent may accept a second
// prompt before the engine has handled the events of the first (two lines
// typed in a row, the second taken as the first turn ends). Each turn
// opens with the provenance of its own prompt: the second acceptance does
// not overwrite the first, nor is it lost to the first turn.
func TestTurnOpeningPromptsAcceptedTogether(t *testing.T) {
	f := newAwaitingFixture(t, true)
	phone := provenance.Device("iphone-1", "iPhone de Ana")
	laptop := provenance.Local("conn-2", "portátil")

	f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("primera línea\r"))
	f.m.TerminalInput(f.id, term.SlotAgent, laptop, []byte("segunda línea\r"))
	s := f.p.session(f.id)
	s.host.PromptSubmitted(f.id, "primera línea")
	s.host.PromptSubmitted(f.id, "segunda línea")

	s.emit(provider.Event{Kind: provider.EvProcessingStarted})
	s.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "primera línea"})
	op := f.waitOpening(t, "the first line's turn", func(op session.TurnOpening) bool { return op.Origin.Kind != "" })
	if op.Origin != phone || op.Mixed {
		t.Fatalf("the first line opened %+v, want the phone's turn", op)
	}
	f.finish(t)

	// The fixture's clock stands still: the second turn is told from the
	// first by its origin.
	s.emit(provider.Event{Kind: provider.EvProcessingStarted})
	s.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "segunda línea"})
	op = f.waitOpening(t, "the second line's turn, the laptop's", func(op session.TurnOpening) bool { return op.Origin == laptop })
	if op.Mixed {
		t.Fatalf("the second line opened %+v, want the laptop's turn alone", op)
	}
	f.finish(t)
}
