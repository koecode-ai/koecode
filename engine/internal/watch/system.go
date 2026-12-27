// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package watch

import (
	"time"

	"koecode.ai/engine/internal/fswatch"
)

// FileWatcher makes the observers: fswatch's Watcher in the engine.
type FileWatcher interface {
	Watch(spec fswatch.Spec) (Observer, error)
	Close()
}

// Observer is one target's observer: an fswatch.Watch in the engine.
type Observer interface {
	// Events are the changes, closed by Close.
	Events() <-chan fswatch.Event
	// Ready is closed once the observer has registered, or closed.
	Ready() <-chan struct{}
	Mode() fswatch.Mode
	Close()
}

type systemFS struct{ w *fswatch.Watcher }

func (s systemFS) Watch(spec fswatch.Spec) (Observer, error) {
	w, err := s.w.Watch(spec)
	if err != nil {
		return nil, err
	}
	return w, nil
}

func (s systemFS) Close() { s.w.Close() }

// Clock is the time of the grouping: when a change came and the timer
// that tells its burst.
type Clock interface {
	Now() time.Time
	// NewTimer is a stopped timer.
	NewTimer() Timer
}

// Timer is a time.Timer: Reset (Go 1.23 and later) drops a firing not
// received yet.
type Timer interface {
	C() <-chan time.Time
	Reset(d time.Duration)
	Stop()
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) NewTimer() Timer {
	t := time.NewTimer(time.Hour)
	t.Stop()
	return systemTimer{t}
}

type systemTimer struct{ t *time.Timer }

func (t systemTimer) C() <-chan time.Time   { return t.t.C }
func (t systemTimer) Reset(d time.Duration) { t.t.Reset(d) }
func (t systemTimer) Stop()                 { t.t.Stop() }
