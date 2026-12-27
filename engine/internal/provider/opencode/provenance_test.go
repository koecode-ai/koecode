// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// systems is the text of every synthetic message (a prompt's context) the
// fake server got, in order.
func (r *rig) systems(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, req := range script.ReadLog(t, r.log) {
		if strings.HasSuffix(req.Path, "/synthetic") {
			var body promptBody
			if err := json.Unmarshal(req.Body, &body); err != nil {
				t.Fatal(err)
			}
			out = append(out, body.Text)
		}
	}
	return out
}

// nextSubmitted reads the session's events up to its next
// EvPromptSubmitted and then to the turn's end.
func nextSubmitted(t *testing.T, s *session) provider.Event {
	t.Helper()
	var got provider.Event
	for {
		ev := providertest.NextEvent(t, s)
		if ev.Kind == provider.EvPromptSubmitted {
			got = ev
		}
		if ev.Kind == provider.EvProcessingFinished && got.Kind != 0 {
			return got
		}
	}
}

// Two prompts with the same text, a device's and then a plan's notice,
// sent in the reverse order: each one takes its own record by its id. The
// plan's goes first with its message id and the note as its context, the
// device's after with its own and none, and the turns open as the
// plan's, then the device's.
func TestSameTextPromptsKeepTheirOrigin(t *testing.T) {
	r := newRig(t, script.EnvEchoPrompts+"=1")
	prov := providertest.NewProvenance()
	r.host = prov.Host
	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	providertest.NextEvent(t, s)
	device, plan := prov.SameText("S1", "yes")
	ctx := testutil.Context(t, 10*time.Second)

	if err := s.SendPrompt(ctx, plan); err != nil {
		t.Fatal(err)
	}
	prov.CheckFirstSent(t, "S1", nextSubmitted(t, s))
	if sys := r.systems(t); len(sys) != 1 || !strings.Contains(sys[0], provenance.DigestNote) {
		t.Fatalf("system %q, want the plan's note", sys)
	}

	if err := s.SendPrompt(ctx, device); err != nil {
		t.Fatal(err)
	}
	prov.CheckSameText(t, "S1", nextSubmitted(t, s))
	if sys := r.systems(t); len(sys) != 1 {
		t.Fatalf("system %q, want none for the device's prompt", sys)
	}
}

// The prompt the engine sends is named by its turn's events
// (providertest.CheckPromptNamed): the engine counts it delivered only
// then.
func TestSentPromptIsNamed(t *testing.T) {
	r := newRig(t, script.EnvEchoPrompts+"=1")
	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(testutil.Context(t, 10*time.Second), provider.Prompt{Text: "hello", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	var evs []provider.Event
	for len(evs) == 0 || evs[len(evs)-1].Kind != provider.EvProcessingFinished {
		evs = append(evs, providertest.NextEvent(t, s))
	}
	providertest.CheckPromptNamed(t, evs, "m-1")
}
