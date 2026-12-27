// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
)

// A rename made while start is opening the provider is not overwritten by
// the record start read before: start writes only its own fields.
func TestStartKeepsAChangeMadeWhileOpening(t *testing.T) {
	p := newStubProvider()
	p.openGate = make(chan struct{})
	m := newStubManager(t, p, nil)
	ctx := context.Background()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	resumed := make(chan error, 1)
	go func() { resumed <- m.Resume(ctx, id) }()
	<-p.opened
	if err := m.RenameSession(id, "renamed"); err != nil {
		t.Fatal(err)
	}
	close(p.openGate)
	within(t, 5*time.Second, "start", func() {
		if err := <-resumed; err != nil {
			t.Fatal(err)
		}
	})
	got, _ := m.Store().Session(id)
	if got.Session.Name != "renamed" || got.AgentSessionID != "agent-"+id || !got.Open {
		t.Fatalf("saved name %q, agent %q, open %v", got.Session.Name, got.AgentSessionID, got.Open)
	}
}

// Saving the agent's session id keeps what another process changed in the
// registry meanwhile: it applies to the record on disk, not to the copy in
// memory.
func TestAgentIDSaveKeepsOtherChanges(t *testing.T) {
	p := newStubProvider()
	m := newStubManager(t, p, nil)
	ctx := context.Background()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	other, _, err := session.OpenStore(filepath.Dir(m.Store().Path()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.UpdateSession(id, func(r *session.Record) bool { r.Session.Name = "renamed"; return true }); err != nil {
		t.Fatal(err)
	}
	p.session(id).emit(provider.Event{Kind: provider.EvContinuedIn, AgentSessionID: "next-agent"})
	deadline := time.Now().Add(5 * time.Second)
	for {
		if r, _ := m.Store().Session(id); r.AgentSessionID == "next-agent" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent session id not saved")
		}
		time.Sleep(10 * time.Millisecond)
	}
	reread, _, err := session.OpenStore(filepath.Dir(m.Store().Path()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := reread.Session(id); got.Session.Name != "renamed" || got.AgentSessionID != "next-agent" {
		t.Fatalf("saved name %q, agent %q", got.Session.Name, got.AgentSessionID)
	}
}
