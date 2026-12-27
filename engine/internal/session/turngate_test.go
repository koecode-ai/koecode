// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/turngate"
	"koecode.ai/engine/internal/wire/koewire"
)

// gatedSession is a running stub session of a manager that has gate.
func gatedSession(t *testing.T, gate *turngate.Gate) (*session.Manager, *stubProvider, string) {
	t.Helper()
	p := newStubProvider()
	m := newStubManager(t, p, func(c *session.Config) { c.Gate = gate })
	ctx := context.Background()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if err := m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	p.session(id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	testutil.Eventually(t, "session ready", 10*time.Second, func() bool {
		st, err := state(m, id)
		return err == nil && st.Status == koewire.SessionStatusRunning
	})
	return m, p, id
}

func (s *stubSession) typed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.prompts)
}

// While the engine drains, session.send (Deliver), SendPrompt and
// DeliverMessage are held, unanswered, and nothing is typed; once the drain
// is abandoned they go on as if sent then.
func TestDrainHoldsTurnOpenings(t *testing.T) {
	gate := turngate.New()
	m, p, id := gatedSession(t, gate)
	ctx := context.Background()
	gate.Drain()

	sent := make(chan error, 3)
	go func() { sent <- m.Deliver(ctx, id, session.Prompt{Text: "uno", MessageID: "m-1"}) }()
	go func() { sent <- m.SendPrompt(ctx, id, session.Prompt{Text: "dos"}) }()
	go func() {
		_, err := m.DeliverMessage(ctx, id, session.Delivery{Text: "[KoeCode] tres", Origin: provenance.Plan("p")})
		sent <- err
	}()
	testutil.Eventually(t, "the three held by the gate", 10*time.Second, func() bool { return gate.Held() == 3 })
	if got := p.session(id).typed(); len(got) != 0 {
		t.Fatalf("typed while draining: %q", got)
	}
	select {
	case err := <-sent:
		t.Fatalf("answered while draining: %v", err)
	default:
	}
	if st, _ := state(m, id); busy(&st) {
		t.Fatal("a turn opened while draining")
	}

	gate.Reopen()
	for range 3 {
		if err := <-sent; err != nil {
			t.Fatalf("after the drain: %v", err)
		}
	}
	if got := p.session(id).typed(); !slices.Contains(got, "uno") || !slices.Contains(got, "dos") {
		t.Fatalf("typed after the drain: %q", got)
	}
}

// A held session.send whose client goes away (Prompt.Hold) ends unanswered
// with nothing typed; resent with the same message_id after the drain, it
// is typed once.
func TestHeldSendEndsWithItsClient(t *testing.T) {
	gate := turngate.New()
	m, p, id := gatedSession(t, gate)
	gate.Drain()

	client, gone := context.WithCancel(context.Background())
	sent := make(chan error, 1)
	go func() {
		sent <- m.Deliver(context.Background(), id, session.Prompt{Text: "uno", MessageID: "m-1", Hold: client})
	}()
	testutil.Eventually(t, "the send held by the gate", 10*time.Second, func() bool { return gate.Held() == 1 })
	gone()
	if err := <-sent; !errors.Is(err, context.Canceled) {
		t.Fatalf("held send after its client went: %v", err)
	}
	gate.Reopen()
	if got := p.session(id).typed(); len(got) != 0 {
		t.Fatalf("typed: %q", got)
	}
	if err := m.Deliver(context.Background(), id, session.Prompt{Text: "uno", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Deliver(context.Background(), id, session.Prompt{Text: "uno", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	if got := p.session(id).typed(); !slices.Equal(got, []string{"uno"}) {
		t.Fatalf("typed after the resend: %q", got)
	}
}

// A send through the gate holds its admission until the prompt is typed:
// a drain that begins meanwhile sees it in flight.
func TestSendInFlightUntilTyped(t *testing.T) {
	gate := turngate.New()
	m, _, id := gatedSession(t, gate)
	if err := m.SendPrompt(context.Background(), id, session.Prompt{Text: "uno"}); err != nil {
		t.Fatal(err)
	}
	if gate.Drain() {
		t.Fatal("a typed prompt still in flight")
	}
	gate.Reopen()
}
