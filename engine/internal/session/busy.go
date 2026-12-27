// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"sort"
	"sync"
)

// Busy is what the sessions keep the engine busy with, for an update or a
// restart that waits for it to be idle: the updater's busy
// rule. Each list is sorted.
type Busy struct {
	// Turns are the sessions whose agent is in a turn: working,
	// compacting (inside a turn or not) or cancelling one.
	Turns []string
	// Requests are the sessions with a permission or a question open: one
	// asked inside a turn, or a background subagent's after the turn ended.
	Requests []string
}

// Idle reports whether no session keeps the engine busy.
func (b Busy) Idle() bool { return len(b.Turns) == 0 && len(b.Requests) == 0 }

// sessionBusy is one session's part of the busy rule.
type sessionBusy struct {
	turn, request bool
}

// busyIn is the busy rule for one session, read from its state machine and
// its queue of open requests: in a turn while the agent works, compacts or
// a cancel waits for its end; holding a request while a permission or a
// question is open, whether a turn runs or not. Nothing else counts: a
// session starting, idle, at the folder-trust prompt or another dialog of
// its agent, holding a peer message for the user's approval or waiting for
// the user to read its reply waits for the user, possibly for days, and is
// reopened in the same wait after a restart.
func busyIn(st State, ctx Context) sessionBusy {
	switch st {
	case StateDisconnected, StateStarting, StateEnded:
		return sessionBusy{}
	}
	return sessionBusy{turn: st.IsBusy(), request: len(ctx.Pending) > 0}
}

// busy is the session's part of the busy rule now; none once it stopped.
func (l *liveSession) busy() sessionBusy {
	select {
	case <-l.stopped:
		return sessionBusy{}
	default:
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ctx := l.fsm.Snapshot()
	return busyIn(st, ctx)
}

// Busy is what keeps the engine busy among the open sessions, by the busy
// rule (busyIn), read from their state machines.
func (m *Manager) Busy() Busy {
	m.mu.Lock()
	live := make([]*liveSession, 0, len(m.live))
	for _, l := range m.live {
		live = append(live, l)
	}
	m.mu.Unlock()
	var b Busy
	for _, l := range live {
		s := l.busy()
		if s.turn {
			b.Turns = append(b.Turns, l.id)
		}
		if s.request {
			b.Requests = append(b.Requests, l.id)
		}
	}
	sort.Strings(b.Turns)
	sort.Strings(b.Requests)
	return b
}

// WatchBusy calls fn each time a session's part of the busy rule changes:
// a turn begins or ends, a compaction or a cancel begins or ends, a
// permission or a question opens or the last one closes, a busy session
// stops. fn runs on the goroutine that made the change, with no lock of the
// session's held, and must not block: it notes the change and asks Busy
// elsewhere. cancel stops the calls.
func (m *Manager) WatchBusy(fn func()) (cancel func()) {
	return m.busy.watch(func(struct{}) { fn() })
}

// busyWatch is the busy change signal: the part of the busy rule each
// session had when last looked at, to raise the signal only on a change.
type busyWatch struct {
	fanout[struct{}]
	// mu orders the looks: a session's part is read and compared under it,
	// so a stale look never overwrites a newer one.
	mu   sync.Mutex
	last map[string]sessionBusy
}

// busyChanged looks at session id's part of the busy rule after something
// changed for it (inputChanged) and raises the busy change signal when it
// differs from the last look. No lock of the session's is held.
func (m *Manager) busyChanged(id string) {
	m.busy.mu.Lock()
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	var now sessionBusy
	if l != nil {
		now = l.busy()
	}
	was := m.busy.last[id]
	switch {
	case now == was:
		m.busy.mu.Unlock()
		return
	case now == (sessionBusy{}):
		delete(m.busy.last, id)
	default:
		if m.busy.last == nil {
			m.busy.last = map[string]sessionBusy{}
		}
		m.busy.last[id] = now
	}
	m.busy.mu.Unlock()
	m.busy.raise(struct{}{})
}
