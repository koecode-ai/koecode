// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

// An on-demand agent terminal the provider has no command for is not
// available; the session goes on running.
func TestOnDemandTerminalWithoutCommandIsUnavailable(t *testing.T) {
	p := newStubProvider()
	p.launch = provider.Launch{Terminal: provider.TerminalOnDemand}
	m := newStubManager(t, p, nil)
	rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Terminal(rec.ID(), term.SlotAgent); !errors.Is(err, session.ErrTerminalUnavailable) {
		t.Fatalf("agent terminal: %v, want ErrTerminalUnavailable", err)
	}
	if !running(m, rec.ID()) {
		t.Fatal("the session stopped")
	}
}

// Shutdown waits for an on-demand agent terminal that is being stopped as
// unwatched: Host.Close takes it out of its owner before its process is
// gone, so closing the owner alone would return while it still leaves the
// process tracker (a write in StateDir, which made the temp-dir cleanup of
// TestOpenCodeAgentTerminalOverKoeWire fail under load on Linux).
func TestShutdownWaitsForUnwatchedTerminalStop(t *testing.T) {
	p := newStubProvider()
	p.launch = provider.Launch{Terminal: provider.TerminalOnDemand, Command: staying(t, fakecli.Spec{IgnoreStop: true})}
	m := newStubManager(t, p, func(cfg *session.Config) {
		cfg.UnwatchedGrace = 300 * time.Millisecond
		cfg.Grace = time.Second
	})
	rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tm, err := m.Terminal(rec.ID(), term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	owner := host.SessionOwner(rec.ID())
	deadline := time.Now().Add(5 * time.Second)
	for m.Host().Get(owner, string(term.SlotAgent)) != nil {
		if time.Now().After(deadline) {
			t.Fatal("the unwatched agent terminal was not stopped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-tm.Done():
		t.Skip("the terminal ended before Shutdown: its stop was not in flight")
	default:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-tm.Done():
	default:
		t.Fatal("Shutdown returned while the unwatched agent terminal was still stopping")
	}
}

// Stopping one session's unwatched agent terminal, which may wait for its
// process up to Config.Grace, does not hold the agent terminal of another
// session.
func TestOnDemandStopDoesNotHoldOtherSessions(t *testing.T) {
	p := newStubProvider()
	p.launch = provider.Launch{Terminal: provider.TerminalOnDemand, Command: staying(t, fakecli.Spec{IgnoreStop: true})}
	m := newStubManager(t, p, func(cfg *session.Config) {
		cfg.UnwatchedGrace = 200 * time.Millisecond
		cfg.Grace = 3 * time.Second
	})
	ctx := context.Background()
	a, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ta, err := m.Terminal(a.ID(), term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	// A's stop is in flight once its terminal left its owner and its
	// process (which ignores the signals) is still there.
	owner := host.SessionOwner(a.ID())
	deadline := time.Now().Add(5 * time.Second)
	for m.Host().Get(owner, string(term.SlotAgent)) != nil {
		if time.Now().After(deadline) {
			t.Fatal("A's unwatched agent terminal was not stopped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-ta.Done():
		t.Skip("A's terminal ended at once: its stop was not in flight")
	default:
	}
	start := time.Now()
	if _, err := m.Terminal(b.ID(), term.SlotAgent); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("B's agent terminal took %v: it waited for A's stop", d)
	}
}

// A /clear (EvStarted, source clear) ends the on-demand agent terminal,
// which showed the old conversation; the next one is started for the new
// one. Another start of the agent (resume) leaves it running.
func TestOnDemandTerminalEndsOnClear(t *testing.T) {
	p := newStubProvider()
	p.launch = provider.Launch{Terminal: provider.TerminalOnDemand, Command: staying(t, fakecli.Spec{})}
	m := newStubManager(t, p, func(cfg *session.Config) { cfg.UnwatchedGrace = time.Minute })
	rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	first, err := m.Terminal(rec.ID(), term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	owner := host.SessionOwner(rec.ID())
	s := p.session(rec.ID())
	s.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-" + rec.ID(), Source: provider.SourceResume})
	time.Sleep(200 * time.Millisecond)
	if m.Host().Get(owner, string(term.SlotAgent)) != first {
		t.Fatal("a resume ended the agent terminal")
	}
	s.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "new", Source: provider.SourceClear})
	select {
	case <-first.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the agent terminal of the old conversation still runs after /clear")
	}
	second, err := m.Terminal(rec.ID(), term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("the next viewer got the old terminal")
	}
	if !running(m, rec.ID()) {
		t.Fatal("the session stopped")
	}
}
