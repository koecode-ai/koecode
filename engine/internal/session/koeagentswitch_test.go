// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// loggedKoeAgent is Koe's agent setting that also keeps Koe's log of the
// changes of agent.
type loggedKoeAgent struct {
	*memKoeAgent
	mu      sync.Mutex
	changes []session.KoeAgentChange
}

func (l *loggedKoeAgent) LogKoeAgentChange(c session.KoeAgentChange) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.changes = append(l.changes, c)
}

func (l *loggedKoeAgent) logged() []session.KoeAgentChange {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]session.KoeAgentChange(nil), l.changes...)
}

// switchEngine is an engine with Koe running idle on Claude Code, whose
// conversation is agent-<id>.
func switchEngine(t *testing.T, cat listCatalog, extra ...func(*session.Config)) (*launchEngine, *loggedKoeAgent, session.Record) {
	t.Helper()
	setting := &loggedKoeAgent{memKoeAgent: &memKoeAgent{}}
	home := t.TempDir()
	e := newLaunchEngine(t, cat, func(c *session.Config) {
		c.Home = home
		c.KoeAgentSetting = setting
		for _, f := range extra {
			f(c)
		}
	})
	// Koe's handoff is held in its record and pulled by the delivery queue.
	pullHeld(t, e.m)
	rec, _, err := e.m.EnsureKoe(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	koeIdle(t, e, koewire.AgentProviderClaudeCode, rec.ID())
	rec, _ = e.m.Store().Session(rec.ID())
	return e, setting, rec
}

// koeIdle makes Koe's agent of kind start and waits until Koe is idle.
func koeIdle(t *testing.T, e *launchEngine, kind koewire.AgentProvider, id string) {
	t.Helper()
	s := e.stubs[kind].session(id)
	s.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-" + id})
	testutil.Eventually(t, "Koe idle on "+string(kind), 10*time.Second, func() bool {
		koe, ok := e.m.Session(id)
		return ok && koe.Status == koewire.SessionStatusRunning && koe.Activity == koewire.SessionActivityIdle &&
			koe.Provider != nil && *koe.Provider == kind
	})
}

// An idle Koe moves to Codex: the same session (id, name, folder, role),
// Codex as its agent with a new conversation, the handoff pending in the
// same record, clients told with session.upsert, the change in Koe's log,
// and Koe running again on Codex; Claude Code's conversation is not
// touched.
func TestKoeAgentSwitchIdle(t *testing.T) {
	e, setting, before := switchEngine(t, koeCatalog())
	ctx := context.Background()
	id := before.ID()
	oldConv := before.AgentSessionID
	if oldConv == "" {
		t.Fatal("Koe has no conversation")
	}
	sub := e.m.Subscribe(session.SubscribeOptions{SessionID: id})
	defer sub.Close()

	changed, err := e.m.ChangeKoeAgent(ctx, "codex")
	if !changed || err != nil {
		t.Fatalf("change: %v, %v", changed, err)
	}
	cfg := e.opened(t, koewire.AgentProviderCodex, id)
	if cfg.AgentSessionID != "" {
		t.Fatalf("Codex resumed %q: want a new conversation", cfg.AgentSessionID)
	}
	if cfg.SessionID != id || cfg.Cwd != before.Session.FullPath || cfg.PermissionMode != session.KoePermissionMode {
		t.Fatalf("opened on Codex with %+v", cfg)
	}
	after, _ := e.m.Store().Session(id)
	if after.Session.Name != before.Session.Name || after.Session.FullPath != before.Session.FullPath ||
		!after.Session.IsOrchestrator || *after.Session.Provider != koewire.AgentProviderCodex {
		t.Fatalf("record after = %+v", after.Session)
	}
	h, ok := e.m.KoeHandoffPending(id)
	if !ok || h.From != "claude_code" || h.FromConversation != oldConv || h.To != "codex" || h.At.IsZero() {
		t.Fatalf("handoff = %+v, %v", h, ok)
	}
	if setting.KoeAgent() != "codex" {
		t.Fatalf("setting %q", setting.KoeAgent())
	}
	if l := setting.logged(); len(l) != 1 || l[0] != h {
		t.Fatalf("log = %+v", l)
	}
	if s := e.stubs[koewire.AgentProviderClaudeCode].session(id); s.cfg.AgentSessionID != "" && s.cfg.AgentSessionID != oldConv {
		t.Fatalf("Claude Code's conversation moved: %q", s.cfg.AgentSessionID)
	}
	upserted := false
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for !upserted {
		ev, err := sub.Next(tctx)
		if err != nil {
			t.Fatal("no session.upsert with Codex")
		}
		if u, ok := ev.Frame.(*koewire.SessionUpsert); ok && u.Session.Provider != nil && *u.Session.Provider == koewire.AgentProviderCodex {
			upserted = u.Session.ID == id && u.Session.Role != nil && *u.Session.Role == koewire.SessionRoleOrchestrator
		}
	}
}

// A stopped Koe: the change is saved, nothing starts; its next start opens
// a new conversation on the new agent, the handoff still pending. A
// second change before that start keeps the handoff from the conversation
// Koe really had, and going back to the first agent is a change too.
func TestKoeAgentSwitchStopped(t *testing.T) {
	e, setting, before := switchEngine(t, koeCatalog())
	ctx := context.Background()
	id := before.ID()
	if err := e.m.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.m.ChangeKoeAgent(ctx, "codex"); !changed || err != nil {
		t.Fatalf("change: %v, %v", changed, err)
	}
	if e.stubs[koewire.AgentProviderCodex].session(id) != nil {
		t.Fatal("a stopped Koe started on its new agent")
	}
	rec, _ := e.m.Store().Session(id)
	if rec.AgentSessionID != "" || *rec.Session.Provider != koewire.AgentProviderCodex || rec.KoeHandoff == nil {
		t.Fatalf("record = %+v", rec)
	}
	// Back to Claude Code before Koe started: a change, from Codex with no
	// conversation in the log, the handoff still from the first one.
	if changed, err := e.m.ChangeKoeAgent(ctx, "claude_code"); !changed || err != nil {
		t.Fatalf("back: %v, %v", changed, err)
	}
	l := setting.logged()
	if len(l) != 2 || l[1].From != "codex" || l[1].FromConversation != "" || l[1].To != "claude_code" {
		t.Fatalf("log = %+v", l)
	}
	h, ok := e.m.KoeHandoffPending(id)
	if !ok || h.From != "claude_code" || h.FromConversation != before.AgentSessionID || h.To != "claude_code" {
		t.Fatalf("handoff = %+v", h)
	}
	if err := e.m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	if cfg := e.opened(t, koewire.AgentProviderClaudeCode, id); cfg.AgentSessionID != "" {
		t.Fatalf("resumed %q: want a new conversation", cfg.AgentSessionID)
	}
}

// Koe's agent no longer available: koe.ensure and session.start fail
// naming it and why, Koe stays on it; another agent then works, with a new
// conversation.
func TestKoeAgentUnavailableAtStart(t *testing.T) {
	cat := koeCatalog()
	e, setting, before := switchEngine(t, cat)
	ctx := context.Background()
	id := before.ID()
	if _, err := e.m.ChangeKoeAgent(ctx, "codex"); err != nil {
		t.Fatal(err)
	}
	handoffOn(t, e, koewire.AgentProviderCodex, id)
	if err := e.m.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	cat.withEntry("codex", func(a *provider.AgentInfo) { a.Available = false })
	for name, err := range map[string]error{
		"start":  e.m.Resume(ctx, id),
		"ensure": func() error { _, _, err := e.m.EnsureKoe(ctx, ""); return err }(),
	} {
		ae, ok := errors.AsType[*session.KoeAgentError](err)
		if !ok || ae.ID != "codex" || ae.State != session.KoeAgentNotInstalled || !errors.Is(err, session.ErrNoProvider) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if setting.KoeAgent() != "codex" || koeKind(t, e.m) != koewire.AgentProviderCodex {
		t.Fatalf("Koe moved: setting %q, kind %s", setting.KoeAgent(), koeKind(t, e.m))
	}
	if changed, err := e.m.ChangeKoeAgent(ctx, "claude_code"); !changed || err != nil {
		t.Fatalf("change: %v, %v", changed, err)
	}
	if err := e.m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	if cfg := e.opened(t, koewire.AgentProviderClaudeCode, id); cfg.AgentSessionID != "" {
		t.Fatalf("resumed %q: want a new conversation", cfg.AgentSessionID)
	}
}
