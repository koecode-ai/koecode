// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// SetPermissionMode refuses, with nothing changed, a mode the session's
// agent does not offer and any change of Koe's (invalid_params in KoeWire),
// whether the session runs or not.
func TestSetPermissionModeNotOffered(t *testing.T) {
	ctx := context.Background()
	agents := fourAgents()
	agents[1].PermissionModes = []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan}
	e := newLaunchEngine(t, agents)
	rec, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Agent: "codex", PermissionMode: koewire.PermissionModePlan})
	if err != nil {
		t.Fatal(err)
	}
	changed, err := e.m.SetPermissionMode(ctx, rec.ID(), koewire.PermissionModeAcceptEdits, false)
	if me, ok := errors.AsType[*session.ModeError](err); !ok || changed || me.Kind != session.ModeNotOffered || me.Detail.Code != "session_mode_not_offered" {
		t.Errorf("a mode Codex does not offer: %v %v", changed, err)
	}
	if mode, _ := e.m.PermissionMode(rec.ID()); mode != koewire.PermissionModePlan {
		t.Errorf("mode after the refusal %q", mode)
	}

	// Koe's session (an orchestrator: IsKoe), as the engine keeps it.
	koe, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Agent: "codex", PermissionMode: session.KoePermissionMode})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.UpdateSaved(koe.ID(), func(r *session.Record) bool { r.Session.IsOrchestrator = true; return true }); err != nil {
		t.Fatal(err)
	}
	changed, err = e.m.SetPermissionMode(ctx, koe.ID(), koewire.PermissionModePlan, false)
	if me, ok := errors.AsType[*session.ModeError](err); !ok || changed || me.Kind != session.ModeNotOffered || me.Detail.Code != "session_mode_koe" {
		t.Errorf("Koe: %v %v", changed, err)
	}
	if _, err := e.m.SetPermissionMode(ctx, "00000000-0000-4000-8000-000000000000", koewire.PermissionModePlan, false); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("unknown session: %v", err)
	}
}

type partialSwitch struct{ *stubSession }

func (*partialSwitch) SetPermissionMode(context.Context, koewire.PermissionMode) error {
	return &provider.PartialModeChange{Effective: koewire.PermissionModeDefault}
}

func TestPartialSwitchPublishesEffectiveMode(t *testing.T) {
	p := newStubProvider()
	p.kind = koewire.AgentProviderCodex
	p.modes = []koewire.PermissionMode{"default", "plan", "bypassPermissions"}
	p.wrap = func(s *stubSession) provider.Session { return &partialSwitch{s} }
	m := newStubManager(t, p, nil)
	rec, err := m.Create(t.Context(), session.CreateRequest{Cwd: t.TempDir(), PermissionMode: koewire.PermissionModeBypassPermissions, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if err := m.Resume(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	p.session(id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitGate(t, m, id, "started", canTake)
	changed, err := m.SetPermissionMode(t.Context(), id, koewire.PermissionModePlan, true)
	if !changed || !errors.Is(err, provider.ErrModeUnavailable) {
		t.Fatalf("switch %v, %v", changed, err)
	}
	saved, _ := m.Store().Session(id)
	shown, _ := m.Session(id)
	if saved.PendingContinuation || saved.PermissionMode != "default" || shown.PermissionMode == nil || *shown.PermissionMode != "default" {
		t.Fatal("intermediate manual mode not published and saved")
	}
}
