// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"sync"
	"time"
)

// DefaultDeadline is how long a new version has, from its start, to confirm
// (60 s).
const DefaultDeadline = 60 * time.Second

// testDeadlineValue is replaced by key_testkey.go in binaries built for
// tests: their deadline can be shortened with -ldflags -X. A release binary
// always has DefaultDeadline.
var testDeadlineValue = func() time.Duration { return 0 }

// Deadline is the watchdog's deadline of this binary: DefaultDeadline, or
// the one stamped into a test build.
func Deadline() time.Duration {
	if d := testDeadlineValue(); d > 0 {
		return d
	}
	return DefaultDeadline
}

// DefaultMaxStartup caps how long a start that keeps making progress may
// take to confirm (Watchdog.Progress): a slow machine recovering many
// sessions is not a hung version, but no start gets forever.
const DefaultMaxStartup = 10 * time.Minute

// Watchdog guards a version on trial while it runs: unless
// Confirm comes first, when the deadline passes it restores the previous
// binary and calls Expired, which exits the process so the service manager
// starts the previous version. The deadline counts from the process's
// start and moves on with each Progress, up to MaxStartup from the start:
// a hung version is rolled back after Deadline, a slow but working one is
// not.
type Watchdog struct {
	stateDir string
	marker   *Marker
	now      func() time.Time
	started  time.Time
	deadline time.Duration
	max      time.Duration
	expired  func(r *Rollback, err error)

	mu       sync.Mutex
	done     bool
	progress time.Time
	timer    *time.Timer
}

// WatchdogConfig is what Arm needs.
type WatchdogConfig struct {
	// StateDir holds the marker and the rollback record.
	StateDir string
	// Marker is the armed marker (BootArm).
	Marker *Marker
	// Started is when the process started; the deadline counts from it.
	Started time.Time
	// Deadline is DefaultDeadline when zero.
	Deadline time.Duration
	// MaxStartup is DefaultMaxStartup when zero.
	MaxStartup time.Duration
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Expired is called, once, after the deadline passed without Confirm:
	// with the rollback record when the previous binary was restored (err
	// may still say the record was not saved), or nil and the error when
	// it could not be.
	Expired func(r *Rollback, err error)
}

// Arm starts the watchdog of cfg.Marker.
func Arm(cfg WatchdogConfig) *Watchdog {
	if cfg.Deadline <= 0 {
		cfg.Deadline = DefaultDeadline
	}
	if cfg.MaxStartup <= 0 {
		cfg.MaxStartup = DefaultMaxStartup
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	w := &Watchdog{
		stateDir: cfg.StateDir, marker: cfg.Marker, now: cfg.Now,
		started: cfg.Started, deadline: cfg.Deadline, max: max(cfg.MaxStartup, cfg.Deadline),
		expired: cfg.Expired, progress: cfg.Started,
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timer = time.AfterFunc(max(w.dueLocked().Sub(cfg.Now()), 0), w.fire)
	return w
}

// dueLocked is when the deadline passes: Deadline after the last progress,
// never later than MaxStartup after the start.
func (w *Watchdog) dueLocked() time.Time {
	due := w.progress.Add(w.deadline)
	if limit := w.started.Add(w.max); due.After(limit) {
		due = limit
	}
	return due
}

func (w *Watchdog) fire() {
	w.mu.Lock()
	if w.done {
		w.mu.Unlock()
		return
	}
	if left := w.dueLocked().Sub(w.now()); left > 0 {
		// Progress moved the deadline on.
		w.timer.Reset(left)
		w.mu.Unlock()
		return
	}
	w.done = true
	r, err := Restore(w.stateDir, w.marker, ReasonDeadline, w.now())
	w.mu.Unlock()
	if w.expired != nil {
		w.expired(r, err)
	}
}

// Progress tells the watchdog the start is moving on (a step of the
// engine's start done): the deadline counts again from now, up to
// MaxStartup from the start.
func (w *Watchdog) Progress() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.done {
		w.progress = w.now()
	}
}

// Marker is the marker on trial.
func (w *Watchdog) Marker() *Marker { return w.marker }

// Confirm ends the trial: it stops the watchdog and removes the
// marker and the copy of the previous binary. It returns false when the
// deadline came first (the previous binary is already back), and the error
// of removing the files otherwise; with an error the watchdog stays
// disarmed all the same: the version works, and the next start arms it
// again.
func (w *Watchdog) Confirm() (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return false, nil
	}
	w.done = true
	w.timer.Stop()
	return true, Confirm(w.stateDir, w.marker)
}

// Stop disarms the watchdog without confirming (the engine is stopping):
// the marker stays for the next start.
func (w *Watchdog) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.done {
		w.done = true
		w.timer.Stop()
	}
}

// Faults a test build can be stamped with (-X updater.testFault=…), so the
// end-to-end tests of the rollback have a version B that says its version
// right but does not stay up. A release binary has none:
// TestFault only exists with the koecode_testkey tag.
const (
	// FaultExit: serve fails right after reading the update marker, at
	// every start (a crash loop).
	FaultExit = "exit"
	// FaultHang: serve stops right after reading the update marker and
	// never listens, so it never confirms (the watchdog's deadline).
	FaultHang = "hang"
	// FaultFlags: serve refuses its flags, as a version that dropped a flag
	// the installed unit passes would, before it makes a folder or opens
	// its log.
	FaultFlags = "flags"
)
