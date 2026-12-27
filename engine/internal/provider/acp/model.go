// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"koecode.ai/engine/internal/provider"

	"koecode.ai/engine/internal/provider/acp/protocol"
)

// modelConfig is the agent's model option: a select configOption of
// category model.
type modelConfig struct {
	id      string
	current string
	values  []string
	models  []provider.AgentModel
}

// offers tells whether the option has value v.
func (m modelConfig) offers(v string) bool {
	for _, x := range m.values {
		if x == v {
			return true
		}
	}
	return false
}

// modelOption is the model option among opts; false when there is none.
func modelOption(opts []protocol.SessionConfigOption) (modelConfig, bool) {
	return selectOption(opts, "model")
}

// effortOption is the agent's effort option: a select configOption of
// category thought_level; false when there is none.
func effortOption(opts []protocol.SessionConfigOption) (modelConfig, bool) {
	return selectOption(opts, "thought_level")
}

// selectOption is the select configOption of that category among opts;
// false when there is none.
func selectOption(opts []protocol.SessionConfigOption, category string) (modelConfig, bool) {
	type value struct {
		Name    string
		Value   string  `json:"value"`
		Options []value `json:"options"`
	}
	for _, o := range opts {
		var raw struct {
			ID           string  `json:"id"`
			Category     string  `json:"category"`
			Type         string  `json:"type"`
			CurrentValue string  `json:"currentValue"`
			Options      []value `json:"options"`
		}
		if json.Unmarshal(o.Raw, &raw) != nil || raw.Category != category || raw.Type != "select" {
			continue
		}
		m := modelConfig{id: raw.ID, current: raw.CurrentValue}
		add := func(v value) {
			if v.Value != "" {
				m.values = append(m.values, v.Value)
				if category == "model" {
					m.models = append(m.models, provider.AgentModel{ID: v.Value, Name: v.Name})
				}
			}
		}
		for _, v := range raw.Options {
			add(v)
			// A group of options.
			for _, g := range v.Options {
				add(g)
			}
		}
		return m, true
	}
	return modelConfig{}, false
}

// Older ACP agents also advertise models outside configOptions.
type modelAnnouncement struct{ Models *modelState }
type modelState struct {
	AvailableModels []struct{ ModelID, Name string }
}

func (s *session) reportModels(options []protocol.SessionConfigOption, state *modelState) {
	report := s.p.opts.ReportedModels
	if report == nil {
		return
	}
	if models := announcedModels(options, state); models != nil {
		report(s.agent.ID, models)
	}
}

func announcedModels(options []protocol.SessionConfigOption, state *modelState) []provider.AgentModel {
	opt, _ := modelOption(options)
	var models []provider.AgentModel
	seen := map[string]bool{}
	add := func(m provider.AgentModel) {
		if m.ID == "" || seen[m.ID] {
			return
		}
		seen[m.ID] = true
		if m.Name == "" {
			m.Name = m.ID
		}
		models = append(models, m)
	}
	for _, m := range opt.models {
		add(m)
	}
	if state != nil {
		for _, m := range state.AvailableModels {
			add(provider.AgentModel{ID: m.ModelID, Name: m.Name})
		}
	}
	return models
}
