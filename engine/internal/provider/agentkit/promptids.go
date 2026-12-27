// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import "sync"

// PromptRecordMax is how many prompts a provider remembers the client's
// message id of (PromptIDs, Claude Code's record); the oldest is dropped.
const PromptRecordMax = 4096

// PromptIDs pairs the id a provider gives a prompt (the agent carries it
// back with the prompt's user message) with the client's message id, so
// the live chat and the history name the prompt as the client did.
// Prompts sent without a client id are recorded too, with "": they are
// the engine's. The provider keeps the last PromptRecordMax pairs, as
// Claude Code's record does. It is safe for concurrent use.
type PromptIDs struct {
	mu  sync.Mutex
	ids *Recent[string, string]
}

// Put records the client's id of the prompt the provider named id.
func (p *PromptIDs) Put(id, clientID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids == nil {
		p.ids = NewRecent[string, string](PromptRecordMax)
	}
	p.ids.Set(id, clientID)
}

// Get is the client's id of the prompt the provider named id; ok is false
// for a prompt the engine did not send.
func (p *PromptIDs) Get(id string) (clientID string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids == nil {
		return "", false
	}
	return p.ids.Get(id)
}

// Key is the id the provider gave the prompt sent with the client's id
// clientID, "" when it is not in the record.
func (p *PromptIDs) Key(clientID string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids == nil || clientID == "" {
		return ""
	}
	for _, k := range p.ids.Keys() {
		if p.ids.Value(k) == clientID {
			return k
		}
	}
	return ""
}
