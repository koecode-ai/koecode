// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Whether an agent takes a model is decided here, once, for everything that
// lets someone choose one: a project's default, create_session and the
// plans (ModelFits; ChooseModel when the choice is the user's or an
// agent's, to be refused with its reason).

// ErrModelNotOffered: the agent does not offer the model asked for.
var ErrModelNotOffered = errors.New("the agent does not offer the model")

var claudeModelAliases = []string{"fable", "opus", "sonnet", "haiku", "best"}

// ClaudeModel says model is one of the default agent's names: an alias,
// also with the "[1m]" context suffix, or a full claude-… name of letters,
// digits, '-' and '.', in lower case.
func ClaudeModel(model string) bool {
	base := strings.TrimSuffix(model, "[1m]")
	if slices.Contains(claudeModelAliases, base) {
		return true
	}
	if !strings.HasPrefix(base, "claude-") {
		return false
	}
	for _, r := range base {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '-' && r != '.' {
			return false
		}
	}
	return true
}

// ModelFits says the agent of info takes model: the default agent its
// aliases and full names (ClaudeModel); another agent one of the models it
// lists, in any case, or, when it lists none, any name but the default
// agent's; an agent whose sessions cannot ask for a model
// (AgentInfo.ModelChoice), none. A model of one agent is never passed to
// another. Every agent takes "", its own default.
func ModelFits(info AgentInfo, model string) bool {
	if model == "" {
		return true
	}
	if !info.ModelChoice {
		return false
	}
	if info.ID == DefaultAgent || info.ID == "" {
		return ClaudeModel(model)
	}
	if len(info.Models) > 0 {
		return slices.ContainsFunc(info.Models, func(m AgentModel) bool { return strings.EqualFold(m.ID, model) })
	}
	return !ClaudeModel(strings.ToLower(model))
}

// ChooseModel is model as the agent of info takes it, "" for none: the id
// of the model it lists with that name in any case, the default agent's
// names in lower case, else model as given. One the agent does not take
// (ModelFits) is an *AgentError that wraps ErrModelNotOffered.
func ChooseModel(info AgentInfo, model string) (string, error) {
	model = strings.TrimSpace(model)
	if info.ID == DefaultAgent {
		model = strings.ToLower(model)
	}
	if !ModelFits(info, model) {
		name := info.Name
		if name == "" {
			name = info.ID
		}
		return "", &AgentError{ErrModelNotOffered, texts.AgentModelNotOffered(name, model)}
	}
	for _, m := range info.Models {
		if strings.EqualFold(m.ID, model) {
			return m.ID, nil
		}
	}
	return model, nil
}
