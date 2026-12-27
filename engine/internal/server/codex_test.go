// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// The Codex sessions of the engine as KoeWire clients see them, with the real
// Codex provider over fakecodex.

// cxCapabilities are a Codex session's, its agent terminal and its switch
// of mode while open included.
var cxCapabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging,
	koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAskUserQuestion,
	koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityPermissionModeSwitch}

// TestCodexSession: without the provider session.create {provider:
// codex} is unavailable, as for a provider that does not exist. With it, a
// Codex session has provider codex, messages with other sessions handed to
// it as new turns, and resume (no pty_terminal, hooks, tool_deny nor background_turns), its thread opens on the folder's real
// path.
func TestCodexSession(t *testing.T) {
	t.Run("without", func(t *testing.T) {
		f := newDispatchFixture(t, script.Script{})
		c, _ := f.koewireWelcome(t)
		proj := koewireCreateProject(t, c, f.cwd)
		cx := koewire.AgentProviderCodex
		res := c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &cx})
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
			t.Errorf("session.create codex without it: %+v", res)
		}
	})

	t.Run("with", func(t *testing.T) {
		cx, log := fakeprovider.New(t, "")
		f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
			cfg.Providers = append(cfg.Providers, cx)
		})
		c, _ := f.koewireWelcome(t)
		proj := koewireCreateProject(t, c, f.cwd)
		kind := koewire.AgentProviderCodex
		created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &kind}))
		if err != nil {
			t.Fatal(err)
		}
		s := created.Session
		if s.Provider == nil || *s.Provider != kind || !slices.Equal(s.ProviderCapabilities, cxCapabilities) {
			t.Errorf("session %+v: provider %v, capabilities %v", s, s.Provider, s.ProviderCapabilities)
		}
		for _, missing := range []koewire.ProviderCapability{koewire.ProviderCapabilityPTYTerminal,
			koewire.ProviderCapabilityHooks, koewire.ProviderCapabilityToolDeny, koewire.ProviderCapabilityBackgroundTurns} {
			if slices.Contains(s.ProviderCapabilities, missing) {
				t.Errorf("a Codex session claims %s", missing)
			}
		}

		// It runs on its thread, opened on the folder's real path.
		var running koewire.Session
		testutil.Eventually(t, "the Codex session running", 15*time.Second, func() bool {
			x, ok := f.m.Session(s.ID)
			running = x
			return ok && x.Status == koewire.SessionStatusRunning && x.AgentSessionID != nil
		})
		if !slices.Equal(running.ProviderCapabilities, cxCapabilities) {
			t.Errorf("running session's capabilities %v", running.ProviderCapabilities)
		}
		starts := cxscript.Requests(t, log, "thread/start")
		if len(starts) != 1 {
			t.Fatalf("thread/start sent %d times", len(starts))
		}
		var params struct {
			Cwd string `json:"cwd"`
		}
		if err := json.Unmarshal(starts[0].Params, &params); err != nil || params.Cwd != session.RealPath(f.cwd) {
			t.Errorf("thread/start cwd %q (%v), want the real path %q", params.Cwd, err, session.RealPath(f.cwd))
		}
	})
}
