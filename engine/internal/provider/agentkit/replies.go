// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"strings"

	"koecode.ai/engine/internal/provider"
)

// Replies assembles the agent's replies from their stream and hands each to
// the session once, whole: a reply is an EvResponse only when the agent
// says it is complete (Complete) or when its turn or session ends with it
// still open (CloseAll, with what was received). The clients read a
// reply's assistant item once, when it appears, so an item is never shown
// with part of its text. A reply's id (the agent's, the one its history
// gives) is handed at most once: a late event of a reply already handed is
// ignored. A reply whose text is empty or only spaces is never handed.
//
// It has no lock: it is used under its mapper's.
type Replies struct {
	// open are the replies not handed yet, in the order they began.
	open []*reply
	// sent are the ids already handed (or dropped as empty).
	sent *Recent[string, bool]
}

// reply is one reply not handed yet.
type reply struct {
	id       string
	text     strings.Builder
	complete bool
}

// NewReplies is an empty record that remembers the last max ids handed.
func NewReplies(max int) *Replies {
	return &Replies{sent: NewRecent[string, bool](max)}
}

// find is the open reply id, nil when none.
func (r *Replies) find(id string) *reply {
	for _, x := range r.open {
		if x.id == id {
			return x
		}
	}
	return nil
}

// get is the open reply id, begun when it was not; nil when id was already
// handed.
func (r *Replies) get(id string) *reply {
	if id == "" || r.sent.Has(id) {
		return nil
	}
	if x := r.find(id); x != nil {
		return x
	}
	x := &reply{id: id}
	r.open = append(r.open, x)
	return x
}

// Text is what reply id received so far; "" when it is not open.
func (r *Replies) Text(id string) string {
	if x := r.find(id); x != nil {
		return x.text.String()
	}
	return ""
}

// IsOpen tells whether reply id began and was not handed yet.
func (r *Replies) IsOpen(id string) bool { return r.find(id) != nil }

// Handed tells whether reply id was already handed (or dropped as empty):
// its events are late.
func (r *Replies) Handed(id string) bool { return r.sent.Has(id) }

// Begin is what a new reply id ends: when it neither began nor was handed,
// the agent went on to it, so the replies still open are over and handed
// (CloseAll); nothing otherwise.
func (r *Replies) Begin(id string) []provider.Event {
	if id == "" || r.Handed(id) || r.IsOpen(id) {
		return nil
	}
	return r.CloseAll()
}

// Append adds a piece of reply id's text, as streamed.
func (r *Replies) Append(id, delta string) {
	if x := r.get(id); x != nil && !x.complete {
		x.text.WriteString(delta)
	}
}

// Set replaces reply id's text so far with text, a snapshot of it whole
// (the agent's update of the reply, a read after a cut).
func (r *Replies) Set(id, text string) {
	if x := r.get(id); x != nil && !x.complete {
		x.text.Reset()
		x.text.WriteString(text)
	}
}

// Complete marks reply id complete, its final text replacing what was
// streamed ("" keeps it), and hands the complete replies, in the order
// they began; the open ones stay until they complete or CloseAll.
func (r *Replies) Complete(id, text string) []provider.Event {
	x := r.get(id)
	if x == nil {
		return nil
	}
	if text != "" {
		x.text.Reset()
		x.text.WriteString(text)
	}
	x.complete = true
	return r.take(func(x *reply) bool { return x.complete })
}

// CloseAll hands every reply not handed yet, in the order they began, the
// open ones with what was received: the turn or the session ended.
func (r *Replies) CloseAll() []provider.Event {
	return r.take(func(*reply) bool { return true })
}

// take hands the replies that match, in order, and forgets them.
func (r *Replies) take(match func(*reply) bool) []provider.Event {
	var out []provider.Event
	keep := r.open[:0]
	for _, x := range r.open {
		if !match(x) {
			keep = append(keep, x)
			continue
		}
		r.sent.Set(x.id, true)
		if text := x.text.String(); strings.TrimSpace(text) != "" {
			out = append(out, provider.Event{Kind: provider.EvResponse, ID: x.id, Text: text})
		}
	}
	clear(r.open[len(keep):])
	r.open = keep
	return out
}
