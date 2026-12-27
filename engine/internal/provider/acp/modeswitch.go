// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"slices"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

var _ provider.ModeSwitcher = (*session)(nil)

// SwitchModes implements provider.ModeSwitcher: the KoeCode modes of the
// modes the agent announced for the conversation (session/set_mode), when
// there are two or more. Not an Auto that exists only by launch options:
// one launched with them stays in it, and none reaches it while open.
// None for a plan agent.
func (s *session) SwitchModes() []koewire.PermissionMode {
	if s.Cfg.PlanAgent != nil || provider.IsAuto(s.Cfg.PermissionMode) && len(s.agent.Auto.Args) > 0 {
		return nil
	}
	s.mu.Lock()
	opened := s.opened
	s.mu.Unlock()
	modes, _ := s.agent.offeredModes(opened)
	modes = interactiveModes(s.agent.ID, s.agent.ModeIDs, modes)
	if len(modes) < 2 {
		return nil
	}
	return modes
}

// SetPermissionMode implements provider.ModeSwitcher: select the mapping with
// the agent's mode for mode, in the same conversation.
func (s *session) SetPermissionMode(ctx context.Context, mode koewire.PermissionMode) error {
	if !slices.Contains(s.SwitchModes(), mode) {
		return provider.ErrModeUnavailable
	}
	s.mu.Lock()
	opened := s.opened
	s.mu.Unlock()
	id := s.selectMode(ctx, opened, mode, false)
	if id == "" {
		// A two-call switch may have left a confirmed intermediate mode.
		// Never grant access again just to undo a failed change.
		s.mu.Lock()
		current := s.opened
		s.mu.Unlock()
		if current.id == opened.id && current.modes != nil {
			for _, entry := range s.agent.modeTable() {
				if entry.ID != current.modes.CurrentModeID || entry.ConfigID == "" {
					continue
				}
				if opt, ok := entry.option(current.options); ok && opt.current == entry.Value && entry.Mode != s.PermissionMode() {
					s.SetMode(entry.Mode)
					return &provider.PartialModeChange{Effective: entry.Mode}
				}
			}
		}
		return provider.ErrModeUnavailable
	}
	s.SetMode(mode)
	s.log.Info("acp: the agent's mode changed while open", "mode", mode, "id", id)
	return nil
}

// setCurrentMode records id as the agent's mode in conversation conv, when
// it is still the session's: the next selectMode starts from it.
func (s *session) setCurrentMode(conv string, id protocol.SessionModeId) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened.modes != nil && s.opened.id == conv {
		state := *s.opened.modes
		state.CurrentModeID = id
		s.opened.modes = &state
	}
}
