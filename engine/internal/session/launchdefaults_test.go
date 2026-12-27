// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/agentsettings"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// listCatalog is an agent catalogue of fixed entries.
type listCatalog []provider.AgentInfo

func (c listCatalog) List(context.Context) []provider.AgentInfo { return slices.Clone(c) }

func (c listCatalog) Lookup(_ context.Context, id string) (provider.AgentInfo, bool) {
	i := slices.IndexFunc(c, func(a provider.AgentInfo) bool { return a.ID == id })
	if i < 0 {
		return provider.AgentInfo{}, false
	}
	return c[i], true
}

func (listCatalog) Add(context.Context, string, string, []string) (provider.AgentInfo, error) {
	return provider.AgentInfo{}, errors.New("no")
}

func (listCatalog) Remove(context.Context, string) error { return errors.New("no") }

// agentDefaults are mutable per-agent launch defaults (the settings).
type agentDefaults struct {
	mu      sync.Mutex
	mode    map[string]koewire.PermissionMode
	model   map[string]string
	session string
}

func (d *agentDefaults) set(id string, mode koewire.PermissionMode, model string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mode[id], d.model[id] = mode, model
}

func (d *agentDefaults) launch(info provider.AgentInfo) (koewire.PermissionMode, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.mode[info.ID], d.model[info.ID]
}

func (d *agentDefaults) sessionAgent(context.Context) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.session
}

// launchEngine is a manager over stub providers of the four kinds, with a
// catalogue that has Claude Code, Codex, OpenCode and Gemini (ACP).
type launchEngine struct {
	m     *session.Manager
	stubs map[koewire.AgentProvider]*stubProvider
	d     *agentDefaults
}

func newLaunchEngine(t *testing.T, catalog listCatalog, extra ...func(*session.Config)) *launchEngine {
	t.Helper()
	e := &launchEngine{stubs: map[koewire.AgentProvider]*stubProvider{},
		d: &agentDefaults{mode: map[string]koewire.PermissionMode{}, model: map[string]string{}}}
	var ps []provider.Provider
	for _, k := range []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderCodex, koewire.AgentProviderOpencode, koewire.AgentProviderAcp} {
		p := newStubProvider()
		p.kind = k
		e.stubs[k] = p
		ps = append(ps, p)
	}
	first := e.stubs[koewire.AgentProviderClaudeCode]
	e.m = newStubManager(t, first, func(c *session.Config) {
		c.Providers = ps
		c.Agents = catalog
		c.LaunchDefaults = e.d.launch
		c.DefaultAgent = e.d.sessionAgent
		for _, f := range extra {
			f(c)
		}
	})
	return e
}

func fourAgents() listCatalog {
	return listCatalog{
		{ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Available: true},
		{ID: "codex", Kind: koewire.AgentProviderCodex, Available: true},
		{ID: "opencode", Kind: koewire.AgentProviderOpencode, Available: true},
		{ID: "gemini", Kind: koewire.AgentProviderAcp, Available: true},
	}
}

// opened is the configuration the provider got for the session's last
// launch.
func (e *launchEngine) opened(t *testing.T, kind koewire.AgentProvider, id string) provider.SessionConfig {
	t.Helper()
	s := e.stubs[kind].session(id)
	if s == nil {
		t.Fatalf("%s: session %s not opened", kind, id)
	}
	return s.cfg
}

