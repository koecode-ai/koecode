// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// busTurn is what the bus carried for one turn, up to its end.
type busTurn struct {
	// before are the events before the turn's end, in order.
	before []session.Event
	end    *koewire.SessionTurnEnded
}

// nextTurn reads sub up to the next session.turn_ended.
func nextTurn(t *testing.T, sub *session.Subscription) busTurn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var bt busTurn
	for {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("no session.turn_ended on the bus: %v", err)
		}
		if f, ok := ev.Frame.(*koewire.SessionTurnEnded); ok {
			bt.end = f
			return bt
		}
		bt.before = append(bt.before, ev)
	}
}

// replyBefore reports whether the assistant reply text was published before
// the turn's end.
func (bt busTurn) replyBefore(text string) bool {
	return slices.ContainsFunc(bt.before, func(ev session.Event) bool {
		u, ok := ev.Frame.(*koewire.ChatUpsert)
		return ok && u.Item.Assistant != nil && u.Item.Assistant.Text == text
	})
}

// leftTurnBefore reports whether the session.patch that leaves the turn
// (turn_origin unset) was published before the turn's end.
func (bt busTurn) leftTurnBefore() bool {
	return slices.ContainsFunc(bt.before, func(ev session.Event) bool {
		p, ok := ev.Frame.(*koewire.SessionPatch)
		return ok && slices.Contains(p.Unset, "turn_origin")
	})
}

func (bt busTurn) check(t *testing.T, name string, ids []string, origin koewire.TurnOrigin, out koewire.TurnOutcome) {
	t.Helper()
	e := bt.end
	if !slices.Equal(e.MessageIDs, ids) || e.Origin != origin || e.Outcome != out {
		t.Fatalf("%s: session.turn_ended %+v, want ids %q, origin %s, outcome %s", name, e, ids, origin, out)
	}
	if !bt.leftTurnBefore() {
		t.Fatalf("%s: session.turn_ended came before the patch that left the turn", name)
	}
}

// Every turn that ends puts one session.turn_ended on the bus, after the
// turn's chat items and the session.patch that leaves the turn, with the
// prompts it carried, what opened it and how it ended: a user's turn, one
// typed in the agent's terminal (no message id), a cancelled one, a denied
// one, a mixed one (the prompt that opened it, then the one it took after),
// one whose prompt the agent dropped before taking it, and a background
// turn the engine delivered. Turn after turn, the next end read is the next
// turn's: no turn ends twice.
func TestTurnEndedFrameOnTheBus(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	phone := provenance.Device("iphone-1", "iPhone")
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	send := func(id, text string) {
		t.Helper()
		if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: text, Origin: phone, MessageID: id}); err != nil {
			t.Fatal(err)
		}
	}

	// A user's turn.
	send("A", "hola")
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "A", Text: "hola"})
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "r1", Text: "hecho"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	bt := nextTurn(t, sub)
	bt.check(t, "user turn", []string{"A"}, koewire.TurnOriginUser, koewire.TurnOutcomeFinished)
	if !bt.replyBefore("hecho") {
		t.Fatal("user turn: session.turn_ended came before the turn's reply")
	}

	// Typed in the agent's terminal: no message id.
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "r2", Text: "listo"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	bt = nextTurn(t, sub)
	bt.check(t, "terminal turn", nil, koewire.TurnOriginUser, koewire.TurnOutcomeFinished)
	if !bt.replyBefore("listo") {
		t.Fatal("terminal turn: session.turn_ended came before the turn's reply")
	}

	// Cancelled by the user.
	send("B", "otra")
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "B", Text: "otra"})
	if err := f.m.Cancel(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
	nextTurn(t, sub).check(t, "cancelled turn", []string{"B"}, koewire.TurnOriginUser, koewire.TurnOutcomeInterrupted)

	// A permission denied.
	f.wait(t, 0)
	send("C", "borra")
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "C", Text: "borra"})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu1"})
	f.wait(t, session.HoldAwaiting)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu1"), provider.PermissionAnswer{}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	nextTurn(t, sub).check(t, "denied turn", []string{"C"}, koewire.TurnOriginUser, koewire.TurnOutcomeDenied)

	// A mixed turn: D opens it, E is sent and taken while it runs.
	send("D", "primero")
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "D", Text: "primero"})
	send("E", "segundo")
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "E", Text: "segundo"})
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "r3", Text: "ambos"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	bt = nextTurn(t, sub)
	bt.check(t, "mixed turn", []string{"D", "E"}, koewire.TurnOriginUser, koewire.TurnOutcomeFinished)
	if !bt.replyBefore("ambos") {
		t.Fatal("mixed turn: session.turn_ended came before the turn's reply")
	}

	// The agent drops the prompt before taking it: the turn ends
	// interrupted, still naming the prompt that opened it.
	send("F", "perdido")
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true})
	nextTurn(t, sub).check(t, "dropped prompt", []string{"F"}, koewire.TurnOriginUser, koewire.TurnOutcomeInterrupted)

	// A message the engine delivers on its own: a background turn.
	f.wait(t, 0)
	if notNow, err := f.m.DeliverMessage(ctx, f.id, plainDelivery("M1")); err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	nextTurn(t, sub).check(t, "background turn", []string{"M1"}, koewire.TurnOriginBackground, koewire.TurnOutcomeFinished)

	if n := sub.Pending(); n != 0 {
		var extra []string
		for range n {
			ev, _ := sub.Next(ctx)
			extra = append(extra, string(ev.Frame.MessageType()))
		}
		if slices.Contains(extra, "session.turn_ended") {
			t.Fatalf("a turn ended twice: %q", extra)
		}
	}
}

