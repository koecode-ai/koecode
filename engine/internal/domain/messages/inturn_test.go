// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// inTurn is a fake of the sessions' way into a running turn
// (messages.InTurn) over the fake engine: each session's agent takes a
// message at once, at the turn's safe points (safePoint), or never; the
// session's input gate admits it as session.InputHolds.AdmitsInTurn says.
type inTurn struct {
	e     *engine
	mu    sync.Mutex
	mode  map[string]provider.InTurnMode
	unfit map[string]bool
	// points are the deliveries waiting for a safe point, by session;
	// parked hears each time one starts waiting for one.
	points map[string]chan struct{}
	parked chan string
	got    []delivered
	calls  int
}

func newInTurn(e *engine) *inTurn {
	return &inTurn{e: e, mode: map[string]provider.InTurnMode{}, unfit: map[string]bool{},
		points: map[string]chan struct{}{}, parked: make(chan string, 16)}
}

func (it *inTurn) set(id string, m provider.InTurnMode) {
	it.mu.Lock()
	it.mode[id] = m
	it.mu.Unlock()
}

// turnRuns is the fake's turn: a session held by its turn, waiting for
// the user within it or compacting.
func (it *inTurn) turnRuns(id string) bool {
	return it.e.CanTakeInput(id).Has(session.HoldTurn | session.HoldCompacting | session.HoldAwaiting)
}

func (it *inTurn) InTurnMode(id string) provider.InTurnMode {
	id = ids.Norm(id)
	if !it.turnRuns(id) {
		return 0
	}
	it.mu.Lock()
	defer it.mu.Unlock()
	return it.mode[id]
}

// waiting waits until a delivery to id waits for its safe point.
func (it *inTurn) waiting(t *testing.T, id string) {
	t.Helper()
	if got := <-it.parked; got != id {
		t.Fatalf("a delivery to %s waits, want %s", got, id)
	}
}

// safePoint is the turn reaching its next safe point (a tool's end): the
// delivery waiting for it, which there must be, looks.
func (it *inTurn) safePoint(id string) {
	it.mu.Lock()
	ch := it.points[id]
	it.mu.Unlock()
	ch <- struct{}{}
}

func (it *inTurn) DeliverInTurn(ctx context.Context, id string, d session.Delivery) (session.NotNow, error) {
	id = ids.Norm(id)
	it.mu.Lock()
	it.calls++
	mode, unfit := it.mode[id], it.unfit[id]
	it.mu.Unlock()
	if mode == 0 || !it.turnRuns(id) {
		return session.NotNowBusy, nil
	}
	if unfit {
		return session.NotNowUnfit, nil
	}
	if mode == provider.InTurnSafePoint {
		point := make(chan struct{})
		it.mu.Lock()
		it.points[id] = point
		it.mu.Unlock()
		defer func() {
			it.mu.Lock()
			delete(it.points, id)
			it.mu.Unlock()
		}()
		for {
			it.parked <- id
			select {
			case <-point:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			if s, _ := it.e.Session(id); s.Status == koewire.SessionStatusStopped {
				return session.NotNowStopped, nil
			}
			if !it.turnRuns(id) {
				return session.NotNowBusy, nil
			}
			if it.e.CanTakeInput(id).AdmitsInTurn() {
				break
			}
		}
	} else if !it.e.CanTakeInput(id).AdmitsInTurn() {
		return session.NotNowBusy, nil
	}
	if d.Typing != nil {
		if err := d.Typing(); err != nil {
			return "", err
		}
	}
	it.mu.Lock()
	it.got = append(it.got, delivered{to: id, Delivery: d})
	it.mu.Unlock()
	return "", nil
}

func (it *inTurn) texts(to string) []string {
	it.mu.Lock()
	defer it.mu.Unlock()
	var out []string
	for _, d := range it.got {
		if d.to == to {
			out = append(out, d.Text)
		}
	}
	return out
}

func inTurnRig(t *testing.T) (*engine, *inTurn, *rig) {
	t.Helper()
	e := newEngine()
	it := newInTurn(e)
	r := newRig(t, e, func(c *messages.Config) { c.InTurn = it })
	return e, it, r
}

// Claude Code's case: a session's message to a session in a long turn
// waits for the turn's next safe point and goes into the turn there, with
// no turn of its own; the next one goes at the following safe point, not
// at the turn's end. The sender hears it waits for a safe point.
func TestInTurnAtTheSafePoint(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnSafePoint)
	e.setHolds(idB, session.HoldTurn)
	ctx := context.Background()
	res := r.s.Send(ctx, idA, "beta", "first")
	if res.Outcome != messages.Queued || res.Waiting != messages.WaitSafePoint {
		t.Fatalf("send: %+v", res)
	}
	it.waiting(t, idB)
	if res := r.s.Send(ctx, idC, "beta", "second"); res.Outcome != messages.Queued || res.Waiting != messages.WaitBehind {
		t.Fatalf("second send: %+v", res)
	}
	it.safePoint(idB)
	it.waiting(t, idB)
	if got := it.texts(idB); !slices.Equal(got, []string{"first"}) {
		t.Fatalf("in the turn %q", got)
	}
	it.safePoint(idB)
	r.s.Settle()
	if got := it.texts(idB); !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("in the turn %q", got)
	}
	if len(e.texts(idB)) != 0 || r.s.Pending(idB) != 0 {
		t.Fatalf("a turn of its own %q, pending %d", e.texts(idB), r.s.Pending(idB))
	}
}

