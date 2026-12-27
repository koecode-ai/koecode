// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// submitted is the one EvPromptSubmitted of evs.
func submitted(t *testing.T, evs []provider.Event) provider.Event {
	t.Helper()
	prompts := ofKind(evs, provider.EvPromptSubmitted)
	if len(prompts) != 1 {
		t.Fatalf("%d prompts reported: %v", len(prompts), kinds(evs))
	}
	return prompts[0]
}

// injected is the developer messages the fake got (thread/inject_items),
// in order.
func (r *rig) injected() []string {
	r.T.Helper()
	var out []string
	for i := range script.Requests(r.T, r.log, "thread/inject_items") {
		b, _ := json.Marshal(r.params("thread/inject_items", i)["items"])
		out = append(out, string(b))
	}
	return out
}

// Two prompts with the same text, a device's and then a plan's notice,
// sent in the reverse order: each one takes its own record by its id. The
// plan's goes first with its message id and the note, the device's after
// with its own and none, and the turns open as the plan's, then the
// device's.
func TestSameTextPromptsKeepTheirOrigin(t *testing.T) {
	r := newRig(t, "")
	prov := providertest.NewProvenance()
	r.host = prov.Host
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	device, plan := prov.SameText("s1", "yes")

	if err := s.SendPrompt(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	prov.CheckFirstSent(t, "s1", submitted(t, until(t, s, provider.EvProcessingFinished)))
	if inj := r.injected(); len(inj) != 1 || !strings.Contains(inj[0], jsonText(provenance.DigestNote)) {
		t.Fatalf("injected %v, want the plan's note", inj)
	}

	if err := s.SendPrompt(context.Background(), device); err != nil {
		t.Fatal(err)
	}
	prov.CheckSameText(t, "s1", submitted(t, until(t, s, provider.EvProcessingFinished)))
	if inj := r.injected(); len(inj) != 1 {
		t.Fatalf("the device's prompt got a note: %v", inj)
	}
}

// jsonText is text as JSON writes it inside a string.
func jsonText(text string) string {
	b, _ := json.Marshal(text)
	return strings.Trim(string(b), `"`)
}

// A prompt steered into the turn in progress takes its record by its id
// too, and leaves the same-text record of another origin in place.
func TestSteeredPromptTakesItsOwnRecord(t *testing.T) {
	r := newRig(t, "steer_interrupt")
	prov := providertest.NewProvenance()
	r.host = prov.Host
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), prov.Record("s1", "count", provenance.Device("ipad", "iPad"), "m-1")); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPromptSubmitted)
	testutil.Eventually(t, "the turn in progress", 5*time.Second, func() bool {
		_, active := s.mapper.activeTurn()
		return active != ""
	})
	device := prov.Record("s1", "also KOE", provenance.Device("ipad", "iPad"), "m-device")
	steered := prov.Record("s1", "also KOE", provenance.Session("s2", "API"), "m-session")
	if err := s.SendPrompt(context.Background(), steered); err != nil {
		t.Fatal(err)
	}
	if len(script.Requests(t, r.log, "turn/steer")) != 1 {
		t.Fatal("the prompt was not steered")
	}
	got := prov.Accepted()
	if len(got) != 2 || got[1].Kind != provenance.KindSession {
		t.Fatalf("accepted %+v, want the steered session message's", got)
	}
	if e, ok := prov.Registry.Take("s1", device.ID); !ok || e.MessageID != "m-device" || prov.Registry.Len("s1") != 0 {
		t.Fatalf("the device's record: %+v %v, %d left", e, ok, prov.Registry.Len("s1"))
	}
	_ = s.Cancel(context.Background())
	until(t, s, provider.EvTurnInterrupted)
}

// The initial prompt of a new thread takes the record the engine made for
// it (SessionConfig.InitialPromptID), not an older same-text record of
// another origin.
func TestInitialPromptTakesItsOwnRecord(t *testing.T) {
	r := newRig(t, "")
	prov := providertest.NewProvenance()
	r.host = prov.Host
	older := prov.Record("s1", "first", provenance.Session("s2", "API"), "m-older")
	initial := prov.Record("s1", "first", provenance.Device("ipad", "iPad"), "")
	s := r.mustOpen("s1", provider.SessionConfig{InitialPrompt: "first", InitialPromptID: initial.ID})
	until(t, s, provider.EvProcessingFinished)
	if got := prov.Accepted(); len(got) != 1 || got[0].Kind != provenance.KindDevice {
		t.Fatalf("accepted %+v, want the initial prompt's origin", got)
	}
	if e, ok := prov.Registry.Take("s1", older.ID); !ok || prov.Registry.Len("s1") != 0 {
		t.Fatalf("the older record: %+v %v", e, ok)
	}
	if inj := r.injected(); len(inj) != 0 {
		t.Fatalf("the device's initial prompt got a note: %v", inj)
	}
}
