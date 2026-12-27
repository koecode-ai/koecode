// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
)

// EventBuffer is how many events wait for the engine's pump.
const EventBuffer = 256

// Emitter is a session's event channel and its life: Emit hands events to
// the engine until Shutdown, Done is closed once the agent ended by itself.
// A session embeds it, which gives it provider.Session's Events and Done.
type Emitter struct {
	// emitMu guards closed and sends on events.
	emitMu sync.Mutex
	closed bool
	events chan provider.Event

	done      chan struct{}
	doneOnce  sync.Once
	closing   chan struct{}
	closeOnce sync.Once
}

// NewEmitter is an open emitter.
func NewEmitter() *Emitter {
	return &Emitter{
		events:  make(chan provider.Event, EventBuffer),
		done:    make(chan struct{}),
		closing: make(chan struct{}),
	}
}

// Emit hands ev to the engine (its Time set when zero); dropped once the
// session is closing. It waits while the channel is full, until the
// engine takes it or the session closes.
func (e *Emitter) Emit(ev provider.Event) {
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	e.emitMu.Lock()
	defer e.emitMu.Unlock()
	if e.closed {
		return
	}
	select {
	case e.events <- ev:
	case <-e.closing:
	}
}

// Events implements provider.Session.
func (e *Emitter) Events() <-chan provider.Event { return e.events }

// Done implements provider.Session: closed once the agent ended by itself
// (Ended).
func (e *Emitter) Done() <-chan struct{} { return e.done }

// Closing is closed once Shutdown starts.
func (e *Emitter) Closing() <-chan struct{} { return e.closing }

// Ended closes Done: the agent ended by itself.
func (e *Emitter) Ended() { e.doneOnce.Do(func() { close(e.done) }) }

// Shutdown closes the session once: Closing first (an Emit waiting gives
// up), then stop (the session's own: its server…), then Events. It returns
// stop's error; a second call does nothing and returns nil.
func (e *Emitter) Shutdown(stop func() error) error {
	var err error
	e.closeOnce.Do(func() {
		close(e.closing)
		if stop != nil {
			err = stop()
		}
		e.emitMu.Lock()
		e.closed = true
		close(e.events)
		e.emitMu.Unlock()
	})
	return err
}
