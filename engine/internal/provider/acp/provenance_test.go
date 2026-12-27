// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

// submitted is the one EvPromptSubmitted of evs.
func submitted(t *testing.T, evs []provider.Event) provider.Event {
	t.Helper()
	sub := of(evs, provider.EvPromptSubmitted)
	if len(sub) != 1 {
		t.Fatalf("%d prompts reported: %+v", len(sub), evs)
	}
	return sub[0]
}

// Two prompts with the same text, a device's and then a plan's notice,
// sent in the reverse order: each one takes its own record by its id. The
// plan's goes first with its message id and the note in the envelope, the
// device's after with its own and no envelope, and the turns open as the
// plan's, then the device's.
func TestSameTextPromptsKeepTheirOrigin(t *testing.T) {
	r := newRig(t, script.Script{})
	prov := providertest.NewProvenance()
	r.host = prov.Host
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	device, plan := prov.SameText("s1", "yes")

	if err := s.SendPrompt(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	prov.CheckFirstSent(t, "s1", submitted(t, until(t, s, provider.EvProcessingFinished)))
	if b := r.prompts(0); len(b) != 2 || b[0] != "yes" || !strings.Contains(b[1], provenance.DigestNote) {
		t.Fatalf("blocks %q, want the plan's note in the envelope", b)
	}

	if err := s.SendPrompt(context.Background(), device); err != nil {
		t.Fatal(err)
	}
	prov.CheckSameText(t, "s1", submitted(t, until(t, s, provider.EvProcessingFinished)))
	if b := r.prompts(1); len(b) != 1 || b[0] != "yes" {
		t.Fatalf("blocks %q, want the device's text alone", b)
	}
}

// A slash command sent to the agent as a prompt takes its record by its
// id: the turn opens with its origin, it carries its message id, and its
// record does not stay behind for a later same-text prompt; the
// same-text record of another origin stays.
func TestSlashCommandTakesItsOwnRecord(t *testing.T) {
	r := newRig(t, script.Script{})
	prov := providertest.NewProvenance()
	r.host = prov.Host
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	other := prov.Record("s1", "/review", provenance.Device("ipad", "iPad"), "m-device")
	cmd := prov.Record("s1", "/review", provenance.Session("s2", "API"), "m-session")
	if err := s.SendPrompt(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	if ev := submitted(t, until(t, s, provider.EvProcessingFinished)); ev.MessageID != "m-session" {
		t.Fatalf("the command reports %q", ev.MessageID)
	}
	if got := prov.Accepted(); len(got) != 1 || got[0].Kind != provenance.KindSession {
		t.Fatalf("accepted %+v, want the command's origin", got)
	}
	// The command gets no context of its own (the first prompt's envelope
	// carries the system prompt only).
	if b := r.prompts(0); b[0] != "/review" || strings.Contains(strings.Join(b, "\n"), "Note from KoeCode") {
		t.Fatalf("blocks %q, want the command with no note", b)
	}
	if e, ok := prov.Registry.Take("s1", other.ID); !ok || prov.Registry.Len("s1") != 0 {
		t.Fatalf("the device's record: %+v %v", e, ok)
	}
}

// The initial prompt of a new conversation takes the record the engine
// made for it (SessionConfig.InitialPromptID), not an older same-text
// record of another origin.
func TestInitialPromptTakesItsOwnRecord(t *testing.T) {
	r := newRig(t, script.Script{})
	prov := providertest.NewProvenance()
	r.host = prov.Host
	older := prov.Record("s1", "first", provenance.Session("s2", "API"), "m-older")
	initial := prov.Record("s1", "first", provenance.Device("ipad", "iPad"), "")
	s := r.mustOpen(provider.SessionConfig{InitialPrompt: "first", InitialPromptID: initial.ID})
	until(t, s, provider.EvProcessingFinished)
	if got := prov.Accepted(); len(got) != 1 || got[0].Kind != provenance.KindDevice {
		t.Fatalf("accepted %+v, want the initial prompt's origin", got)
	}
	if e, ok := prov.Registry.Take("s1", older.ID); !ok || prov.Registry.Len("s1") != 0 {
		t.Fatalf("the older record: %+v %v", e, ok)
	}
}
