// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
)

// AuthTimers is how many unauthenticated-limit timers are pending.
func (s *Server) AuthTimers() int64 { return s.tr.PendingAuthTimers() }

// UnauthenticatedPlaces is how many unauthenticated places are taken.
func (s *Server) UnauthenticatedPlaces() int { return s.tr.UnauthenticatedPlaces() }

// ClientQueueSize is how many ordered calls a client may have waiting.
const ClientQueueSize = rpc.OrderedQueueSize

// BlockWorker holds c's queue (the registry's) with a call that runs until
// release: what the client queues meanwhile waits behind it.
func (d *Dispatcher) BlockWorker(c *Conn) (release func()) {
	hold, started := make(chan struct{}), make(chan struct{})
	if !c.srv.reg.Enqueue(c.koewire(), func() { close(started); <-hold }) {
		panic("server: the connection's queue is full")
	}
	<-started
	return func() { close(hold) }
}

// Event hands d an engine event as if it came from the session bus.
func (d *Dispatcher) Event(ev session.Event) { d.event(ev) }

// DisableDumpLimit has terminal.subscribe answer the whole dump, however
// large: what an answer that does not fit in a frame does. Call it before
// serving.
func (d *Dispatcher) DisableDumpLimit() { d.noDumpLimit = true }

// HoldPublishing keeps every publication to the KoeWire clients waiting until
// release: the dispatcher's pump, blocked in it, falls behind the session
// events.
func (s *Server) HoldPublishing() (release func()) {
	s.koewiremu.Lock()
	return s.koewiremu.Unlock
}

// DumpLimit is the most bytes a terminal dump may take for a call with
// result budget budget.
func DumpLimit(budget int) int { return dumpLimit(budget) }

// QueuedBytes is how many bytes wait in the queue of the connection with
// client id id (0 when there is none).
func (s *Server) QueuedBytes(id string) int {
	s.mu.Lock()
	c := s.byID[id]
	s.mu.Unlock()
	if c == nil {
		return 0
	}
	return c.tc.QueuedBytes()
}

// SetResyncHook has fn run in every resync between taking its replay from
// the ring and sending it (the connection is replaying then).
func (s *Server) SetResyncHook(fn func()) { s.resyncHook.Store(&fn) }
