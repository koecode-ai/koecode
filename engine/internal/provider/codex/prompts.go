// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
)

// The prompts the session sends and the user messages Codex reports for
// them: a prompt of the engine carries the client's message id.

// pendingPrompt is a prompt sent with turn/start whose user message has
// not come yet; cancel, a Cancel that came before its turn was known.
type pendingPrompt struct {
	id, clientID, text string
	cancel             bool
}

// expect records a prompt sent with turn/start: its turn's start reports
// it.
func (m *mapper) expect(id, clientID, text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending = append(m.pending, pendingPrompt{id: id, clientID: clientID, text: text})
}

// drop forgets a prompt whose turn/start failed.
func (m *mapper) drop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.pendingIndex(id); i >= 0 {
		m.pending = append(m.pending[:i], m.pending[i+1:]...)
	}
}

// pendingIndex is the index of the prompt id in pending, -1 when it is not
// there.
func (m *mapper) pendingIndex(id string) int {
	for i, p := range m.pending {
		if p.id == id {
			return i
		}
	}
	return -1
}

// steered is the EvPromptSubmitted of a prompt that entered the turn in
// progress (turn/steer), reported once: 0.167.2 sends no user message for
// it, and 0.175.0 sends one with the steer's clientUserMessageId, which
// may come before the steer's answer (userMessage reported it then:
// nothing here).
func (m *mapper) steered(id, clientID, text string) []mapped {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.submitted.Has(id) {
		return nil
	}
	m.submitted.Set(id, true)
	return []mapped{m.prompt(id, clientID, text)}
}

func (m *mapper) prompt(id, clientID, text string) mapped {
	return mapped{Event: provider.Event{Kind: provider.EvPromptSubmitted, Text: text, MessageID: clientID}, ours: true}
}

// userMessage is EvPromptSubmitted of a prompt not reported yet: one the
// engine sent, paired by the id Codex echoes in clientId (measured with
// 0.167.2: every turn's user message carries its turn/start's
// clientUserMessageId), or one typed elsewhere. It names the prompt's
// turn: one a Cancel asked to stop before it was known is to be stopped
// (stop, which the handler takes).
func (m *mapper) userMessage(turn string, u protocol.UserMessageThreadItem) []mapped {
	text := userText(u.Content)
	if u.ClientID != nil && *u.ClientID != "" {
		id := *u.ClientID
		if m.submitted.Has(id) {
			return nil
		}
		if i := m.pendingIndex(id); i >= 0 {
			p := m.pending[i]
			m.pending = append(m.pending[:i], m.pending[i+1:]...)
			m.submitted.Set(id, true)
			if p.cancel && turn != "" {
				m.stop = turn
			}
			return []mapped{m.prompt(id, p.clientID, text)}
		}
		if clientID, ours := m.prompts.Get(id); ours {
			m.submitted.Set(id, true)
			return []mapped{m.prompt(id, clientID, text)}
		}
	}
	return []mapped{{Event: provider.Event{Kind: provider.EvPromptSubmitted, Text: text, ID: u.ID}}}
}
