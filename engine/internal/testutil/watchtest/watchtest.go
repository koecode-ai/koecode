// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package watchtest has a clock and a file watcher that a test drives by
// hand, for the areas that watch through internal/watch: what is checked is
// their own work, in step with the loops, never against how fast this
// machine or its file system is.
package watchtest

import (
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/fswatch"
	"koecode.ai/engine/internal/watch"
)

// Clock is a clock the test moves by hand, with the timers of the
// loops under test. Each Reset is reported on Resets: a loop has taken a
// relevant change.
type Clock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*timer
	Resets chan struct{}
}

// NewClock is a stopped clock.
func NewClock() *Clock {
	return &Clock{now: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC), Resets: make(chan struct{}, 64)}
}

// Now is the time the test left it at.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// NewTimer is a stopped timer of the clock.
func (c *Clock) NewTimer() watch.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &timer{c: c, ch: make(chan time.Time)}
	c.timers = append(c.timers, t)
	return t
}

// Advance moves the clock by d and fires the timers whose time came; it
// is how many fired. A timer's channel has no buffer: Advance returns once
// each loop has taken its firing, so a firing never waits in a channel for
// the loop's select to pick it or a change first.
func (c *Clock) Advance(d time.Duration) int {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	var due []*timer
	for _, t := range c.timers {
		if t.armed && !now.Before(t.at) {
			t.armed = false
			due = append(due, t)
		}
	}
	c.mu.Unlock()
	for _, t := range due {
		t.ch <- now
	}
	return len(due)
}

// Armed reports whether a timer waits to fire: a loop holds a burst.
func (c *Clock) Armed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.timers {
		if t.armed {
			return true
		}
	}
	return false
}

type timer struct {
	c     *Clock
	ch    chan time.Time
	at    time.Time
	armed bool
}

func (t *timer) C() <-chan time.Time { return t.ch }

func (t *timer) Reset(d time.Duration) {
	t.c.mu.Lock()
	t.at, t.armed = t.c.now.Add(d), true
	t.c.mu.Unlock()
	t.c.Resets <- struct{}{}
}

func (t *timer) Stop() {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	t.armed = false
}

// FS is a file watcher whose observers the test feeds.
type FS struct {
	mu  sync.Mutex
	obs map[string]*Observer // by the last root or file
	// Unready: the observers never finish registering.
	Unready bool
}

// Watch makes an observer.
func (f *FS) Watch(spec fswatch.Spec) (watch.Observer, error) {
	o := &Observer{Spec: spec, events: make(chan fswatch.Event), ready: make(chan struct{})}
	if !f.Unready {
		close(o.ready)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.obs == nil {
		f.obs = map[string]*Observer{}
	}
	paths := slices.Concat(spec.Roots, spec.Files)
	f.obs[paths[len(paths)-1]] = o
	return o, nil
}

// Close does nothing: the observers are closed by who asked for them.
func (f *FS) Close() {}

// Observer is the last observer made whose last root or file is path.
func (f *FS) Observer(t *testing.T, path string) *Observer {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.obs[path]
	if o == nil {
		t.Fatalf("no observer for %s", path)
	}
	return o
}

// Observer is one target's observer. Its events channel has no
// buffer: a Send returns once the loop has taken the change, and the next
// Send once the loop is done with it.
type Observer struct {
	Spec   fswatch.Spec
	events chan fswatch.Event
	ready  chan struct{}

	mu     sync.Mutex
	closed bool
}

// Events is what the test sends.
func (o *Observer) Events() <-chan fswatch.Event { return o.events }

// Ready is closed unless the FS was Unready.
func (o *Observer) Ready() <-chan struct{} { return o.ready }

// Mode is always native.
func (o *Observer) Mode() fswatch.Mode { return fswatch.ModeNative }

// Close ends Events.
func (o *Observer) Close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.closed {
		o.closed = true
		close(o.events)
	}
}

// IsClosed reports whether its watch was stopped.
func (o *Observer) IsClosed() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.closed
}

// Send hands the loop a change of path.
func (o *Observer) Send(t *testing.T, path string) {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		t.Fatalf("a change of %s for a closed observer", path)
	}
	o.events <- fswatch.Event{Path: path}
}
