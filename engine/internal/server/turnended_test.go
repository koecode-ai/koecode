// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// framesUntil reads c's frames up to the first that stop accepts, which is
// the last one returned.
func framesUntil(t *testing.T, c *testclient.KoeWire, stop func(koewire.Frame) bool) []koewire.Frame {
	t.Helper()
	ctx := testutil.Context(t, 10*time.Second)
	var out []koewire.Frame
	for {
		f, _, err := c.Frame(ctx)
		if err != nil {
			t.Fatalf("reading frames: %v", err)
		}
		out = append(out, f)
		if stop(f) {
			return out
		}
	}
}

// Every client gets one
// session.turn_ended per turn, with the prompt's message id, origin user
// and outcome finished, after the reply's chat.upsert and the
// session.patch that leaves the turn.
func TestTurnEnded(t *testing.T) {
	turn := []script.Step{script.Say("vale"), script.Stop()}
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{turn}})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	if res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "hola"}); res.Error != nil {
		t.Fatalf("session.send %+v", res.Error)
	}

	frames := framesUntil(t, c, func(fr koewire.Frame) bool {
		e, ok := fr.Msg.(*koewire.SessionTurnEnded)
		return ok && e.SessionID == id
	})
	end := frames[len(frames)-1].Msg.(*koewire.SessionTurnEnded)
	if !slices.Equal(end.MessageIDs, []string{"M1"}) || end.Origin != koewire.TurnOriginUser || end.Outcome != koewire.TurnOutcomeFinished {
		t.Fatalf("session.turn_ended %+v", end)
	}
	before := frames[:len(frames)-1]
	if !slices.ContainsFunc(before, func(fr koewire.Frame) bool {
		u, ok := fr.Msg.(*koewire.ChatUpsert)
		return ok && u.Item.SessionID == id && u.Item.Assistant != nil && u.Item.Assistant.Text == "vale"
	}) {
		t.Fatal("session.turn_ended came before the reply")
	}
	if !slices.ContainsFunc(before, func(fr koewire.Frame) bool {
		p, ok := fr.Msg.(*koewire.SessionPatch)
		return ok && p.SessionID == id && slices.Contains(p.Unset, "turn_origin")
	}) {
		t.Fatal("session.turn_ended came before the patch that left the turn")
	}

	// Dismissing the reply publishes a patch after the turn's end: up to
	// it, nothing more for that turn. The patch may reach c before the call's result (CallKeep).
	res, kept := c.CallKeep(koewire.MethodSessionDismiss, &koewire.SessionDismissParams{SessionID: id})
	if res.Error != nil {
		t.Fatalf("session.dismiss %+v", res.Error)
	}
	dismissed := func(fr koewire.Frame) bool {
		p, ok := fr.Msg.(*koewire.SessionPatch)
		return ok && p.SessionID == id && slices.Contains(p.Unset, "awaiting_reply_since")
	}
	if !slices.ContainsFunc(kept, dismissed) {
		kept = append(kept, framesUntil(t, c, dismissed)...)
	}
	for _, fr := range kept {
		if _, ok := fr.Msg.(*koewire.SessionTurnEnded); ok {
			t.Fatal("the turn ended twice")
		}
	}
}

// The dispatcher falls behind the session events while a turn runs and
// ends: its subscription is cut, and it publishes the whole state again.
// The client still learns that the turn ended, once, with its message id
// and outcome, after the state it gets again.
func TestTurnEndedInTheDispatchersGap(t *testing.T) {
	turn := []script.Step{script.Say("vale"), script.Stop()}
	f := newDispatchFixtureConfig(t, script.Script{Turns: [][]script.Step{turn}}, nil, func(c *server.DispatcherConfig) {
		c.EventLimit = 3
	})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	testutil.Eventually(t, "the session idle", 10*time.Second, func() bool {
		s, ok := f.m.Session(id)
		return ok && session.Idle(s)
	})
	ended := make(chan session.TurnEnded, 1)
	cancel := f.m.WatchTurns(func(e session.TurnEnded) {
		if e.SessionID == id {
			ended <- e
		}
	})
	defer cancel()

	release := f.srv.HoldPublishing()
	if err := f.m.SendPrompt(t.Context(), id, session.Prompt{Text: "hola", MessageID: "M1"}); err != nil {
		release()
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		release()
		t.Fatal("the turn did not end")
	}
	release()

	frames := framesUntil(t, c, func(fr koewire.Frame) bool {
		_, ok := fr.Msg.(*koewire.SessionTurnEnded)
		return ok
	})
	end := frames[len(frames)-1].Msg.(*koewire.SessionTurnEnded)
	if end.SessionID != id || !slices.Equal(end.MessageIDs, []string{"M1"}) || end.Outcome != koewire.TurnOutcomeFinished {
		t.Fatalf("session.turn_ended %+v", end)
	}
	if !slices.ContainsFunc(frames, func(fr koewire.Frame) bool {
		u, ok := fr.Msg.(*koewire.SessionUpsert)
		return ok && u.Session.ID == id
	}) {
		t.Fatal("the turn's end came without the state published again: no gap was made")
	}
	// Dismissing publishes a patch after it: no second end of the turn.
	if res := c.Call(koewire.MethodSessionDismiss, &koewire.SessionDismissParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.dismiss %+v", res.Error)
	}
	for _, fr := range framesUntil(t, c, func(fr koewire.Frame) bool {
		p, ok := fr.Msg.(*koewire.SessionPatch)
		return ok && p.SessionID == id && slices.Contains(p.Unset, "awaiting_reply_since")
	}) {
		if _, ok := fr.Msg.(*koewire.SessionTurnEnded); ok {
			t.Fatal("the turn ended twice")
		}
	}
}
