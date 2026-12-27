// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestSessionMCPServers: a session gets the MCP servers resolved for its
// project and its folder at each launch, whatever its agent; Koe gets
// none.
func TestSessionMCPServers(t *testing.T) {
	p := &reloadingProvider{stubProvider: newStubProvider(), reloads: map[string]int{}, cfgs: map[string]provider.SessionConfig{}}
	changed := false
	m := newStubManager(t, nil, func(c *session.Config) {
		c.Providers = []provider.Provider{p}
		c.MCPServers = func(projectID, folder string) []provider.SessionMCPServer {
			cmd := projectID + "|" + folder
			if changed && projectID != "" {
				cmd += "new"
			}
			return []provider.SessionMCPServer{{Name: "for", Origin: "user", Transport: "stdio", Enabled: true, Command: cmd}}
		}
	})
	ctx := context.Background()
	proj, err := m.CreateProject(koewire.Project{Name: "Uno", Color: "blue", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	start := func(projectID, cwd string, orchestrator bool) string {
		t.Helper()
		rec, err := m.Create(ctx, session.CreateRequest{Cwd: cwd, ProjectID: projectID, NoStart: true})
		if err != nil {
			t.Fatal(err)
		}
		if orchestrator {
			if _, err := m.Store().UpdateSession(rec.ID(), func(r *session.Record) bool {
				r.Session.IsOrchestrator = true
				return true
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.Resume(ctx, rec.ID()); err != nil {
			t.Fatal(err)
		}
		p.session(rec.ID()).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
		waitState(t, m, rec.ID(), session.StateReady)
		return rec.ID()
	}
	dirA, dirLoose := t.TempDir(), t.TempDir()
	a := start(proj.ID, dirA, false)
	koe := start(proj.ID, t.TempDir(), true)
	loose := start("", dirLoose, false)

	if len(m.PendingMCPSessions()) != 0 {
		t.Fatal("pending before edit")
	}
	changed = true
	if got := m.PendingMCPSessions(); !slices.Equal(got, []string{a}) {
		t.Fatal(got)
	}
	changed = false
	if len(m.PendingMCPSessions()) != 0 {
		t.Fatal("pending after undo")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, want := range map[string]string{a: proj.ID + "|" + dirA, loose: "|" + dirLoose} {
		got := p.cfgs[id].MCPServers
		if len(got) != 1 || got[0].Command != want {
			t.Errorf("session %s: servers %+v, want the ones of %q", id, got, want)
		}
	}
	if got := p.cfgs[koe].MCPServers; len(got) != 0 {
		t.Errorf("Koe got %+v", got)
	}
}
