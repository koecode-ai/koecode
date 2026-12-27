// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// History builds a session's history from the agent's record of its
// conversation: chat items named as the live chat names them, the last
// provider.HistoryItemLimit.
type History struct {
	sessionID string
	promptID  func(string) (string, bool)
	items     []koewire.ChatItem
}

// NewHistory is an empty history of the engine's session sessionID;
// promptID (PromptIDs.Get, nil for none) is the client's id of a prompt
// the provider named.
func NewHistory(sessionID string, promptID func(string) (string, bool)) *History {
	return &History{sessionID: sessionID, promptID: promptID}
}

// Add appends an item of kind named id, at ts (milliseconds), and returns
// it to be filled; the pointer is valid until the next Add.
func (h *History) Add(id string, ts int64, kind koewire.ChatItemKind) *koewire.ChatItem {
	h.items = append(h.items, koewire.ChatItem{ID: id, SessionID: h.sessionID, Ts: ts, Kind: kind})
	return &h.items[len(h.items)-1]
}

// User appends a delivered user item: named by the client's message id
// when the engine sent it (promptID is the provider's id of the prompt,
// "" when it has none), else by id.
func (h *History) User(id, promptID string, ts int64, text string) {
	if promptID != "" && h.promptID != nil {
		if cid, _ := h.promptID(promptID); cid != "" {
			id = cid
		}
	}
	h.Add(id, ts, koewire.ChatItemKindUser).User = &koewire.ChatUser{Text: text, Delivery: koewire.ChatUserDeliveryDelivered}
}

// Len is how many items there are.
func (h *History) Len() int { return len(h.items) }

// At is item i, to amend it.
func (h *History) At(i int) *koewire.ChatItem { return &h.items[i] }

// Bound drops the oldest items once there are twice the limit, for a
// history read as the agent sends it.
func (h *History) Bound() {
	if len(h.items) > 2*provider.HistoryItemLimit {
		h.items = append([]koewire.ChatItem(nil), h.items[len(h.items)-provider.HistoryItemLimit:]...)
	}
}

// Items are the last provider.HistoryItemLimit items.
func (h *History) Items() []koewire.ChatItem {
	if len(h.items) > provider.HistoryItemLimit {
		return h.items[len(h.items)-provider.HistoryItemLimit:]
	}
	return h.items
}
