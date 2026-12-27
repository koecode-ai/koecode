// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"sync"

	"koecode.ai/engine/internal/provider"
)

// EventQueue is an unbounded FIFO in front of a channel: the hook handler
// never blocks on a slow consumer, and nothing is dropped.
//
// It is not agentkit.Emitter, on purpose. Emit waits while the engine's
// channel is full, and here events are pushed while the agent waits for
// its hook's answer and under the final reply's lock (FinalReply): a slow
// engine would stall the agent. And on close the events already queued are
// still delivered before Out closes, where Emitter.Shutdown drops them. A
// session's Done is the terminal's end, not the queue's.
//
// It also holds the events of the process's first SessionStart while the
// agent is not taking input yet (HoldStart): until then the session is
// still starting.
type EventQueue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	items  []provider.Event
	closed bool
	out    chan provider.Event

	// startMu guards the events held behind the first SessionStart's
	// (HoldStart).
	startMu      sync.Mutex
	holdingStart bool
	startHeld    []provider.Event
	stopAwaiting func()
}

// NewEventQueue is an empty queue, delivering on Out.
func NewEventQueue() *EventQueue {
	q := &EventQueue{out: make(chan provider.Event)}
	q.cond = sync.NewCond(&q.mu)
	go q.run()
	return q
}

// Out is the queue's events, in order; it closes once the queue is closed
// and drained.
func (q *EventQueue) Out() <-chan provider.Event { return q.out }

// Push queues ev, after every event pushed before; nothing once closed.
func (q *EventQueue) Push(ev provider.Event) {
	q.mu.Lock()
	if !q.closed {
		q.items = append(q.items, ev)
		q.cond.Signal()
	}
	q.mu.Unlock()
}

// Close closes Out once what is queued was delivered.
func (q *EventQueue) Close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Signal()
	q.mu.Unlock()
}

// run delivers the queued events in order, then closes out once closed
// and drained.
func (q *EventQueue) run() {
	for {
		q.mu.Lock()
		for len(q.items) == 0 && !q.closed {
			q.cond.Wait()
		}
		if len(q.items) == 0 {
			q.mu.Unlock()
			close(q.out)
			return
		}
		ev := q.items[0]
		q.items[0] = provider.Event{}
		q.items = q.items[1:]
		q.mu.Unlock()
		q.out <- ev
	}
}

// HoldStart holds the events given to Emit from now on, the first
// SessionStart's first, until the agent takes input. await starts the
// agent's own wait for that, calling release (ReleaseStart) once it takes
// input, and reports whether it waits at all: when it does not (it cannot
// tell), nothing is held. stopAwaiting ends that wait without its call: a
// later hook of the agent's says it runs (ReleaseStart).
func (q *EventQueue) HoldStart(await func(release func()) bool, stopAwaiting func()) {
	q.startMu.Lock()
	defer q.startMu.Unlock()
	if await(q.ReleaseStart) {
		q.holdingStart = true
		q.stopAwaiting = stopAwaiting
	}
}

// ReleaseStart delivers, in order, what HoldStart held.
func (q *EventQueue) ReleaseStart() {
	q.startMu.Lock()
	defer q.startMu.Unlock()
	if !q.holdingStart {
		return
	}
	q.holdingStart = false
	if q.stopAwaiting != nil {
		q.stopAwaiting()
		q.stopAwaiting = nil
	}
	for _, e := range q.startHeld {
		q.Push(e)
	}
	q.startHeld = nil
}

// Emit delivers an event of a hook, or holds it behind the first
// SessionStart's (HoldStart).
func (q *EventQueue) Emit(e provider.Event) {
	q.startMu.Lock()
	defer q.startMu.Unlock()
	if q.holdingStart {
		q.startHeld = append(q.startHeld, e)
		return
	}
	q.Push(e)
}
