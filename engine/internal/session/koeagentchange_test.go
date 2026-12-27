// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// An agent that cannot run Koe is refused with its reason and the setting
// stays; an available one is saved; the agent Koe already has is no
// change.
func TestChangeKoeAgentChecks(t *testing.T) {
	cat := koeCatalog().
		withEntry("codex", func(a *provider.AgentInfo) { a.Login = provider.AgentLoginRequired }).
		withEntry("gemini", func(a *provider.AgentInfo) {
			a.Capabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityResume}
			a.AutoKind = provider.AutoSandbox
		})
	setting := &memKoeAgent{id: "claude_code"}
	e := newKoeAgentEngine(t, cat, setting)
	ctx := context.Background()
	cases := []struct {
		id    string
		state session.KoeAgentState
		auto  provider.AutoKind
	}{
		{"nope", session.KoeAgentUnknown, ""},
		{"gemini", session.KoeAgentNotEligible, provider.AutoSandbox},
		{"opencode", session.KoeAgentNotEligible, provider.AutoRules},
		{"nomcp", session.KoeAgentNotEligible, provider.AutoClassifier},
		{"codex", session.KoeAgentSignedOut, provider.AutoClassifier},
	}
	for _, c := range cases {
		changed, err := e.m.ChangeKoeAgent(ctx, c.id)
		ae, ok := errors.AsType[*session.KoeAgentError](err)
		if changed || !ok || ae.ID != c.id || ae.State != c.state || ae.AutoKind != c.auto {
			t.Errorf("%s: changed %v, err %v", c.id, changed, err)
		}
		if setting.KoeAgent() != "claude_code" || setting.saves != 0 {
			t.Errorf("%s: setting %q, %d saves", c.id, setting.KoeAgent(), setting.saves)
		}
	}
	// The same agent: nothing to do.
	if changed, err := e.m.ChangeKoeAgent(ctx, "claude_code"); changed || err != nil || setting.saves != 0 {
		t.Fatalf("same agent: %v, %v, %d saves", changed, err, setting.saves)
	}
	// Codex signed in: saved, and asking again is no change.
	e = newKoeAgentEngine(t, koeCatalog(), setting)
	if changed, err := e.m.ChangeKoeAgent(ctx, "codex"); !changed || err != nil || setting.KoeAgent() != "codex" || setting.saves != 1 {
		t.Fatalf("codex: %v, %v, setting %q", changed, err, setting.KoeAgent())
	}
	if changed, err := e.m.ChangeKoeAgent(ctx, "codex"); changed || err != nil || setting.saves != 1 {
		t.Fatalf("codex again: %v, %v, %d saves", changed, err, setting.saves)
	}
	if got := e.m.CurrentKoeAgent(); got != "codex" {
		t.Fatalf("current %q", got)
	}
}

// Koe's agent does not change while Koe is in a turn: the refusal says
// so and the setting stays; once Koe is idle it changes.
func TestChangeKoeAgentBusy(t *testing.T) {
	setting := &memKoeAgent{}
	e := newKoeAgentEngine(t, koeCatalog(), setting)
	ctx := context.Background()
	rec, _, err := e.m.EnsureKoe(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	s := e.stubs[koewire.AgentProviderClaudeCode].session(rec.ID())
	s.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	s.emit(provider.Event{Kind: provider.EvProcessingStarted})
	activity := func(want koewire.SessionActivity) func() bool {
		return func() bool {
			koe, ok := e.m.Session(rec.ID())
			return ok && koe.Status == koewire.SessionStatusRunning && koe.Activity == want
		}
	}
	testutil.Eventually(t, "Koe in a turn", 10*time.Second, activity(koewire.SessionActivityWorking))
	saves := setting.saves
	changed, err := e.m.ChangeKoeAgent(ctx, "codex")
	if be, ok := errors.AsType[*session.KoeBusyError](err); changed || !ok || be.Reason == "" {
		t.Fatalf("busy: %v, %v", changed, err)
	}
	if setting.KoeAgent() != "claude_code" || setting.saves != saves {
		t.Fatalf("setting %q after a refusal", setting.KoeAgent())
	}
	// The agent it has is still no change, busy or not.
	if changed, err := e.m.ChangeKoeAgent(ctx, "claude_code"); changed || err != nil {
		t.Fatalf("same agent while busy: %v, %v", changed, err)
	}
	s.emit(provider.Event{Kind: provider.EvProcessingFinished})
	testutil.Eventually(t, "Koe idle", 10*time.Second, activity(koewire.SessionActivityIdle))
	if changed, err := e.m.ChangeKoeAgent(ctx, "codex"); !changed || err != nil || setting.KoeAgent() != "codex" {
		t.Fatalf("idle: %v, %v, setting %q", changed, err, setting.KoeAgent())
	}
}