// A subscription with Keep cut off for being slow keeps the turns' ends it
// held and those published after the cut; Renew hands them over, in order,
// with a new subscription that gets what is published from then on. One
// without Keep keeps nothing.
func TestSlowSubscriptionKeepsTurnEnds(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	kept := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id, Limit: 2, Keep: session.IsTurnEnded})
	plain := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id, Limit: 2})
	defer plain.Close()
	turns := watchTurns(t, f.m, f.id)
	turn := func(id string) {
		t.Helper()
		if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "t " + id, MessageID: id}); err != nil {
			t.Fatal(err)
		}
		f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: id, Text: "t " + id})
		f.emit(provider.Event{Kind: provider.EvResponse, ID: "r" + id, Text: "ok " + id})
		f.emit(provider.Event{Kind: provider.EvProcessingFinished})
		// Its frame is on the bus before the signal is raised.
		if e := turns.next(t); !slices.Equal(e.MessageIDs, []string{id}) {
			t.Fatalf("turn %s ended as %+v", id, e)
		}
	}
	turn("A")
	turn("B")
	select {
	case <-kept.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the subscription was not cut")
	}
	turn("C")
	next, got := kept.Renew()
	defer next.Close()
	var ends [][]string
	for _, ev := range got {
		e, ok := ev.Frame.(*koewire.SessionTurnEnded)
		if !ok {
			t.Fatalf("kept %s, want only turns' ends", ev.Frame.MessageType())
		}
		ends = append(ends, e.MessageIDs)
	}
	if !slices.EqualFunc(ends, [][]string{{"A"}, {"B"}, {"C"}}, slices.Equal) {
		t.Fatalf("kept the ends of %q, want A, B and C in order", ends)
	}
	// The renewed subscription gets what is published from now on, and
	// nothing from before.
	if n := next.Pending(); n != 0 {
		t.Fatalf("the renewed subscription starts with %d events", n)
	}
	f.m.Publish(session.Event{Topic: session.SessionTopic(f.id), Frame: &koewire.SessionTurnEnded{SessionID: f.id, Origin: koewire.TurnOriginUser, Outcome: koewire.TurnOutcomeFinished, MessageIDs: []string{"D"}}})
	if e := nextTurn(t, next).end; !slices.Equal(e.MessageIDs, []string{"D"}) {
		t.Fatalf("the renewed subscription's first end %+v, want D's", e)
	}
	if _, err := plain.Next(ctx); err != session.ErrSlowSubscriber {
		t.Fatalf("the subscription without Keep: %v, want cut", err)
	}
}

