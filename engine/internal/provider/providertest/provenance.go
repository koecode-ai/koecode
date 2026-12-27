// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"sync"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
)

// Provenance is the engine's own provenance host (provenance.Host over a
// Registry) for a provider test, which records the origins of the prompts
// it accepted, in order: what the session layer takes as each turn's
// opening (Accepted).
type Provenance struct {
	Host     *provenance.Host
	Registry *provenance.Registry

	mu       sync.Mutex
	accepted []provenance.Origin
}

// NewProvenance is an empty provenance host.
func NewProvenance() *Provenance {
	p := &Provenance{Registry: provenance.New(0)}
	p.Host = &provenance.Host{Registry: p.Registry, Accepted: func(_, _ string, e provenance.Entry, ok bool) {
		if !ok {
			e.Origin = provenance.Origin{}
		}
		p.mu.Lock()
		p.accepted = append(p.accepted, e.Origin)
		p.mu.Unlock()
	}}
	return p
}

// Accepted is the origin of every prompt the host accepted, in order;
// Kind "" for one it had no record of.
func (p *Provenance) Accepted() []provenance.Origin {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provenance.Origin(nil), p.accepted...)
}

// Record records text for the session as the session layer does before
// sending it, and is the prompt the engine then gives the provider.
func (p *Provenance) Record(sessionID, text string, o provenance.Origin, messageID string) provider.Prompt {
	e := p.Registry.Record(sessionID, text, provenance.Entry{Origin: o, MessageID: messageID})
	return provider.Prompt{Text: text, MessageID: messageID, ID: e.ID}
}

// The message ids of SameText's prompts.
const (
	SameTextDevice = "mA"
	SameTextPlan   = "mB"
)

// SameText records two prompts with the same text for the session, in
// this order: a device's (message id SameTextDevice), then a plan's
// notice (SameTextPlan), which gets provenance.DigestNote. A test sends
// them in the reverse order and checks each one took its own record
// (CheckSameText).
func (p *Provenance) SameText(sessionID, text string) (device, plan provider.Prompt) {
	device = p.Record(sessionID, text, provenance.Device("ipad", "iPad"), SameTextDevice)
	plan = p.Record(sessionID, text, provenance.Plan("plan"), SameTextPlan)
	return device, plan
}

// CheckFirstSent checks the state once SameText's plan prompt was sent
// and reported (first, its EvPromptSubmitted): it carries the plan's
// message id, and only the device's record is left.
func (p *Provenance) CheckFirstSent(t testing.TB, sessionID string, first provider.Event) {
	t.Helper()
	if first.MessageID != SameTextPlan {
		t.Fatalf("the first prompt sent reports message id %q, want the plan's %q", first.MessageID, SameTextPlan)
	}
	if n := p.Registry.Len(sessionID); n != 1 {
		t.Fatalf("%d records left after the first send, want the device's only", n)
	}
}

// CheckSameText checks the state once both of SameText's prompts were
// sent, the plan's first, and reported (second, the device's
// EvPromptSubmitted): the second carries the device's message id, no
// record is left, and the turns opened as the plan's, then the device's.
func (p *Provenance) CheckSameText(t testing.TB, sessionID string, second provider.Event) {
	t.Helper()
	if second.MessageID != SameTextDevice {
		t.Fatalf("the second prompt sent reports message id %q, want the device's %q", second.MessageID, SameTextDevice)
	}
	if n := p.Registry.Len(sessionID); n != 0 {
		t.Fatalf("%d records left after both sends", n)
	}
	got := p.Accepted()
	if len(got) != 2 || got[0].Kind != provenance.KindPlan || got[1].Kind != provenance.KindDevice {
		t.Fatalf("turn openings %+v, want the plan's then the device's", got)
	}
}
