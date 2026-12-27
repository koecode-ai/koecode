// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

func TestAnnouncedModels(t *testing.T) {
	r := newRig(t, script.Script{ConfigOptions: json.RawMessage(`[{"id":"model","category":"model","type":"select","options":[{"value":"auto","name":"Auto"},{"group":"More","options":[{"value":"x","name":"Example"}]}]}]`)})
	var got []provider.AgentModel
	r.p.opts.ReportedModels = func(id string, ms []provider.AgentModel) {
		if id != "fake" {
			t.Fatal(id)
		}
		got = ms
	}
	r.mustOpen(provider.SessionConfig{})
	if !slices.Equal(got, []provider.AgentModel{{ID: "auto", Name: "Auto"}, {ID: "x", Name: "Example"}}) {
		t.Fatal(got)
	}
	changes := 0
	c, err := NewCatalog(CatalogOptions{OnChange: func() { changes++ }})
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		protocol.NewSessionResponse
		modelAnnouncement
	}
	if err = json.Unmarshal([]byte(`{"sessionId":"a","models":{"availableModels":[{"modelId":"x","name":"Example"},{"modelId":"x"}]}}`), &res); err != nil {
		t.Fatal(err)
	}
	s := &session{p: New(Options{ReportedModels: c.ReportModels}), agent: Agent{ID: "copilot"}}
	for range 2 {
		s.reportModels(nil, res.Models)
	}
	c.ReportModels("copilot", []provider.AgentModel{})
	if changes != 1 || !slices.Equal(c.info(*c.find("copilot"), "copilot").Models, got[1:]) {
		t.Fatal(changes, c.models)
	}
}
