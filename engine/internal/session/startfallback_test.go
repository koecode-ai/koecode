// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// watchedSession is a stub session whose agent terminal's start is told
// by WaitStarted (provider.StartWatcher).
type watchedSession struct {
	*stubSession
	wait func(cfg provider.SessionConfig) error
}

func (s watchedSession) WaitStarted(context.Context) error { return s.wait(s.cfg) }

// fallbackProvider is a stub provider whose sessions open in an agent
// terminal (TerminalAlways) until the engine opens one again with
// SessionConfig.StartFallback, which opens with none (as an ACP agent's
// session does over ACP); wait is the terminal's start.
func fallbackProvider(t *testing.T, wait func(cfg provider.SessionConfig) error) *stubProvider {
	p := newStubProvider()
	p.caps = []koewire.ProviderCapability{koewire.ProviderCapabilityResume}
	cmd := staying(t, fakecli.Spec{})
	p.wrap = func(s *stubSession) provider.Session {
		if s.cfg.StartFallback != nil {
			return s
		}
		s.setLaunch(provider.Launch{Terminal: provider.TerminalAlways, Command: cmd})
		return watchedSession{stubSession: s, wait: wait}
	}
	return p
}

// A session whose agent terminal did not start (a *provider.FallbackError
// from WaitStarted) has that terminal stopped and its provider session
// closed, and is opened once more with SessionConfig.StartFallback: the
// provider runs the same conversation another way, and the session runs,
// without an agent terminal. A start that succeeds opens once.
func TestStartFallback(t *testing.T) {
	reason := texts.AgentTerminalUnavailable("Agent")
	t.Run("readiness timeout closes a running terminal", func(t *testing.T) {
		var agent *term.Terminal
		p := fallbackProvider(t, func(cfg provider.SessionConfig) error {
			agent = cfg.Spawner.Get(string(term.SlotAgent))
			if agent == nil || agent.Ended() {
				return errors.New("expected a running terminal")
			}
			return &provider.FallbackError{Reason: reason, Err: context.DeadlineExceeded}
		})
		m := newStubManager(t, p, nil)
		rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if !agent.Ended() {
			t.Fatal("terminal not reaped on fallback")
		}
		if len(p.opened) != 2 {
			t.Fatalf("opened %d times, want 2", len(p.opened))
		}
		s := p.session(rec.ID())
		if s.cfg.StartFallback == nil || s.cfg.StartFallback.Reason.Code != reason.Code {
			t.Fatalf("the second open's StartFallback %+v, want the terminal's reason", s.cfg.StartFallback)
		}
		if !running(m, rec.ID()) {
			t.Fatal("the session is not running")
		}
		if m.Host().Get(host.SessionOwner(rec.ID()), string(term.SlotAgent)) != nil {
			t.Fatal("the agent terminal that did not start still runs")
		}
		got, _ := m.Session(rec.ID())
		if slices.Contains(got.ProviderCapabilities, koewire.ProviderCapabilityAgentTerminal) {
			t.Fatalf("capabilities %q announce an agent terminal", got.ProviderCapabilities)
		}
	})
	t.Run("started", func(t *testing.T) {
		p := fallbackProvider(t, func(provider.SessionConfig) error { return nil })
		m := newStubManager(t, p, nil)
		rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.opened) != 1 || p.session(rec.ID()).cfg.StartFallback != nil {
			t.Fatalf("opened %d times", len(p.opened))
		}
		if m.Host().Get(host.SessionOwner(rec.ID()), string(term.SlotAgent)) == nil {
			t.Fatal("no agent terminal")
		}
		got, _ := m.Session(rec.ID())
		if !slices.Contains(got.ProviderCapabilities, koewire.ProviderCapabilityAgentTerminal) {
			t.Fatalf("capabilities %q", got.ProviderCapabilities)
		}
	})
	t.Run("another error fails the start", func(t *testing.T) {
		failed := errors.New("broken")
		p := fallbackProvider(t, func(provider.SessionConfig) error { return failed })
		m := newStubManager(t, p, nil)
		rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir()})
		if err == nil {
			if running(m, rec.ID()) {
				t.Fatal("a start that failed runs")
			}
		}
		if len(p.opened) != 1 {
			t.Fatalf("opened %d times, want 1", len(p.opened))
		}
		if m.Host().Get(host.SessionOwner(rec.ID()), string(term.SlotAgent)) != nil {
			t.Fatal("the agent terminal still runs")
		}
	})
}
