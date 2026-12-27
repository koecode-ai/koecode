// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import "sync"

// Machine runs the transition table for one session: it holds the state and
// context and applies events. engine.log traces its changes and the events it
// refuses (liveSession.apply). It is safe for concurrent use.
type Machine struct {
	mu    sync.Mutex
	state State
	ctx   Context
}

// NewMachine returns a machine in StateDisconnected.
func NewMachine() *Machine {
	return &Machine{state: StateDisconnected}
}

// Send applies ev. It returns the transition and true, or false when the
// event is not handled in the current state.
func (m *Machine) Send(ev Input) (Result, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res, ok := Transition(m.state, ev, m.ctx)
	if !ok {
		return Result{}, false
	}
	m.state = res.State
	m.ctx = res.Context
	return Result{State: res.State, Context: res.Context.clone(), Effects: res.Effects, Closed: res.Closed}, true
}

// State is the current state.
func (m *Machine) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Snapshot returns state and context together, consistently.
func (m *Machine) Snapshot() (State, Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, m.ctx.clone()
}
