// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// noAgentProvider is a provider whose sessions never open.
type noAgentProvider struct{}

func (noAgentProvider) Kind() koewire.AgentProvider                { return koewire.AgentProviderClaudeCode }
func (noAgentProvider) Capabilities() []koewire.ProviderCapability { return nil }
func (noAgentProvider) Close() error                               { return nil }
func (noAgentProvider) Open(context.Context, provider.SessionConfig, provider.Host) (provider.Session, error) {
	return nil, errors.New("no agent")
}

// --resume and --permission-mode change only their fields of the saved
// session: what another process changed in the registry is kept.
func TestRunResumeKeepsOtherChanges(t *testing.T) {
	m, err := session.NewManager(session.Config{StateDir: t.TempDir(), Providers: []provider.Provider{noAgentProvider{}}, Grace: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	ctx := context.Background()
	cwd := t.TempDir()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: cwd, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(m.Store().Path())
	other, _, err := session.OpenStore(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.UpdateSession(rec.ID(), func(r *session.Record) bool { r.Session.Name = "renamed"; return true }); err != nil {
		t.Fatal(err)
	}
	id, err := startRunSession(ctx, m, runOptions{resume: rec.ID(), permissionMode: string(koewire.PermissionModePlan)}, cwd)
	if id != rec.ID() || err == nil {
		t.Fatalf("startRunSession = %q, %v; want %q and the agent's error", id, err, rec.ID())
	}
	reread, _, err := session.OpenStore(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := reread.Session(id); got.Session.Name != "renamed" || got.PermissionMode != koewire.PermissionModePlan {
		t.Fatalf("saved name %q, mode %q", got.Session.Name, got.PermissionMode)
	}
}
