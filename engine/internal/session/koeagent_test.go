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
	"koecode.ai/engine/internal/wire/koewire"
)

// memKoeAgent is Koe's agent setting in memory.
type memKoeAgent struct {
	mu    sync.Mutex
	id    string
	saves int
}

func (s *memKoeAgent) KoeAgent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id
}

func (s *memKoeAgent) SetKoeAgent(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.id = id
	s.saves++
	return nil
}

// koeCatalog is a catalogue where Claude Code and Codex fit Koe (MCP,
// resume, an auto mode that judges each action), OpenCode does not (its
// Auto is fixed rules), Gemini does not (no resume), and «nomcp» has no MCP
// tools.
func koeCatalog() listCatalog {
	resume := []koewire.ProviderCapability{koewire.ProviderCapabilityResume}
	return listCatalog{
		{ID: "claude_code", Name: "Claude Code", Kind: koewire.AgentProviderClaudeCode, Available: true, MCP: true, Capabilities: resume, AutoKind: provider.AutoClassifier},
		{ID: "codex", Name: "Codex", Kind: koewire.AgentProviderCodex, Available: true, MCP: true, Capabilities: resume, AutoKind: provider.AutoClassifier},
		{ID: "opencode", Name: "OpenCode", Kind: koewire.AgentProviderOpencode, Available: true, MCP: true, Capabilities: resume, AutoKind: provider.AutoRules},
		{ID: "gemini", Name: "Gemini CLI", Kind: koewire.AgentProviderAcp, Available: true, MCP: true, AutoKind: provider.AutoRules},
		{ID: "nomcp", Name: "No MCP", Kind: koewire.AgentProviderAcp, Available: true, Capabilities: resume, AutoKind: provider.AutoClassifier},
	}
}

// withEntry is c with the entry id changed by f.
func (c listCatalog) withEntry(id string, f func(*provider.AgentInfo)) listCatalog {
	for i := range c {
		if c[i].ID == id {
			f(&c[i])
		}
	}
	return c
}

func newKoeAgentEngine(t *testing.T, catalog listCatalog, setting *memKoeAgent) *launchEngine {
	t.Helper()
	home := t.TempDir()
	return newLaunchEngine(t, catalog, func(c *session.Config) {
		c.Home = home
		c.KoeAgentSetting = setting
	})
}

// koeKind is the provider Koe was saved with.
func koeKind(t *testing.T, m *session.Manager) koewire.AgentProvider {
	t.Helper()
	koe, ok := m.Orchestrator()
	if !ok || koe.Provider == nil {
		t.Fatalf("Koe = %+v, %v", koe, ok)
	}
	return *koe.Provider
}

// TestKoeAgentDefaultsToClaudeCode: a new Koe on an engine with Claude
// Code runs it, and the setting says so.
func TestKoeAgentDefaultsToClaudeCode(t *testing.T) {
	setting := &memKoeAgent{}
	e := newKoeAgentEngine(t, koeCatalog(), setting)
	rec, created, err := e.m.EnsureKoe(context.Background(), "")
	if err != nil || !created {
		t.Fatalf("EnsureKoe: %v, created %v", err, created)
	}
	if k := koeKind(t, e.m); k != koewire.AgentProviderClaudeCode {
		t.Fatalf("Koe runs %s, want claude_code", k)
	}
	if setting.KoeAgent() != "claude_code" {
		t.Fatalf("setting = %q", setting.KoeAgent())
	}
	if e.opened(t, koewire.AgentProviderClaudeCode, rec.ID()).SessionID != rec.ID() {
		t.Fatal("Koe did not open on Claude Code")
	}
}

// TestKoeAgentsListsTheOnesThatFit: Claude Code and Codex, never an agent
// without MCP tools, without resume or whose Auto is not a classifier;
// each with its state.
func TestKoeAgentsListsTheOnesThatFit(t *testing.T) {
	cat := koeCatalog().withEntry("codex", func(a *provider.AgentInfo) { a.Login = provider.AgentLoginRequired })
	e := newKoeAgentEngine(t, cat, &memKoeAgent{})
	got := map[string]session.KoeAgentState{}
	var order []string
	for _, o := range e.m.KoeAgents(context.Background()) {
		got[o.Info.ID] = o.State
		order = append(order, o.Info.ID)
	}
	if len(order) != 2 || order[0] != "claude_code" || order[1] != "codex" {
		t.Fatalf("KoeAgents = %v", order)
	}
	if got["claude_code"] != session.KoeAgentAvailable || got["codex"] != session.KoeAgentSignedOut {
		t.Fatalf("states = %v", got)
	}

	missing := newKoeAgentEngine(t, koeCatalog().withEntry("codex", func(a *provider.AgentInfo) { a.Available = false }), &memKoeAgent{})
	for _, o := range missing.m.KoeAgents(context.Background()) {
		if o.Info.ID == "codex" && o.State != session.KoeAgentNotInstalled {
			t.Fatalf("codex not installed: state %s", o.State)
		}
	}
}

