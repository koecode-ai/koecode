// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

// How `send --wait` ends: on the session.turn_ended that names its own
// message id, with that turn's replies and outcome only, against
// `koecode serve` running fakeclaude. A turn is held open by a named pipe
// (script.Step.AwaitPipe), so keys typed meanwhile wait for the next
// prompt, as in the CLI.

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// dialTurns is a KoeWire client of r.
func dialTurns(ctx context.Context, t *testing.T, r *serveRun) *client.Conn {
	t.Helper()
	c, err := client.Dial(ctx, client.Options{Socket: r.sock, AppVersion: "test", Watch: &koewire.ChatWatch{All: new(true)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// nextWhere reads c's frames until ok accepts one.
func nextWhere(ctx context.Context, t *testing.T, c *client.Conn, what string, ok func(koewire.Frame) bool) {
	t.Helper()
	for {
		f, err := c.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
		if ok(f) {
			return
		}
	}
}

// assistantSaid accepts the chat item of an assistant reply with text.
func assistantSaid(text string) func(koewire.Frame) bool {
	return func(f koewire.Frame) bool {
		up, ok := f.Msg.(*koewire.ChatUpsert)
		return ok && up.Item.Assistant != nil && up.Item.Assistant.Text == text
	}
}

// userWrote accepts the chat item of a user prompt with text.
func userWrote(text string) func(koewire.Frame) bool {
	return func(f koewire.Frame) bool {
		up, ok := f.Msg.(*koewire.ChatUpsert)
		return ok && up.Item.User != nil && up.Item.User.Text == text
	}
}

// heldTurn is a turn of fakeclaude that says «held», then waits until the
// test writes to pipe.
func heldTurn(t *testing.T) (pipe string, steps []script.Step) {
	t.Helper()
	pipe = filepath.Join(t.TempDir(), "turn")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	return pipe, []script.Step{script.Say("held"), {AwaitPipe: pipe}}
}

// letGo lets the turn waiting on pipe go on.
func letGo(t *testing.T, pipe string) {
	t.Helper()
	if err := os.WriteFile(pipe, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sendResult is what SendPrompt returned.
type sendResult struct {
	turn *client.Turn
	err  error
}

// sendWaiting runs SendPrompt with wait on its own connection.
func sendWaiting(ctx context.Context, t *testing.T, r *serveRun, s koewire.Session, text string) <-chan sendResult {
	t.Helper()
	c := dialTurns(ctx, t, r)
	done := make(chan sendResult, 1)
	go func() {
		turn, err := c.SendPrompt(ctx, s, text, true, nil)
		done <- sendResult{turn, err}
	}()
	return done
}

func waitSent(ctx context.Context, t *testing.T, ch <-chan sendResult) sendResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-ctx.Done():
		t.Fatal("send --wait did not return")
	}
	return sendResult{}
}

// newTurnSession starts r's engine with sc and makes a ready session, and
// a client that watches it.
func newTurnSession(t *testing.T, sc script.Script) (context.Context, *serveRun, *client.Conn, koewire.Session) {
	t.Helper()
	r := startServe(t, sc)
	ctx := testutil.Context(t, 30*time.Second)
	watch := dialTurns(ctx, t, r)
	proj, err := watch.CreateProject(ctx, "Proyecto", r.cwd)
	if err != nil {
		t.Fatal(err)
	}
	s, err := watch.CreateSession(ctx, koewire.SessionCreateParams{ProjectID: proj.ID}, true)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, r, watch, s
}

// TestSendWaitEndsOnItsOwnTurn: a prompt B sent with wait while the turn
// T1 of another prompt A runs returns once B's own turn T2 ended, with T2's
// reply and outcome only. Before the turn-ended event the client took the
// session going idle for its turn's end, and joined T1's and T2's replies.
func TestSendWaitEndsOnItsOwnTurn(t *testing.T) {
	pipe, held := heldTurn(t)
	sc := script.Script{Turns: [][]script.Step{
		// T1: A's turn, held open until the test lets it end.
		append(held, script.Say("T1 ends"), script.Stop()),
		// T2: B's own turn.
		{script.Say("T2: {{prompt}}"), script.Stop()},
	}}
	ctx, r, watch, s := newTurnSession(t, sc)
	if _, err := watch.SendPrompt(ctx, s, "A", false, nil); err != nil {
		t.Fatal(err)
	}
	nextWhere(ctx, t, watch, "T1 running", assistantSaid("held"))

	done := sendWaiting(ctx, t, r, s, "B")
	// B is in the engine once its item shows: typed while T1 runs, the
	// agent takes it when T1 ends.
	nextWhere(ctx, t, watch, "B typed", userWrote("B"))
	letGo(t, pipe)
	res := waitSent(ctx, t, done)
	if res.err != nil {
		t.Fatal(res.err)
	}
	if res.turn.Response != "T2: B" || res.turn.Outcome != client.OutcomeFinished {
		t.Fatalf("B's turn: response %q, outcome %q; want only T2's reply «T2: B», finished", res.turn.Response, res.turn.Outcome)
	}
}

// TestSendWaitSessionEndsMidTurn: a session stopped during the turn ends the
// wait with its error.
func TestSendWaitSessionEndsMidTurn(t *testing.T) {
	_, held := heldTurn(t)
	ctx, r, watch, s := newTurnSession(t, script.Script{Turns: [][]script.Step{held}})
	done := sendWaiting(ctx, t, r, s, "A")
	nextWhere(ctx, t, watch, "the turn running", assistantSaid("held"))
	if err := watch.CloseSession(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if res := waitSent(ctx, t, done); res.err == nil || res.err.Error() != "the session ended during the turn" {
		t.Fatalf("send --wait of a session closed mid-turn: %+v, %v", res.turn, res.err)
	}
}

// TestSendWaitSessionDeletedMidTurn: a session deleted during the turn ends
// the wait with an error: its agent is stopped before the session is removed,
// so the stopped session says it.
func TestSendWaitSessionDeletedMidTurn(t *testing.T) {
	_, held := heldTurn(t)
	ctx, r, watch, s := newTurnSession(t, script.Script{Turns: [][]script.Step{held}})
	done := sendWaiting(ctx, t, r, s, "A")
	nextWhere(ctx, t, watch, "the turn running", assistantSaid("held"))
	if _, err := client.Call(ctx, watch, koewire.RPCSessionDelete, &koewire.SessionDeleteParams{SessionID: s.ID}); err != nil {
		t.Fatal(err)
	}
	if res := waitSent(ctx, t, done); res.err == nil || res.err.Error() != "the session ended during the turn" {
		t.Fatalf("send --wait of a session deleted mid-turn: %+v, %v", res.turn, res.err)
	}
}
