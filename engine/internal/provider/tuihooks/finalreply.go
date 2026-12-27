// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"strings"
	"sync"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
)

// An agent may post its Stop hook before the turn's final message reaches
// the channel the session reads replies from (its reply channel: a
// transcript, a stream), so what the session read of that channel by the
// Stop may not have it yet. The hook carries that message
// (last_assistant_message): when it is not the last reply read from the
// channel since the turn's prompt, the session emits it from the Stop,
// before the end of the turn, at once. Its line on the channel, read
// later, is not a second reply: it is paired to the id the reply got, so
// the history names it as the live chat did.
//
// The boundary is the channel's own: the latest main-thread prompt read
// from it. Two turns that end with the same text each get their reply.

// FinalReply is what the session knows of the running turn's replies.
type FinalReply struct {
	// Clean is the agent's cleaning of a reply's text once its spaces are
	// trimmed, as its channel and its Stop hook both give it; nil keeps
	// it.
	Clean func(string) string

	mu sync.Mutex
	// last is the last reply read from the channel, or emitted from a
	// Stop, since the latest main-thread prompt (Text).
	last string
	// fromStop is the reply emitted from a Stop whose line has not been
	// read yet; its text is empty when there is none.
	fromStop struct{ text, id string }
}

// Text is a reply's text as the channel and the Stop hook both give it.
func (r *FinalReply) Text(text string) string {
	text = strings.TrimSpace(text)
	if r.Clean != nil {
		text = r.Clean(text)
	}
	return text
}

// PromptRead starts a new turn's replies: a main-thread prompt was read
// from the channel. A reply emitted from a Stop whose line has not come by
// now has none (its line would have come before this one).
func (r *FinalReply) PromptRead() {
	r.mu.Lock()
	r.last, r.fromStop.text, r.fromStop.id = "", "", ""
	r.mu.Unlock()
}

// Read reports with emit a reply ev read from the channel, unless it is the
// one a Stop already emitted: then paired is told that the line lineID
// (ev.ID) is the reply emitted as replyID, and nothing is emitted. emit
// runs under the reply's lock, so a Stop's reply and a line are never
// emitted out of order.
func (r *FinalReply) Read(ev provider.Event, emit func(provider.Event), paired func(lineID, replyID string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := r.Text(ev.Text)
	if r.fromStop.text != "" && text == r.fromStop.text {
		paired(ev.ID, r.fromStop.id)
		r.fromStop.text, r.fromStop.id = "", ""
		r.last = text
		return
	}
	r.last = text
	emit(ev)
}

// Stopped emits the turn's final reply from the Stop hook when the
// channel has not given it yet; end is the Stop's end of turn, which the
// caller emits next.
func (r *FinalReply) Stopped(final string, end provider.Event, emit func(provider.Event)) {
	text := r.Text(final)
	r.mu.Lock()
	defer r.mu.Unlock()
	if text == "" || text == r.last {
		return
	}
	id := ids.UUID()
	r.last = text
	r.fromStop.text, r.fromStop.id = text, id
	emit(provider.Event{Kind: provider.EvResponse, Time: end.Time, AgentSessionID: end.AgentSessionID, Text: text, ID: id})
}
