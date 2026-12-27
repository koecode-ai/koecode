// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"errors"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// Codex takes the engine's message in its turn at once, with turn/steer
// and the turn's id, after its provenance's note (the developer message),
// as the user's prompt written during a turn; it never opens a turn for
// it. With no turn, with the engine's admit refusing it, or for a command,
// nothing is sent.
func TestSendInTurnSteers(t *testing.T) {
	r := newRig(t, "steer_interrupt")
	prov := providertest.NewProvenance()
	r.host = prov.Host
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if s.InTurn() != provider.InTurnNow {
		t.Fatalf("mode %v", s.InTurn())
	}
	ok := func() error { return nil }
	ctx := context.Background()
	idle := prov.Record("s1", "too early", provenance.Session("s2", "API"), "m-idle")
	if err := s.SendInTurn(ctx, idle, ok); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("with no turn: %v", err)
	}
	if err := s.SendPrompt(ctx, prov.Record("s1", "count", provenance.Device("ipad", "iPad"), "m-1")); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPromptSubmitted)
	turn := inProgress(t, s)
	held := prov.Record("s1", "not now", provenance.Session("s2", "API"), "m-held")
	if err := s.SendInTurn(ctx, held, func() error { return provider.ErrNotAdmitted }); !errors.Is(err, provider.ErrNotAdmitted) {
		t.Fatalf("not admitted: %v", err)
	}
	slash := prov.Record("s1", "/compact", provenance.Session("s2", "API"), "m-slash")
	if err := s.SendInTurn(ctx, slash, ok); !errors.Is(err, provider.ErrInTurnUnfit) {
		t.Fatalf("a command: %v", err)
	}
	if n := len(script.Requests(t, r.log, "turn/steer")); n != 0 {
		t.Fatalf("%d steers before the message", n)
	}
	msg := prov.Record("s1", "also KOE", provenance.Session("s2", "API"), "m-session")
	if err := s.SendInTurn(ctx, msg, ok); err != nil {
		t.Fatal(err)
	}
	if p := r.params("turn/steer", 0); p["expectedTurnId"] != turn || p["threadId"] != s.AgentSessionID() {
		t.Fatalf("turn/steer %v", p)
	}
	if n := len(script.Requests(t, r.log, "turn/start")); n != 1 {
		t.Fatalf("%d turns started", n)
	}
	inj := r.injected()
	if len(inj) == 0 || !strings.Contains(inj[len(inj)-1], "«API»") {
		t.Fatalf("injected %q, want the sender's note", inj)
	}
	evs := until(t, s, provider.EvPromptSubmitted)
	if last := evs[len(evs)-1]; last.MessageID != "m-session" {
		t.Fatalf("submitted %+v", last)
	}
	if got := prov.Accepted(); len(got) != 2 || got[1].Kind != provenance.KindSession {
		t.Fatalf("accepted %+v", got)
	}
	_ = s.Cancel(ctx)
	until(t, s, provider.EvTurnInterrupted)
}
