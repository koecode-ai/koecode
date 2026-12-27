// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"

	koewire "koecode.ai/engine/internal/wire/koewire"
)

// The device a session's agent terminal is open on
// (Session.agent_terminal_open_on) outlives the terminal: the agent's
// terminal ends and another starts (the agent restarted, an on-demand
// terminal stopped while nobody watched, an engine restart), and the new
// one is open on the same device. Where it is open is decided by the
// terminal (term.Terminal); the session keeps it, saved, and publishes it.

// AgentTerminalOpenOn is the device the session's agent terminal is open on,
// "" when it is open on no device or the session is unknown.
func (m *Manager) AgentTerminalOpenOn(id string) string {
	r, ok := m.store.Session(id)
	if !ok || r.Session.AgentTerminalOpenOn == nil {
		return ""
	}
	return *r.Session.AgentTerminalOpenOn
}

// SetAgentTerminalOpenOn makes device ("" for none) the one the session's
// agent terminal is open on, saved, with a session.patch when it changed.
// An unknown session is ignored.
func (m *Manager) SetAgentTerminalOpenOn(id, device string) {
	_, _ = m.UpdateSaved(id, func(r *Record) bool {
		was := ""
		if r.Session.AgentTerminalOpenOn != nil {
			was = *r.Session.AgentTerminalOpenOn
		}
		if was == device {
			return false
		}
		r.Session.AgentTerminalOpenOn = nil
		if device != "" {
			r.Session.AgentTerminalOpenOn = &device
		}
		return true
	})
}

// ReleaseAgentTerminal is the user of device choosing the chat while the
// session's agent terminal is not running: it is open on no device now
// when it was open on device; one open on another device stays.
func (m *Manager) ReleaseAgentTerminal(id, device string) {
	_, _ = m.UpdateSaved(id, func(r *Record) bool {
		if device == "" || r.Session.AgentTerminalOpenOn == nil || *r.Session.AgentTerminalOpenOn != device {
			return false
		}
		r.Session.AgentTerminalOpenOn = nil
		return true
	})
}

// ChooseView records the view the user of device chose for the session
// with the Chat and Terminal buttons: showing the session again on that
// device asks for its terminal only when it is the terminal
// (OpensInTerminal). A device with no identity ("") is not recorded.
func (m *Manager) ChooseView(id, device string, view koewire.SessionView) {
	if device == "" {
		return
	}
	_, _ = m.UpdateSaved(id, func(r *Record) bool {
		if r.ChosenViews[device] == view {
			return false
		}
		if r.ChosenViews == nil {
			r.ChosenViews = map[string]koewire.SessionView{}
		}
		r.ChosenViews[device] = view
		return true
	})
}

// OpensInTerminal gives a device's explicit choice for this session
// priority over its default.
func (m *Manager) OpensInTerminal(id, device string, own koewire.SessionView) bool {
	r, ok := m.store.Session(id)
	if device == "" || !ok {
		return false
	}
	if chosen, ok := r.ChosenViews[device]; ok {
		return chosen == koewire.SessionViewTerminal
	}
	return own == koewire.SessionViewTerminal
}

// GiveAgentTerminal opens the session's agent terminal on device while it
// is not running, when the agent has one: device asked for it
// (session.open_view). The device that had it loses it.
func (m *Manager) GiveAgentTerminal(id, device string) {
	s, ok := m.Session(id)
	if device == "" || !ok || !slices.Contains(s.ProviderCapabilities, koewire.ProviderCapabilityAgentTerminal) {
		return
	}
	m.SetAgentTerminalOpenOn(id, device)
}