// A session without its own mode or model takes its agent's default at
// each launch and resume, its record staying empty; one with its own keeps
// it; Koe takes no default.
func TestLaunchDefaultsPerAgent(t *testing.T) {
	ctx := context.Background()
	e := newLaunchEngine(t, fourAgents())
	cases := []struct {
		agent string
		kind  koewire.AgentProvider
	}{
		{"claude_code", koewire.AgentProviderClaudeCode},
		{"codex", koewire.AgentProviderCodex},
		{"opencode", koewire.AgentProviderOpencode},
		{"gemini", koewire.AgentProviderAcp},
	}
	for _, c := range cases {
		e.d.set(c.agent, koewire.PermissionModePlan, "model-a-"+c.agent)
	}
	for _, c := range cases {
		t.Run(c.agent, func(t *testing.T) {
			def, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Agent: c.agent})
			if err != nil {
				t.Fatal(err)
			}
			own, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Agent: c.agent,
				PermissionMode: koewire.PermissionModeAutoMode, Model: "own-model"})
			if err != nil {
				t.Fatal(err)
			}
			if got := e.opened(t, c.kind, def.ID()); got.PermissionMode != koewire.PermissionModePlan || got.Model != "model-a-"+c.agent {
				t.Fatalf("default session opened with %q %q", got.PermissionMode, got.Model)
			}
			if def.PermissionMode != "" || def.Model != "" {
				t.Fatalf("the default session's record keeps %q %q", def.PermissionMode, def.Model)
			}
			if got := e.opened(t, c.kind, own.ID()); got.PermissionMode != koewire.PermissionModeAutoMode || got.Model != "own-model" {
				t.Fatalf("own session opened with %q %q", got.PermissionMode, got.Model)
			}
			if own.PermissionMode != koewire.PermissionModeAutoMode || own.Model != "own-model" {
				t.Fatalf("own session's record %q %q", own.PermissionMode, own.Model)
			}

			// The default changes: the session without its own takes it on
			// its resume, the other keeps its own.
			e.d.set(c.agent, koewire.PermissionModeBypassPermissions, "model-b")
			for _, id := range []string{def.ID(), own.ID()} {
				if err := e.m.Close(ctx, id); err != nil {
					t.Fatal(err)
				}
				waitStopped(t, e.m, id)
				if err := e.m.Resume(ctx, id); err != nil {
					t.Fatal(err)
				}
			}
			if got := e.opened(t, c.kind, def.ID()); got.PermissionMode != koewire.PermissionModeBypassPermissions || got.Model != "model-b" {
				t.Fatalf("default session resumed with %q %q", got.PermissionMode, got.Model)
			}
			if got := e.opened(t, c.kind, own.ID()); got.PermissionMode != koewire.PermissionModeAutoMode || got.Model != "own-model" {
				t.Fatalf("own session resumed with %q %q", got.PermissionMode, got.Model)
			}
		})
	}

	// Koe keeps its rules: always its agent's auto mode, no agent setting.
	koe, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Orchestrator: true, Provider: koewire.AgentProviderClaudeCode})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.opened(t, koewire.AgentProviderClaudeCode, koe.ID()); got.PermissionMode != koewire.PermissionModeAutoMode || got.Model != "" {
		t.Fatalf("Koe opened with %q %q", got.PermissionMode, got.Model)
	}
}

// A session that names no agent nor provider runs the settings' session
// agent; one the catalogue does not have installed falls back to the first
// provider; Koe never takes it; a provider named wins.
func TestCreateDefaultSessionAgent(t *testing.T) {
	ctx := context.Background()
	cat := fourAgents()
	cat = append(cat, provider.AgentInfo{ID: "missing-acp", Kind: koewire.AgentProviderAcp})
	e := newLaunchEngine(t, cat)
	check := func(rec session.Record, kind koewire.AgentProvider, agent string) {
		t.Helper()
		if rec.Session.Provider == nil || *rec.Session.Provider != kind {
			t.Fatalf("provider %v, want %s", rec.Session.Provider, kind)
		}
		got := ""
		if rec.Session.Agent != nil {
			got = *rec.Session.Agent
		}
		if got != agent {
			t.Fatalf("agent %q, want %q", got, agent)
		}
	}

	e.d.session = "codex"
	rec, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	check(rec, koewire.AgentProviderCodex, "")

	e.d.session = "gemini"
	rec, err = e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	check(rec, koewire.AgentProviderAcp, "gemini")

	rec, err = e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Provider: koewire.AgentProviderOpencode})
	if err != nil {
		t.Fatal(err)
	}
	check(rec, koewire.AgentProviderOpencode, "")

	koe, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Orchestrator: true})
	if err != nil {
		t.Fatal(err)
	}
	check(koe, koewire.AgentProviderClaudeCode, "")

	// Not installed: the first provider.
	e.d.session = "missing-acp"
	rec, err = e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	check(rec, koewire.AgentProviderClaudeCode, "")
}

