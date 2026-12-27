// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's step reads and puts its footprint in one write of the session's
// record: the user's prompt that takes a session while Koe's message goes
// to it (between Check and Done) is never undone, and a session that stops
// at the same time keeps none.

// koeSteps is Koe's step over the manager's sessions, as the engine wires
// it.
func koeSteps(t *testing.T, m *session.Manager) *autonomy.KoeSendService {
	t.Helper()
	ks := autonomy.NewKoeSendService(autonomy.KoeSendDeps{Sessions: m,
		PutFootprint: m.PutKoeFootprint, Release: m.ReleaseFromKoe})
	t.Cleanup(ks.Close)
	return ks
}

func TestKoeFootprintKeepsTheUsersTake(t *testing.T) {
	ctx := context.Background()
	f := newAwaitingFixture(t, false)
	ks := koeSteps(t, f.m)
	for _, outcome := range []autonomy.LogOutcome{autonomy.OutcomeSent, autonomy.OutcomeQueued} {
		setFootprint(t, f.m, f.id, &fpKoe, session.FootprintUserGave)
		waitFootprint(t, f.m, f.id, string(fpKoe))
		k := ks.BeginKoeSend(autonomy.KoeSendRequest{Text: "revisa los tests", Reason: "el plan lo pide"})
		snap, _ := f.m.Session(f.id)
		if why := k.Check(snap); why != "" {
			t.Fatalf("Check refused a session with Koe's footprint: %s", why)
		}
		// The user writes to the session while Koe's message goes.
		text := "déjalo, sigo yo " + string(outcome)
		if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: text, Origin: provenance.Device("iphone-1", "iPhone"),
			MessageID: "m-" + string(outcome)}); err != nil {
			t.Fatal(err)
		}
		f.accept(text, false)
		f.waitOpening(t, text, func(op session.TurnOpening) bool { return op.Origin.Kind == provenance.KindDevice })
		f.finish(t)
		waitFootprint(t, f.m, f.id, string(fpTaken))
		k.Done(snap, outcome, "")
		if got := footprintOf(t, f.m, f.id); got != string(fpTaken) {
			t.Fatalf("%s: footprint %q after Koe's send, want %s", outcome, got, fpTaken)
		}
		if rec, _ := f.m.Store().Session(f.id); rec.KoeFootprintCause != session.FootprintUserWrote {
			t.Fatalf("%s: cause %q, want %s", outcome, rec.KoeFootprintCause, session.FootprintUserWrote)
		}
	}

	// supervise_session of a turn Koe opened on its own: refused, kept.
	out := ks.PutFootprint(autonomy.FootprintRequest{SessionID: f.id, Action: autonomy.ActionSuperviseSession})
	if out.Refusal == "" || footprintOf(t, f.m, f.id) != string(fpTaken) {
		t.Fatalf("supervise outside a user's turn = %+v, footprint %q", out, footprintOf(t, f.m, f.id))
	}

	// In a turn the user opened, Koe's send takes the session back.
	k := ks.BeginKoeSend(autonomy.KoeSendRequest{Text: "sigue tú", ByUser: true, FootprintTurn: true})
	snap, _ := f.m.Session(f.id)
	if why := k.Check(snap); why != "" {
		t.Fatalf("Check refused a user's turn: %s", why)
	}
	k.Done(snap, autonomy.OutcomeSent, "")
	if got := footprintOf(t, f.m, f.id); got != string(fpKoe) {
		t.Fatalf("footprint %q after a send in a turn the user opened", got)
	}
}

// The write that puts Koe's footprint reads whether the session is still
// open: one that a stop closed after Koe's step found it running keeps
// none.
func TestKoeFootprintNotOnAClosingSession(t *testing.T) {
	f := newAwaitingFixture(t, false)
	// The stop's own write (setOpen false) landed; the agent is still live.
	if _, err := f.m.Store().UpdateSession(f.id, func(r *session.Record) bool {
		r.Open = false
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if changed, err := f.m.PutKoeFootprint(f.id, session.FootprintKoeWrote, true); !errors.Is(err, session.ErrFootprintStopped) || changed {
		t.Fatalf("PutKoeFootprint on a closing session = %v, %v", changed, err)
	}
	koe := koewire.SessionKoeFootprintKoe
	if changed, err := f.m.SetKoeFootprint(f.id, &koe, session.FootprintUserGave); !errors.Is(err, session.ErrFootprintStopped) || changed {
		t.Fatalf("SetKoeFootprint on a closing session = %v, %v", changed, err)
	}
	ks := koeSteps(t, f.m)
	k := ks.BeginKoeSend(autonomy.KoeSendRequest{Text: "revisa", Reason: "el plan lo pide"})
	snap, _ := f.m.Session(f.id)
	k.Done(snap, autonomy.OutcomeSent, "")
	if rec, _ := f.m.Store().Session(f.id); rec.Session.KoeFootprint != nil || footprintOf(t, f.m, f.id) != "" {
		t.Fatalf("a closing session got footprint %v", rec.Session.KoeFootprint)
	}
}
