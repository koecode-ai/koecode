// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
)

// sentPrompts is every prompt the session's provider was given.
func (s *stubSession) sentPrompts() []provider.Prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]provider.Prompt(nil), s.sent...)
}

// Every prompt the engine records and sends carries the id of its own
// record (provider.Prompt.ID), with or without a client message id, so a
// provider with a protocol finds it by that id and not by its text.
func TestSentPromptsCarryTheirRecordID(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	ctx := context.Background()
	device := provenance.Device("ipad", "iPad")
	plan := provenance.Plan("p")
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "yes", Origin: device}); err != nil {
		t.Fatal(err)
	}
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "yes", Origin: plan}); err != nil {
		t.Fatal(err)
	}
	sent := f.p.session(f.id).sentPrompts()
	if len(sent) != 2 || sent[0].ID == "" || sent[1].ID == "" || sent[0].ID == sent[1].ID {
		t.Fatalf("sent %+v", sent)
	}
	reg := f.m.Provenance()
	if e, ok := reg.Take(f.id, sent[1].ID); !ok || e.Origin != plan {
		t.Fatalf("the plan's record: %+v %v", e, ok)
	}
	if e, ok := reg.Take(f.id, sent[0].ID); !ok || e.Origin != device {
		t.Fatalf("the device's record: %+v %v", e, ok)
	}
}

// A prompt whose send fails drops its own record (by its id), and no
// other: a same-text record of another origin stays.
func TestFailedSendDropsOnlyItsRecord(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	reg := f.m.Provenance()
	other := reg.Record(f.id, "yes", provenance.Entry{Origin: provenance.Device("ipad", "iPad"), MessageID: "mA"})
	ss := f.p.session(f.id)
	ss.mu.Lock()
	ss.sendErr = errors.New("the agent's server is gone")
	ss.mu.Unlock()
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "yes", Origin: provenance.Plan("p")}); err == nil {
		t.Fatal("SendPrompt did not fail")
	}
	if n := reg.Len(f.id); n != 1 {
		t.Fatalf("%d records left, want the device's only", n)
	}
	if e, ok := reg.Take(f.id, other.ID); !ok || e.MessageID != "mA" {
		t.Fatalf("the device's record: %+v %v", e, ok)
	}
}

// A new session's initial prompt is recorded with its origin, and the
// provider gets the record's id with it (SessionConfig.InitialPromptID).
func TestInitialPromptCarriesItsRecordID(t *testing.T) {
	p := newStubProvider()
	m := newStubManager(t, p, nil)
	origin := provenance.Session("s2", "API")
	rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), InitialPrompt: "first", Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	ss := p.session(rec.ID())
	if ss == nil || ss.cfg.InitialPrompt != "first" || ss.cfg.InitialPromptID == "" {
		t.Fatalf("session config %+v", ss)
	}
	if e, ok := m.Provenance().Take(rec.ID(), ss.cfg.InitialPromptID); !ok || e.Origin != origin {
		t.Fatalf("the initial prompt's record: %+v %v", e, ok)
	}
}