// TestKoeFits: the one check of what can run Koe.
func TestKoeFits(t *testing.T) {
	for _, a := range koeCatalog() {
		want := a.ID == "claude_code" || a.ID == "codex"
		if session.KoeFits(a) != want {
			t.Errorf("KoeFits(%s) = %v, want %v", a.ID, !want, want)
		}
	}
	sandbox := provider.AgentInfo{MCP: true, Capabilities: []koewire.ProviderCapability{koewire.ProviderCapabilityResume}, AutoKind: provider.AutoSandbox}
	if session.KoeFits(sandbox) {
		t.Error("an agent whose Auto is a sandbox fits Koe")
	}
}

// TestKoeAgentWithoutClaudeCode: with Claude Code signed out (or missing)
// Koe runs on Codex, and the setting says so.
func TestKoeAgentWithoutClaudeCode(t *testing.T) {
	for name, f := range map[string]func(*provider.AgentInfo){
		"signed out":    func(a *provider.AgentInfo) { a.Login = provider.AgentLoginRequired },
		"not installed": func(a *provider.AgentInfo) { a.Available = false },
	} {
		t.Run(name, func(t *testing.T) {
			setting := &memKoeAgent{}
			e := newKoeAgentEngine(t, koeCatalog().withEntry("claude_code", f), setting)
			if _, _, err := e.m.EnsureKoe(context.Background(), ""); err != nil {
				t.Fatal(err)
			}
			if k := koeKind(t, e.m); k != koewire.AgentProviderCodex {
				t.Fatalf("Koe runs %s, want codex", k)
			}
			if setting.KoeAgent() != "codex" {
				t.Fatalf("setting = %q", setting.KoeAgent())
			}
		})
	}
}

