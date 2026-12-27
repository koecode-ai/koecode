// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"sync/atomic"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Co-authorship off: every session of the four kinds, Koe too, opens with
// the «no AI attribution» rule, read at each launch and resume; on, none
// does.
func TestDisableCommitAttributionEveryKind(t *testing.T) {
	ctx := context.Background()
	var off atomic.Bool
	e := newLaunchEngine(t, fourAgents(), func(c *session.Config) { c.DisableCommitAttribution = off.Load })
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
		t.Run(c.agent, func(t *testing.T) {
			off.Store(false)
			rec, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Agent: c.agent})
			if err != nil {
				t.Fatal(err)
			}
			if e.opened(t, c.kind, rec.ID()).DisableCommitAttribution {
				t.Fatal("co-authorship on, yet the session has the no-attribution rule")
			}
			off.Store(true)
			if err := e.m.Close(ctx, rec.ID()); err != nil {
				t.Fatal(err)
			}
			waitStopped(t, e.m, rec.ID())
			if err := e.m.Resume(ctx, rec.ID()); err != nil {
				t.Fatal(err)
			}
			if !e.opened(t, c.kind, rec.ID()).DisableCommitAttribution {
				t.Fatal("co-authorship off, yet the resumed session lacks the no-attribution rule")
			}
			again, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Agent: c.agent})
			if err != nil {
				t.Fatal(err)
			}
			if !e.opened(t, c.kind, again.ID()).DisableCommitAttribution {
				t.Fatal("co-authorship off, yet a new session lacks the no-attribution rule")
			}
		})
	}
	off.Store(true)
	koe, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Orchestrator: true, Provider: koewire.AgentProviderClaudeCode})
	if err != nil {
		t.Fatal(err)
	}
	if !e.opened(t, koewire.AgentProviderClaudeCode, koe.ID()).DisableCommitAttribution {
		t.Fatal("co-authorship off, yet Koe lacks the no-attribution rule")
	}
}
