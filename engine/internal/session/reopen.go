// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// ReopenGap is the wait between two sessions ReopenSessions starts, as the
// app's restoreLastSessions: Claude Code instances started together fight
// over their lock files and auto-update.
const ReopenGap = 2 * time.Second

// RestoreOnUse publishes open sessions before a client can select one.
// Only the manager knows which sessions have work independent of a viewer.
func (m *Manager) RestoreOnUse(pending func(string) int) {
	for _, r := range m.toReopen() {
		id := ids.Norm(r.ID())
		_, held := m.NextHeld(id)
		if r.Session.IsOrchestrator || held || pending(id) > 0 || len(m.planNeedsOf(id).PlanIDs) > 0 {
			continue
		}
		m.mu.Lock()
		if m.live[id] == nil && m.IsOpen(id) {
			k := m.keptOf(id)
			m.apply(id, func(s *koewire.Session) {
				s.Dormant = new(true)
				projectStopped(s, k)
			})
		}
		m.mu.Unlock()
	}
}

type wakeCall struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Wake schedules one start for concurrent views and deliveries. The queue
// owns delivery and waits for the normal input signal.
func (m *Manager) Wake(id string) { m.wake(ids.Norm(id)) }

func (m *Manager) wake(id string) *wakeCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	if call := m.waking[id]; call != nil {
		return call
	}
	if m.closed || m.live[id] != nil {
		return nil
	}
	s, ok := m.Session(id)
	if !ok || s.Dormant == nil || !*s.Dormant || !m.IsOpen(id) {
		return nil
	}
	ctx, cancel := context.WithCancel(m.life)
	if m.waking == nil {
		m.waking = make(map[string]*wakeCall)
	}
	call := &wakeCall{cancel: cancel, done: make(chan struct{})}
	m.waking[id] = call
	go func() {
		defer cancel()
		err := m.resume(ctx, id)
		if err != nil && !errors.Is(err, ErrRunning) && !errors.Is(err, ErrManagerClosed) && ctx.Err() == nil {
			m.reportError(id, err)
			m.setOpen(id, false)
		}
		m.mu.Lock()
		delete(m.waking, id)
		call.err = err
		close(call.done)
		m.mu.Unlock()
	}()
	return call
}

// ReopenSessions starts again, one every gap, the saved sessions that were
// open when the engine stopped (Record.Open), continuing their
// conversations: Koe first, then each project's main session, then the
// others in their order. A session already running (a client resumed it
// first) is left as it is; one that does not start is no longer open, so
// the next start does not try it again. It returns the ids it started,
// once every one was tried, the manager is closed or ctx ends.
func (m *Manager) ReopenSessions(ctx context.Context, gap time.Duration) []string {
	// Keep the launch order and spacing, but a filesystem operation
	// during one start must never gate the next. Join before draining.
	records := slices.DeleteFunc(m.toReopen(), func(r Record) bool {
		s, _ := m.Session(r.ID())
		return s.Dormant != nil && *s.Dormant
	})
	started := make([]string, len(records))
	var wg sync.WaitGroup
	for i, rec := range records {
		if i > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(gap):
			}
		}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			if !m.IsOpen(rec.ID()) {
				return
			}
			err := m.resume(ctx, rec.ID())
			switch {
			case err == nil:
				started[i] = ids.Norm(rec.ID())
			case errors.Is(err, ErrRunning), errors.Is(err, ErrManagerClosed), ctx.Err() != nil:
			default:
				m.reportError(rec.ID(), err)
				m.setOpen(rec.ID(), false)
			}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(started, func(id string) bool { return id == "" })
}

// toReopen are the open sessions in the order ReopenSessions starts them.
func (m *Manager) toReopen() []Record {
	mains := map[string]bool{}
	for _, p := range m.store.Projects() {
		if p.MainSessionID != nil {
			mains[ids.Norm(*p.MainSessionID)] = true
		}
	}
	rank := func(r Record) int {
		switch {
		case r.Session.IsOrchestrator:
			return 0
		case mains[ids.Norm(r.ID())]:
			return 1
		}
		return 2
	}
	var open []Record
	for _, r := range m.store.Sessions() {
		if r.Open {
			open = append(open, r)
		}
	}
	// Sessions are in their order already.
	slices.SortStableFunc(open, func(a, b Record) int { return rank(a) - rank(b) })
	return open
}

// IsOpen reports whether session id is open (Record.Open): its agent
// runs, or ran when the engine stopped, so the start reopens it. Any other
// stop (the user's or Koe's, the user's «quit and stop sessions», its
// agent's end, a reopening that failed or that the start does not make)
// closes it, and raises the input gate's change signal (setOpen).
func (m *Manager) IsOpen(id string) bool {
	rec, ok := m.store.Session(id)
	return ok && rec.Open
}

// Reopening reports whether session id is stopped only by the engine's
// stop: it is still open (IsOpen) and not running, so the start reopens
// it (ReopenSessions).
func (m *Manager) Reopening(id string) bool {
	if !m.IsOpen(id) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live[ids.Norm(id)] == nil
}

// setOpen saves whether the session is open (Record.Open). A session that
// is no longer open loses Koe's footprint, and the user's mark of having
// taken it, in the same write (footprint.go), and raises the input gate's
// change signal.
func (m *Manager) setOpen(id string, open bool) {
	var dropped *koewire.SessionKoeFootprint
	if _, err := m.UpdateSaved(id, func(r *Record) bool {
		changed := r.Open != open
		r.Open = open
		if !open && r.Session.KoeFootprint != nil {
			dropped = r.Session.KoeFootprint
			setFootprint(r, nil, FootprintClosed, m.cfg.Now())
			changed = true
		}
		return changed
	}); err != nil && !errors.Is(err, ErrNotFound) {
		m.reportError(id, err)
	} else if dropped != nil {
		m.cfg.Log.Info("koe footprint", "session", ids.Norm(id), "from", footprintName(dropped), "to", footprintName(nil), "cause", string(FootprintClosed))
	}
	if !open {
		k := m.keptOf(id)
		m.apply(id, func(s *koewire.Session) {
			if s.Dormant != nil {
				s.Dormant = nil
				projectStopped(s, k)
			}
		})
		// A session closed (IsOpen turned false: its stop, a reopening
		// that failed, ForgetOpen): what waits for it hears it on the
		// gate's change signal (the message queue drops its entries).
		m.inputChanged(ids.Norm(id))
	}
}

// ForgetOpen makes every saved session that is not running closed: the
// user stopped them all with the engine (engine.shutdown), or does not want
// them back when it starts (the app's «Restore sessions on launch» off), so
// no start reopens them. One a client started meanwhile keeps its mark.
func (m *Manager) ForgetOpen() {
	for _, r := range m.store.Sessions() {
		if !r.Open {
			continue
		}
		m.mu.Lock()
		live := m.live[ids.Norm(r.ID())] != nil
		m.mu.Unlock()
		if !live {
			m.setOpen(r.ID(), false)
		}
	}
}