// Codex's case: the agent takes it at once (turn/steer), so the sender
// hears it went into the turn; Koe's message too.
func TestInTurnAtOnce(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnNow)
	e.setHolds(idB, session.HoldTurn)
	ctx := context.Background()
	if res := r.s.Send(ctx, idA, "beta", "steer me"); res.Outcome != messages.DeliveredInTurn {
		t.Fatalf("send: %+v", res)
	}
	if res := r.s.SendWith(ctx, idKoeSender(e), "beta", "from koe", messages.SendOptions{Origin: provenance.Koe("log-1")}); res.Outcome != messages.DeliveredInTurn {
		t.Fatalf("Koe's send: %+v", res)
	}
	if got := it.texts(idB); !slices.Equal(got, []string{"steer me", "from koe"}) {
		t.Fatalf("in the turn %q", got)
	}
	if reps := r.reported(); len(reps) != 0 {
		t.Fatalf("reports %+v", reps)
	}
}

// The queue's own goroutine, woken by an earlier delivery, may try the
// target's queue between a message's queueing and its sender's delivery:
// it leaves the message to its sender, who hears it went into the turn,
// not that it was queued.
func TestTheSenderDeliversItsOwnMessage(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnNow)
	e.setHolds(idB, session.HoldTurn)
	res := r.s.QueueRacingTheQueue(context.Background(), messages.Entry{Target: idB, Text: "steer me", From: idA,
		Origin: provenance.Session(idA, "alpha")})
	if res.Outcome != messages.DeliveredInTurn {
		t.Fatalf("send: %+v", res)
	}
	r.s.Settle()
	if got := it.texts(idB); !slices.Equal(got, []string{"steer me"}) {
		t.Fatalf("in the turn %q", got)
	}
}

// idKoeSender adds Koe as a session of e and returns its id.
func idKoeSender(e *engine) string {
	e.add(idKoe, "Koe", nil)
	e.update(idKoe, func(s *koewire.Session) { s.IsOrchestrator = true })
	return idKoe
}

// OpenCode's and ACP's case: no way into a turn. The message waits,
// without expiry, and goes as a turn of its own once the session is free.
func TestNoWayInWaitsForTheTurnEnd(t *testing.T) {
	e, it, r := inTurnRig(t)
	e.setHolds(idB, session.HoldTurn)
	ctx := context.Background()
	if res := r.s.Send(ctx, idA, "beta", "later"); res.Outcome != messages.Queued || res.Waiting != messages.WaitTurnEnd {
		t.Fatalf("send: %+v", res)
	}
	r.s.Settle()
	if it.calls != 0 {
		t.Fatalf("the in-turn delivery was asked %d times", it.calls)
	}
	e.endTurn(idB)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"later"}) {
		t.Fatalf("delivered %q", got)
	}
}

// A session waiting for the user (a question open) takes nothing, not
// even at a safe point of its turn: the message waits in the open, and
// goes once the question is answered.
func TestQuestionOpenHoldsTheMessage(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnSafePoint)
	e.setHolds(idB, session.HoldAwaiting)
	ctx := context.Background()
	if res := r.s.Send(ctx, idA, "beta", "wait for it"); res.Outcome != messages.Queued || res.Waiting != messages.WaitUser {
		t.Fatalf("send: %+v", res)
	}
	it.waiting(t, idB)
	it.safePoint(idB)
	// Not admitted: it waits for the next one.
	it.waiting(t, idB)
	if got := it.texts(idB); len(got) != 0 {
		t.Fatalf("delivered while a question is open: %q", got)
	}
	e.setHolds(idB, session.HoldTurn)
	it.safePoint(idB)
	r.s.Settle()
	if got := it.texts(idB); !slices.Equal(got, []string{"wait for it"}) {
		t.Fatalf("in the turn %q", got)
	}
}

