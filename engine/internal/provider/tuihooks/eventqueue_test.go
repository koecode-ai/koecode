// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

// next is the queue's next event, or fails after a while.
func next(t *testing.T, q *EventQueue) provider.Event {
	t.Helper()
	select {
	case ev, ok := <-q.Out():
		if !ok {
			t.Fatal("the queue closed")
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	return provider.Event{}
}

// The events emitted while the start is held come after what is pushed
// meanwhile, in their order, once released; the agent's wait is stopped.
// An agent that cannot tell when it takes input holds nothing. What was
// queued before Close is still delivered.
func TestEventQueueHoldsTheStart(t *testing.T) {
	q := NewEventQueue()
	stopped := false
	q.HoldStart(func(func()) bool { return true }, func() { stopped = true })
	q.Emit(provider.Event{Text: "started"})
	q.Emit(provider.Event{Text: "hook"})
	q.Push(provider.Event{Text: "pushed"})
	if got := next(t, q).Text; got != "pushed" {
		t.Fatalf("first event %q, want the pushed one", got)
	}
	q.ReleaseStart()
	if !stopped {
		t.Fatal("the agent's wait was not stopped")
	}
	for _, want := range []string{"started", "hook"} {
		if got := next(t, q).Text; got != want {
			t.Fatalf("event %q, want %q", got, want)
		}
	}
	q.ReleaseStart() // nothing held: nothing happens

	q.HoldStart(func(func()) bool { return false }, nil)
	q.Emit(provider.Event{Text: "not held"})
	q.Push(provider.Event{Text: "last"})
	q.Close()
	for _, want := range []string{"not held", "last"} {
		if got := next(t, q).Text; got != want {
			t.Fatalf("event %q, want %q", got, want)
		}
	}
	if _, ok := <-q.Out(); ok {
		t.Fatal("Out did not close")
	}
}