// A prompt the running turn absorbed (written while the agent worked) is one
// of the turn's: session.turn_ended names it, so a `send --wait` for it ends.
func TestTurnEndedNamesAnAbsorbedPrompt(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	for _, p := range []session.Prompt{{Text: "primero", MessageID: "A"}, {Text: "segundo", MessageID: "B"}} {
		if err := f.m.SendPrompt(ctx, f.id, p); err != nil {
			t.Fatal(err)
		}
		if p.MessageID == "A" {
			f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "A", Text: "primero"})
		}
	}
	f.emit(provider.Event{Kind: provider.EvPromptAbsorbed, MessageID: "B", Text: "segundo"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	nextTurn(t, sub).check(t, "absorbed prompt", []string{"A", "B"}, koewire.TurnOriginUser, koewire.TurnOutcomeFinished)
}

// A dropped turn's prompt goes out as discarded with the transition that ends
// the turn, before its session.turn_ended: no chat item of the turn comes
// after its end.
func TestDroppedPromptIsDiscardedBeforeItsTurnEnds(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "perdido", MessageID: "F"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true})
	bt := nextTurn(t, sub)
	bt.check(t, "dropped prompt", []string{"F"}, koewire.TurnOriginUser, koewire.TurnOutcomeInterrupted)
	if !slices.ContainsFunc(bt.before, func(ev session.Event) bool {
		u, ok := ev.Frame.(*koewire.ChatUpsert)
		return ok && u.Item.ID == "F" && u.Item.User != nil && u.Item.User.Delivery == koewire.ChatUserDeliveryDiscarded
	}) {
		t.Fatal("the dropped prompt was not marked discarded before its session.turn_ended")
	}
}

// Claude Code's Interrupt hook ends a turn the model answered nothing in
// before the CLI puts its prompt back in the input box: the turn ends
// interrupted, and the drop that follows marks the prompt discarded with
// no second end.
func TestPromptDroppedAfterItsInterruptedTurnIsDiscarded(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "perdido", MessageID: "F"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "F", Text: "perdido"})
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
	nextTurn(t, sub).check(t, "interrupted turn", []string{"F"}, koewire.TurnOriginUser, koewire.TurnOutcomeInterrupted)

	f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true, MessageID: "F"})
	ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		ev, err := sub.Next(ctx2)
		if err != nil {
			t.Fatalf("the dropped prompt was not marked discarded: %v", err)
		}
		switch fr := ev.Frame.(type) {
		case *koewire.SessionTurnEnded:
			t.Fatalf("a second session.turn_ended: %+v", fr)
		case *koewire.ChatUpsert:
			if fr.Item.ID == "F" && fr.Item.User != nil && fr.Item.User.Delivery == koewire.ChatUserDeliveryDiscarded {
				return
			}
		}
	}
}

// The drop of a prompt whose turn the Interrupt hook ended may come once the
// engine has sent the next message (a queued one goes as soon as the turn
// ends). A drop that names a prompt of no open turn only marks it discarded:
// the turn that runs goes on.
func TestPromptDroppedAfterTheNextTurnOpenedLeavesThatTurn(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "perdido", MessageID: "F"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "F", Text: "perdido"})
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
	nextTurn(t, sub).check(t, "interrupted turn", []string{"F"}, koewire.TurnOriginUser, koewire.TurnOutcomeInterrupted)

	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "siguiente", MessageID: "G"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true, MessageID: "F"})
	discarded := false
	ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for !discarded {
		ev, err := sub.Next(ctx2)
		if err != nil {
			t.Fatalf("the dropped prompt was not marked discarded: %v", err)
		}
		switch fr := ev.Frame.(type) {
		case *koewire.SessionTurnEnded:
			t.Fatalf("the drop of F ended G's turn: %+v", fr)
		case *koewire.ChatUpsert:
			discarded = fr.Item.ID == "F" && fr.Item.User != nil && fr.Item.User.Delivery == koewire.ChatUserDeliveryDiscarded
		}
	}
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "G", Text: "siguiente"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	nextTurn(t, sub).check(t, "next turn", []string{"G"}, koewire.TurnOriginUser, koewire.TurnOutcomeFinished)
}

// A prompt the engine typed while the agent worked, which Claude Code
// queues and, on the engine's cancel, runs as a turn of its own (the
// provider reports it only there, claudecode/testdata/queued): the
// interrupted turn names its own prompt alone, and the queued one ends
// with its own turn, finished.
func TestAQueuedPromptEndsWithItsOwnTurnAfterACancel(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "primero", MessageID: "M1"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "M1", Text: "primero"})
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "segundo", MessageID: "M2"}); err != nil {
		t.Fatal(err)
	}
	if err := f.m.Cancel(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted, HookName: "Interrupt"})
	nextTurn(t, sub).check(t, "cancelled turn", []string{"M1"}, koewire.TurnOriginUser, koewire.TurnOutcomeInterrupted)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted, Text: "segundo"})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "M2", Text: "segundo"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	nextTurn(t, sub).check(t, "queued prompt's turn", []string{"M2"}, koewire.TurnOriginUser, koewire.TurnOutcomeFinished)
}