// A message the agent cannot carry in a turn (too long for its way in)
// waits for the turn's end, and goes then as a turn of its own.
func TestUnfitWaitsForTheTurnEnd(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnSafePoint)
	it.unfit[idB] = true
	e.setHolds(idB, session.HoldTurn)
	r.s.Send(context.Background(), idA, "beta", strings.Repeat("long ", 3000))
	r.s.Settle()
	calls := it.calls
	e.setHolds(idB, session.HoldTurn|session.HoldTyping)
	r.s.Settle()
	if it.calls != calls {
		t.Fatalf("an unfit message was tried in the turn again (%d calls, then %d)", calls, it.calls)
	}
	e.endTurn(idB)
	r.s.Settle()
	if got := e.texts(idB); len(got) != 1 || len(it.texts(idB)) != 0 {
		t.Fatalf("delivered %d, in the turn %d", len(got), len(it.texts(idB)))
	}
}

// A message waiting for a safe point of a session that stops is dropped,
// and its sender gets the notice.
func TestStopWhileWaitingInTheTurnDrops(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnSafePoint)
	e.setHolds(idB, session.HoldTurn)
	r.s.Send(context.Background(), idA, "beta", "too late")
	it.waiting(t, idB)
	e.update(idB, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	r.s.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: idB, Changes: koewire.SessionChanges{Status: new(koewire.SessionStatusStopped)}}})
	it.safePoint(idB)
	r.s.Settle()
	if r.s.Pending(idB) != 0 || len(it.texts(idB)) != 0 {
		t.Fatalf("pending %d, in the turn %q", r.s.Pending(idB), it.texts(idB))
	}
	if n := e.texts(idA); len(n) != 1 || !strings.Contains(n[0], "stopped") || !strings.Contains(n[0], "too late") {
		t.Fatalf("alpha's notice %q", n)
	}
}

// Only a session's message and Koe's go into a turn: a plan's notice waits
// for the turn's end.
func TestNoticesWaitForTheTurnEnd(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnNow)
	e.setHolds(idB, session.HoldTurn)
	r.s.Queue(context.Background(), messages.Entry{Target: idB, Text: "[KoeCode] notice", Kind: messages.KindNotice, Origin: provenance.Plan("p")})
	r.s.Settle()
	if it.calls != 0 {
		t.Fatalf("a notice was tried in the turn")
	}
	e.endTurn(idB)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"[KoeCode] notice"}) {
		t.Fatalf("delivered %q", got)
	}
}

// Koe's pause discards Koe's message also while it waits for a turn's safe
// point: its wait ends, the next safe point takes nothing, and no notice
// goes out for it.
// A message whose delivery into the turn has begun waits for the turn's
// safe point, not behind anything: its own delivery is no entry before
// it. A send answers with what it waits for once the delivery may have
// begun, so the answer must not depend on which came first.
func TestAMessageInDeliveryWaitsForTheSafePoint(t *testing.T) {
	e, it, r := inTurnRig(t)
	it.set(idB, provider.InTurnSafePoint)
	e.setHolds(idB, session.HoldTurn)
	r.s.Send(context.Background(), idA, "beta", "first")
	it.waiting(t, idB)
	if got := r.s.HeadWaiting(idB); got != messages.WaitSafePoint {
		t.Fatalf("a message in delivery waits %q, want %q", got, messages.WaitSafePoint)
	}
	it.safePoint(idB)
	r.s.Settle()
}

func TestPauseDiscardsAMessageWaitingInTheTurn(t *testing.T) {
	e, it, r := inTurnRig(t)
	koe := idKoeSender(e)
	it.set(idB, provider.InTurnSafePoint)
	e.setHolds(idB, session.HoldTurn)
	ctx := context.Background()
	if res := r.s.SendWith(ctx, koe, "beta", "from koe", messages.SendOptions{Origin: provenance.Koe("log-1")}); res.Outcome != messages.Queued || res.Waiting != messages.WaitSafePoint {
		t.Fatalf("send: %+v", res)
	}
	it.waiting(t, idB)
	if got := r.s.DiscardFrom(koe); len(got) != 1 || got[0].Text != "from koe" {
		t.Fatalf("discarded %+v", got)
	}
	r.s.Settle()
	if r.s.Pending(idB) != 0 || len(it.texts(idB)) != 0 || len(e.texts(idB)) != 0 {
		t.Fatalf("pending %d, in the turn %q, delivered %q", r.s.Pending(idB), it.texts(idB), e.texts(idB))
	}
	if n := e.texts(koe); len(n) != 0 {
		t.Fatalf("Koe's notices %q", n)
	}
	// The queue goes on: the next message waits for the next safe point.
	r.s.Send(ctx, idA, "beta", "next")
	it.waiting(t, idB)
	it.safePoint(idB)
	r.s.Settle()
	if got := it.texts(idB); !slices.Equal(got, []string{"next"}) {
		t.Fatalf("in the turn %q", got)
	}
}
