// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// asOpenCode is a provider that says it is OpenCode (the fake Claude
// underneath runs the session) and records the model each session is
// opened with.
type asOpenCode struct {
	provider.Provider
	mu     sync.Mutex
	models []string
}

func (p *asOpenCode) Kind() koewire.AgentProvider { return koewire.AgentProviderOpencode }

// RealPaths: as OpenCode's (provider.RealPaths).
func (p *asOpenCode) RealPaths() bool { return true }

func (p *asOpenCode) Capabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{koewire.ProviderCapabilityAskUserQuestion, koewire.ProviderCapabilityResume}
}

func (p *asOpenCode) Open(ctx context.Context, cfg provider.SessionConfig, h provider.Host) (provider.Session, error) {
	p.mu.Lock()
	p.models = append(p.models, cfg.Model)
	p.mu.Unlock()
	return p.Provider.Open(ctx, cfg, h)
}

// koewireWelcome dials a KoeWire client and returns it with its welcome.
func (f *dispatchFixture) koewireWelcome(t *testing.T) (*testclient.KoeWire, *koewire.Welcome) {
	t.Helper()
	c, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	w, _ := testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	return c, w
}

// session.create {provider: opencode, model} reaches that
// provider with the model, and without it is unavailable.
func TestOpenCodeCreate(t *testing.T) {
	t.Run("without", func(t *testing.T) {
		f := newDispatchFixture(t, script.Script{})
		c, _ := f.koewireWelcome(t)
		proj := koewireCreateProject(t, c, f.cwd)
		oc := koewire.AgentProviderOpencode
		res := c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &oc})
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
			t.Errorf("session.create opencode without it: %+v", res)
		}
	})

	t.Run("with", func(t *testing.T) {
		var oc *asOpenCode
		f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
			oc = &asOpenCode{Provider: cfg.Providers[0]}
			cfg.Providers = append(cfg.Providers, oc)
		})
		c, _ := f.koewireWelcome(t)
		proj := koewireCreateProject(t, c, f.cwd)
		kind, model := koewire.AgentProviderOpencode, "scripted/model"
		res, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &kind, Model: &model}))
		if err != nil {
			t.Fatal(err)
		}
		s := res.Session
		if s.Provider == nil || *s.Provider != kind || !slices.Contains(s.ProviderCapabilities, koewire.ProviderCapabilityAskUserQuestion) ||
			slices.Contains(s.ProviderCapabilities, koewire.ProviderCapabilityPTYTerminal) {
			t.Errorf("session %+v", s)
		}
		oc.mu.Lock()
		models := slices.Clone(oc.models)
		oc.mu.Unlock()
		if !slices.Equal(models, []string{model}) {
			t.Errorf("provider opened with models %q, want %q", models, model)
		}
		if rec, _ := f.m.Store().Session(s.ID); rec.Model != model {
			t.Errorf("saved model %q", rec.Model)
		}

		// Claude Code stays the default.
		res, err = koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj}))
		if err != nil || res.Session.Provider == nil || *res.Session.Provider != koewire.AgentProviderClaudeCode {
			t.Errorf("default session %+v %v", res.Session, err)
		}
	})
}

// koewireCreateProject creates a project at root and returns its id.
func koewireCreateProject(t *testing.T, c *testclient.KoeWire, root string) string {
	t.Helper()
	res, err := koewire.RPCProjectCreate.ParseResult(c.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: root}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Project.ID
}
