// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// handled waits until the session has handled every event emitted before:
// it emits a files item of its own and waits for it in the chat.
func (f *awaitingFixture) handled(t *testing.T) {
	t.Helper()
	f.marks++
	path := "mark-" + strconv.Itoa(f.marks)
	f.emit(provider.Event{Kind: provider.EvFilesModified, Files: []koewire.FileChange{{Path: path, Status: "modified"}}})
	testutil.Eventually(t, "events handled", 10*time.Second, func() bool {
		page, err := f.m.ChatHistory(context.Background(), f.id, "", "", 0)
		if err != nil {
			return false
		}
		for _, it := range page.Items {
			if it.Files != nil && len(it.Files.Files) == 1 && it.Files.Files[0].Path == path {
				return true
			}
		}
		return false
	})
}

// turnView is what clients and the engine read of the session's turn:
// turn_origin (nil when idle) and TurnOpening.
type turnView struct {
	origin  *koewire.TurnOrigin
	opening session.TurnOpening
	ok      bool
}

func (f *awaitingFixture) view() turnView {
	s, _ := state(f.m, f.id)
	op, ok := f.m.TurnOpening(f.id)
	return turnView{origin: s.TurnOrigin, opening: op, ok: ok}
}

// Scenario: a message the user did not write reaches the session. From
// idle it opens a background turn; while a user turn runs, that turn keeps
// its user origin and is marked mixed, and no new turn opens.
func TestBackgroundStartWithinAUserTurn(t *testing.T) {
	f := newAwaitingFixture(t, true)
	ctx := context.Background()
	phone := provenance.Device("iphone-1", "iPhone")

	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "revisa la API", Origin: phone, MessageID: "m1"}); err != nil {
		t.Fatal(err)
	}
	f.accept("revisa la API", false)
	f.waitOpening(t, "device turn", func(op session.TurnOpening) bool { return op.Origin == phone })
	at := f.view().opening.At

	// A [KoeCode] message the agent takes within the user's turn.
	f.accept("[KoeCode] nota", true)
	f.handled(t)
	v := f.view()
	if v.origin == nil || *v.origin != koewire.TurnOriginUser {
		t.Fatalf("turn_origin %v within the user's turn, want user", v.origin)
	}
	if !v.ok || !v.opening.Mixed || v.opening.Origin != phone || !v.opening.At.Equal(at) {
		t.Fatalf("opening %+v, want the device turn (opened %v), mixed", v.opening, at)
	}
	if st := f.m.StateOf(f.id); st != session.StateProcessing {
		t.Fatalf("state %s", st)
	}
	f.finish(t)

	// From idle the same message opens a background turn.
	f.clock.set(f.clock.now().Add(time.Minute))
	f.accept("[KoeCode] otra nota", true)
	f.handled(t)
	v = f.view()
	if v.origin == nil || *v.origin != koewire.TurnOriginBackground {
		t.Fatalf("turn_origin %v from idle, want background", v.origin)
	}
	if !v.ok || !v.opening.Mixed || v.opening.ByUser() || v.opening.At.Equal(at) {
		t.Fatalf("opening %+v, want a new background turn", v.opening)
	}
}

