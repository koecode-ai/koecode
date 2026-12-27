// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"slices"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// buildAgent is OpenCode's agent that edits, the one of every mode but
// plan.
const buildAgent = "build"

var _ provider.ModeSwitcher = (*session)(nil)

// SwitchModes implements provider.ModeSwitcher: plan and default when the
// session's server was launched for them (Switches); none for a plan
// agent, Koe, or a server that allows everything.
func (s *session) SwitchModes() []koewire.PermissionMode {
	if s.Cfg.PlanAgent != nil || s.Cfg.Orchestrator || !Switches(s.Cfg.PermissionMode) {
		return nil
	}
	return []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan}
}

// SetPermissionMode implements provider.ModeSwitcher: the OpenCode
// session changes to the mode's agent (plan or build) on the same server
// (POST …/agent), from its next model call; a /clear's new session starts
// with it (modeAgent).
func (s *session) SetPermissionMode(ctx context.Context, mode koewire.PermissionMode) error {
	if !slices.Contains(s.SwitchModes(), mode) {
		return provider.ErrModeUnavailable
	}
	if err := s.srv.client.setAgent(ctx, s.AgentSessionID(), agentOf(mode)); err != nil {
		return err
	}
	s.SetMode(mode)
	return nil
}

// agentOf is the OpenCode agent of a mode that switches.
func agentOf(mode koewire.PermissionMode) string {
	if mode == koewire.PermissionModePlan {
		return planAgent
	}
	return buildAgent
}

// modeAgent is the agent of a new OpenCode session: the mode's, once it
// changed while open; "" (the server's default_agent) before.
func (s *session) modeAgent() string {
	if mode, set := s.ModeSet(); set {
		return agentOf(mode)
	}
	return ""
}