// TestKoeAgentFollowsTheDefaultAgentRule: without Claude Code, the agent
// of a new session wins among the ones that can run Koe.
func TestKoeAgentFollowsTheDefaultAgentRule(t *testing.T) {
	resume := []koewire.ProviderCapability{koewire.ProviderCapabilityResume}
	cat := koeCatalog().withEntry("claude_code", func(a *provider.AgentInfo) { a.Available = false })
	cat = append(cat, provider.AgentInfo{ID: "grok", Name: "Grok", Kind: koewire.AgentProviderAcp, Available: true, MCP: true, Capabilities: resume, AutoKind: provider.AutoClassifier})
	setting := &memKoeAgent{}
	e := newKoeAgentEngine(t, cat, setting)
	e.d.mu.Lock()
	e.d.session = "grok"
	e.d.mu.Unlock()
	if _, _, err := e.m.EnsureKoe(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	koe, _ := e.m.Orchestrator()
	if koeKind(t, e.m) != koewire.AgentProviderAcp || koe.Agent == nil || *koe.Agent != "grok" || setting.KoeAgent() != "grok" {
		t.Fatalf("Koe = %+v agent %v, setting %q; want grok", koe.Provider, koe.Agent, setting.KoeAgent())
	}
}

// TestKoeAgentNoneFits: with no agent that can run Koe, koe.ensure is
// unavailable and nothing is created nor saved.
func TestKoeAgentNoneFits(t *testing.T) {
	cat := koeCatalog().
		withEntry("claude_code", func(a *provider.AgentInfo) { a.Available = false }).
		withEntry("codex", func(a *provider.AgentInfo) { a.Login = provider.AgentLoginRequired })
	setting := &memKoeAgent{}
	e := newKoeAgentEngine(t, cat, setting)
	_, created, err := e.m.EnsureKoe(context.Background(), "")
	var ae *session.KoeAgentError
	if !errors.Is(err, session.ErrNoProvider) || !errors.As(err, &ae) || ae.ID != "" || created {
		t.Fatalf("EnsureKoe: %v, created %v", err, created)
	}
	if _, ok := e.m.Orchestrator(); ok || setting.KoeAgent() != "" {
		t.Fatalf("Koe created or setting saved (%q)", setting.KoeAgent())
	}
}

// TestKoeAgentSavedUnavailable: the saved agent is not available: Koe is
// not created, the error names the agent and why, the setting stays and
// no other agent is taken.
func TestKoeAgentSavedUnavailable(t *testing.T) {
	for name, c := range map[string]struct {
		f     func(*provider.AgentInfo)
		state session.KoeAgentState
	}{
		"not installed": {func(a *provider.AgentInfo) { a.Available = false }, session.KoeAgentNotInstalled},
		"signed out":    {func(a *provider.AgentInfo) { a.Login = provider.AgentLoginRequired }, session.KoeAgentSignedOut},
		"not eligible":  {func(a *provider.AgentInfo) { a.AutoKind = provider.AutoRules }, session.KoeAgentNotEligible},
	} {
		t.Run(name, func(t *testing.T) {
			setting := &memKoeAgent{id: "codex"}
			e := newKoeAgentEngine(t, koeCatalog().withEntry("codex", c.f), setting)
			_, _, err := e.m.EnsureKoe(context.Background(), "")
			var ae *session.KoeAgentError
			if !errors.As(err, &ae) || ae.ID != "codex" || ae.Name != "Codex" || ae.State != c.state {
				t.Fatalf("EnsureKoe: %v (%+v)", err, ae)
			}
			if _, ok := e.m.Orchestrator(); ok || setting.KoeAgent() != "codex" || setting.saves != 0 {
				t.Fatalf("Koe created or setting changed (%q, %d saves)", setting.KoeAgent(), setting.saves)
			}
		})
	}
	// A saved id the catalogue no longer has.
	setting := &memKoeAgent{id: "gone"}
	e := newKoeAgentEngine(t, koeCatalog(), setting)
	_, _, err := e.m.EnsureKoe(context.Background(), "")
	var ae *session.KoeAgentError
	if !errors.As(err, &ae) || ae.ID != "gone" || ae.State != session.KoeAgentNotInstalled {
		t.Fatalf("EnsureKoe on a removed agent: %v", err)
	}
}

// TestKoeAgentMigration: a Koe created before the setting keeps its agent
// and its conversation when the engine with the setting starts: the
// setting takes its agent, and its next start resumes the same
// conversation.
func TestKoeAgentMigration(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	old := newStubProvider()
	m1 := newStubManager(t, old, func(c *session.Config) { c.Home = home; c.StateDir = state })
	rec, _, err := m1.EnsureKoe(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	<-old.opened
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m1.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	before, ok := m1.Store().Session(rec.ID())
	if !ok || before.AgentSessionID == "" {
		t.Fatalf("Koe's conversation not saved: %+v", before)
	}

	setting := &memKoeAgent{}
	p := newStubProvider()
	m2 := newStubManager(t, p, func(c *session.Config) {
		c.Home, c.StateDir, c.Agents, c.KoeAgentSetting = home, state, koeCatalog(), setting
	})
	if err := m2.SettleKoeAgent(); err != nil {
		t.Fatal(err)
	}
	if setting.KoeAgent() != "claude_code" {
		t.Fatalf("setting = %q, want claude_code", setting.KoeAgent())
	}
	again, created, err := m2.EnsureKoe(context.Background(), "")
	if err != nil || created || again.ID() != rec.ID() {
		t.Fatalf("EnsureKoe after the migration: %s created %v, %v", again.ID(), created, err)
	}
	if err := m2.Resume(context.Background(), rec.ID()); err != nil {
		t.Fatal(err)
	}
	<-p.opened
	if got := p.session(rec.ID()).cfg.AgentSessionID; got != before.AgentSessionID {
		t.Fatalf("Koe resumed conversation %q, want %q", got, before.AgentSessionID)
	}
	if setting.saves != 1 {
		t.Fatalf("setting saved %d times, want 1", setting.saves)
	}
}

// TestKoeAgentBeforeKoeRan: on a fresh engine, with no Koe and nothing
// saved, Koe's agent is the one a new Koe would get, without saving it:
// Claude Code when available, Codex without it, and Claude Code, the
// default, when no agent can run Koe. So Manager can be judged (and
// turned on) before Koe ever ran.
func TestKoeAgentBeforeKoeRan(t *testing.T) {
	for name, c := range map[string]struct {
		cat  listCatalog
		want string
	}{
		"claude code": {koeCatalog(), "claude_code"},
		"codex":       {koeCatalog().withEntry("claude_code", func(a *provider.AgentInfo) { a.Available = false }), "codex"},
		"none": {koeCatalog().
			withEntry("claude_code", func(a *provider.AgentInfo) { a.Available = false }).
			withEntry("codex", func(a *provider.AgentInfo) { a.Login = provider.AgentLoginRequired }), "claude_code"},
	} {
		t.Run(name, func(t *testing.T) {
			setting := &memKoeAgent{}
			e := newKoeAgentEngine(t, c.cat, setting)
			info, ok := e.m.KoeAgent(context.Background())
			if !ok || info.ID != c.want {
				t.Fatalf("KoeAgent = %q, %v; want %q", info.ID, ok, c.want)
			}
			if session.KoeRefusal(info) != nil {
				t.Fatalf("%s refused for Koe", info.ID)
			}
			if setting.saves != 0 {
				t.Fatalf("the choice was saved (%q)", setting.KoeAgent())
			}
		})
	}
}
