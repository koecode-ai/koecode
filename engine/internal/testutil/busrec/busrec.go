// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package busrec is a session.Publisher for tests: it keeps the events
// an area publishes, for the test to look at.
package busrec

import (
	"slices"
	"sync"

	"koecode.ai/engine/internal/session"
)

// Recorder is a Publisher that keeps what it gets. The zero value is
// ready; it is safe for concurrent use.
type Recorder struct {
	mu     sync.Mutex
	events []session.Event
}

// Publish keeps ev.
func (r *Recorder) Publish(ev session.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

// All is every event kept, in order.
func (r *Recorder) All() []session.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

// Take is the events kept since the last Take, in order, and forgets them.
func (r *Recorder) Take() []session.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.events
	r.events = nil
	return out
}