// Scenario: turn_origin and TurnOpening come from the one turn record, so
// they agree at every step of a user turn that is cancelled and followed by
// more events: the turn being cancelled keeps its origin, and once it ends
// TurnOpening still names it (the last turn) while turn_origin is gone.
func TestTurnOriginAndOpeningAgreeThroughACancel(t *testing.T) {
	f := newAwaitingFixture(t, true)
	ctx := context.Background()
	phone := provenance.Device("iphone-1", "iPhone")
	check := func(step string, origin koewire.TurnOrigin, byUser bool, at time.Time) {
		t.Helper()
		f.handled(t)
		v := f.view()
		switch {
		case origin == "" && v.origin != nil:
			t.Fatalf("%s: turn_origin %v, want none", step, *v.origin)
		case origin != "" && (v.origin == nil || *v.origin != origin):
			t.Fatalf("%s: turn_origin %v, want %s", step, v.origin, origin)
		case !v.ok || v.opening.ByUser() != byUser || v.opening.Origin != phone || !v.opening.At.Equal(at):
			t.Fatalf("%s: opening %+v (ok %v), want by user %v at %v", step, v.opening, v.ok, byUser, at)
		}
	}

	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "revisa la API", Origin: phone, MessageID: "m1"}); err != nil {
		t.Fatal(err)
	}
	at := f.clock.now()
	f.accept("revisa la API", false)
	check("accepted", koewire.TurnOriginUser, true, at)

	f.clock.set(at.Add(time.Minute))
	if err := f.m.Cancel(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	if st := f.m.StateOf(f.id); st != session.StateCancelling {
		t.Fatalf("state %s after the cancel", st)
	}
	check("cancelling", koewire.TurnOriginUser, true, at)

	// The interrupt still taking effect: the same turn.
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t1"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "t1", Success: true})
	check("a tool while cancelling", koewire.TurnOriginUser, true, at)

	// The agent's interrupted end.
	f.emit(provider.Event{Kind: provider.EvToolRejected, Text: "[Request interrupted by user]"})
	check("interrupted", "", true, at)
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s after the interrupted end", st)
	}

	// Events of no turn change neither.
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.emit(provider.Event{Kind: provider.EvCompactingFinished})
	check("late events", "", true, at)
}

// A cancelled prompt's UserPromptSubmit may come at any time later. The hook
// carries its prompt, and the turn record says whose it is: in cancelling it
// confirms the turn being cancelled; in ready, after that turn ended
// unconfirmed, it opens nothing. However far the clock moves, the outcome is
// the same.
func TestLateHookOfACancelledPrompt(t *testing.T) {
	f := newAwaitingFixture(t, false)
	ctx := context.Background()
	phone := provenance.Device("iphone-1", "iPhone")
	lateHook := func(id, text string) {
		f.p.session(f.id).host.PromptSubmitted(f.id, text)
		f.emit(provider.Event{Kind: provider.EvProcessingStarted, MessageID: id, Text: text})
		f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: id, Text: text})
		f.handled(t)
	}

	// Cancelled before its hook, and the agent says it runs no turn: the
	// turn ends at once, never confirmed.
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "hola", Origin: phone, MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	ss := f.p.session(f.id)
	ss.mu.Lock()
	ss.cancelErr = provider.ErrNoTurn
	ss.mu.Unlock()
	if err := f.m.Cancel(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s after the cancel", st)
	}
	f.clock.set(f.clock.now().Add(11 * time.Second))
	lateHook("C1", "hola")
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("the late hook left the session %s", st)
	}
	if s, _ := state(f.m, f.id); s.TurnOrigin != nil {
		t.Fatalf("turn_origin %v after the late hook", *s.TurnOrigin)
	}

	// The same prompt sent again is a new turn, which its hook confirms.
	ss.mu.Lock()
	ss.cancelErr = nil
	ss.mu.Unlock()
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "hola", Origin: phone, MessageID: "C2"}); err != nil {
		t.Fatal(err)
	}
	if err := f.m.Cancel(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	// Cancelled after Enter: its hook, late, confirms the turn being
	// cancelled and opens nothing new.
	f.clock.set(f.clock.now().Add(11 * time.Second))
	lateHook("C2", "hola")
	if st := f.m.StateOf(f.id); st != session.StateCancelling {
		t.Fatalf("state %s after the late hook, want cancelling", st)
	}
	if op, ok := f.m.TurnOpening(f.id); !ok || op.Origin != phone {
		t.Fatalf("opening %+v", op)
	}
	f.emit(provider.Event{Kind: provider.EvToolRejected, Text: "[Request interrupted by user]"})
	f.handled(t)
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s after the interrupted end", st)
	}

	// A prompt typed in the terminal afterwards still opens its turn.
	lateHook("", "otra cosa")
	if st := f.m.StateOf(f.id); st != session.StateProcessing {
		t.Fatalf("state %s after a new prompt's hook", st)
	}
}