// A session that names no agent nor provider has nothing to start in an
// engine whose first provider cannot run now: one with only the ACP
// provider, or the engine's own, which always runs Claude Code, while it
// has no CLI it runs. It is refused with the reason its default agent
// cannot run, the saved one while the catalogue has it, else Claude Code.
// Nothing is saved, and Koe, created as a session, is refused the same
// way. An agent that can run still does, and so does Claude Code once the
// catalogue says its CLI is one the engine runs.
func TestCreateWithNoNativeAgentIsRefused(t *testing.T) {
	ctx := context.Background()
	notFound := func(name string) koewire.Text { return texts.AgentNotFound(name, name) }
	for _, first := range []koewire.AgentProvider{koewire.AgentProviderAcp, koewire.AgentProviderClaudeCode} {
		t.Run(string(first), func(t *testing.T) {
			cat := listCatalog{
				{ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code", UnavailableText: notFound("claude")},
				{ID: "codex", Kind: koewire.AgentProviderCodex, Name: "Codex", UnavailableText: notFound("codex")},
				{ID: "gemini", Kind: koewire.AgentProviderAcp, Name: "Gemini", Available: true},
			}
			d := &agentDefaults{mode: map[string]koewire.PermissionMode{}, model: map[string]string{}}
			only := newStubProvider()
			only.kind = first
			m := newStubManager(t, only, func(c *session.Config) {
				c.Agents = cat
				c.DefaultAgent = d.sessionAgent
			})
			refused := func(what string, req session.CreateRequest, agent string) {
				t.Helper()
				req.Cwd = t.TempDir()
				rec, err := m.Create(ctx, req)
				var ae *provider.AgentError
				if !errors.As(err, &ae) || !errors.Is(err, provider.ErrAgentNotInstalled) || !reflect.DeepEqual(ae.Text, notFound(agent)) {
					t.Fatalf("%s: %v, want %s not installed", what, err, agent)
				}
				if rec.ID() != "" || len(m.Sessions()) != 0 {
					t.Fatalf("%s: saved %q, %d sessions", what, rec.ID(), len(m.Sessions()))
				}
			}

			// The settings' rule ends in Claude Code, installed or not.
			d.session = "claude_code"
			refused("the default agent is Claude Code", session.CreateRequest{}, "claude")
			// The agent the user saved, when it is the one that cannot run.
			d.session = "codex"
			refused("the default agent is Codex", session.CreateRequest{}, "codex")
			// An agent the catalogue no longer has, and no settings at all.
			d.session = "missing-acp"
			refused("the default agent is gone", session.CreateRequest{}, "claude")
			d.session = ""
			refused("no default agent", session.CreateRequest{}, "claude")
			refused("Koe", session.CreateRequest{Orchestrator: true}, "claude")

			if first == koewire.AgentProviderAcp {
				// An ACP agent that is installed still runs, named or as
				// the default.
				rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Agent: "gemini"})
				if err != nil || rec.Session.Agent == nil || *rec.Session.Agent != "gemini" {
					t.Fatalf("gemini named: %+v, %v", rec.Session, err)
				}
				d.session = "gemini"
				rec, err = m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
				if err != nil || rec.Session.Agent == nil || *rec.Session.Agent != "gemini" {
					t.Fatalf("gemini as the default: %+v, %v", rec.Session, err)
				}
				return
			}
			// Claude Code's CLI is now one the engine runs: the first
			// provider starts, also for a default agent that cannot run.
			cat[0].Available = true
			for _, saved := range []string{"", "codex"} {
				d.session = saved
				rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
				if err != nil || rec.Session.Provider == nil || *rec.Session.Provider != koewire.AgentProviderClaudeCode {
					t.Fatalf("default agent %q with Claude Code's CLI: %+v, %v", saved, rec.Session, err)
				}
			}
		})
	}
}

// waitStopped waits until the session's agent is no longer running.
func waitStopped(t *testing.T, m *session.Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !slices.Contains(m.Running(), id) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session %s still running", id)
}

func TestSessionKeepsAutomaticDefaults(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cat := fourAgents()[:2]
	cat[0].Available, cat[1].Unattended = false, true
	settings, err := agentsettings.Open(dir, cat, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := newLaunchEngine(t, cat, func(c *session.Config) {
		c.DefaultAgent = settings.SessionAgent
		c.RememberSession = settings.RememberSession
	})
	rec, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.opened(t, koewire.AgentProviderCodex, rec.ID())
	installed := fourAgents()[:2]
	installed[0].Unattended, installed[1].Unattended = true, true
	reopened, err := agentsettings.Open(dir, installed, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Settings(ctx); got.SessionAgent != "codex" || got.PlanAgent != "codex" {
		t.Fatalf("defaults after installing Claude Code: %+v", got)
	}
}
