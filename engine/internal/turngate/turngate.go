// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package turngate is the gate every engine path that opens a turn goes
// through (a prompt typed into a session, a message the engine delivers, a
// plan agent launched). While the engine drains before an exit (an update
// or a restart once idle), the gate holds those openings instead of
// letting them start a turn the exit would cut: they wait until the drain
// is abandoned (Reopen) or their context ends.
//
// An opening holds its admission from Enter until its turn is visible as
// busy (or it failed): Drain reports such admissions in flight, so the
// engine's final idle check counts them as busy.
package turngate

import (
	"context"
	"errors"
	"sync"
)

// ErrClosed is what Enter returns once the engine is stopping (Close): a
// held opening never goes on.
var ErrClosed = errors.New("the engine is stopping: no turn starts")

// Gate admits turn openings unless it is draining. Make one with New; a
// nil *Gate admits everything at once.
type Gate struct {
	mu sync.Mutex
	// draining: Drain closed the gate and no Reopen came yet.
	draining bool
	// reopened is closed by the Reopen that ends the drain; held Enters
	// wait on it.
	reopened chan struct{}
	// inFlight counts the admissions between Enter and their release.
	inFlight int
	// held counts the Enters waiting for a Reopen.
	held int
	// closed: the engine is stopping (Close); done is closed with it.
	closed bool
	done   chan struct{}
	// released are told each time an admission is released (OnRelease).
	released []func()
}

// OnRelease calls fn each time an admitted opening is released (its turn
// is visible as busy, or it failed): a final idle check that found it in
// flight looks again. fn runs on the releasing goroutine with no lock held
// and must not block.
func (g *Gate) OnRelease(fn func()) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.released = append(g.released, fn)
}

// New is an open gate.
func New() *Gate { return &Gate{done: make(chan struct{})} }

// Enter waits while the gate is draining and admits one turn opening. The
// caller runs release once its turn is visible as busy or its opening
// failed; release may be called more than once. When ctx ends first (the
// caller's connection closed), Enter returns ctx's error and admits
// nothing; once the gate is closed (the engine stopping) it returns
// ErrClosed.
func (g *Gate) Enter(ctx context.Context) (release func(), err error) {
	if g == nil {
		return func() {}, nil
	}
	for {
		g.mu.Lock()
		if g.closed {
			g.mu.Unlock()
			return nil, ErrClosed
		}
		if !g.draining {
			g.inFlight++
			g.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(func() {
					g.mu.Lock()
					g.inFlight--
					fns := g.released
					g.mu.Unlock()
					for _, fn := range fns {
						fn()
					}
				})
			}, nil
		}
		reopened, done := g.reopened, g.done
		g.held++
		g.mu.Unlock()
		var err error
		select {
		case <-reopened:
		case <-done:
		case <-ctx.Done():
			err = ctx.Err()
		}
		g.mu.Lock()
		g.held--
		g.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
}

// Drain closes the gate: from now on Enter holds until Reopen. It reports
// whether an admission is still in flight (entered, not yet released): a
// turn on its way to busy, which the final idle check counts as busy.
func (g *Gate) Drain() (inFlight bool) {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.draining {
		g.draining = true
		g.reopened = make(chan struct{})
	}
	return g.inFlight > 0
}

// Reopen ends a drain: every held Enter goes on, as if it came now.
func (g *Gate) Reopen() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining {
		g.draining = false
		close(g.reopened)
	}
}

// Close is the engine stopping: every held Enter, and every later one,
// returns ErrClosed, so nothing the stop waits for stays held.
func (g *Gate) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.closed {
		g.closed = true
		close(g.done)
	}
}

// Held is how many Enters wait on the drain now (for the status and the
// tests).
func (g *Gate) Held() int {
	if g == nil {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.held
}

// Draining reports whether the gate holds turn openings now.
func (g *Gate) Draining() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.draining
}
