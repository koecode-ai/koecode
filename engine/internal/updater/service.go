// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// The engine's side of the updates: it checks its
// channel a few minutes after it starts and then every 6 hours, keeps what
// the last check found for engine.update_status and says when a newer
// version shows up. Applying it, at once or once the engine is
// idle, is the engine's (cmd/koecode), with Update.

const (
	// DefaultCheckDelay is how long after the engine starts it first checks
	// its channel: long enough for a version on trial to confirm first.
	DefaultCheckDelay = 3 * time.Minute
	// DefaultCheckInterval is how often the engine checks its channel.
	DefaultCheckInterval = 6 * time.Hour
	// checkTimeout bounds one check (manifest and signature).
	checkTimeout = 2 * time.Minute
)

// testCheckValue is replaced by key_testkey.go in binaries built for tests:
// their checks can come sooner and more often (-ldflags -X). A release
// binary always has the default delay and interval.
var testCheckValue = func() time.Duration { return 0 }

// CheckTiming is this binary's delay before the first check and interval
// between checks: the defaults, or the one stamped into a test build (both
// that value then).
func CheckTiming() (delay, interval time.Duration) {
	if d := testCheckValue(); d > 0 {
		return d, d
	}
	return DefaultCheckDelay, DefaultCheckInterval
}

// ServiceConfig is what a Service works with.
type ServiceConfig struct {
	// Updater is the template of each check's Updater: Base is read again
	// from the settings before every check.
	Updater Config
	// ConfigDir holds the settings (update.json).
	ConfigDir string
	// Getenv reads KOECODE_UPDATE_BASE; os.Getenv when nil.
	Getenv func(string) string
	// Disabled is why the updater is off (Disabled); nil when it is on.
	// A Service that is off checks nothing.
	Disabled error
	// Supervised: the engine runs under a service manager.
	Supervised bool
	// Delay and Interval time the checks; CheckTiming's when zero.
	Delay, Interval time.Duration
	// OnAvailable is told, once per version, that a check found a newer
	// version than the installed one which is not the one rolled back last.
	// It runs on the checking goroutine.
	OnAvailable func(c *Check)
	// OnChecked is told after every check that succeeded, whatever it
	// found: the engine looks again whether to apply on its own (one that
	// failed is tried again after the next check). It runs on the checking
	// goroutine and must not block.
	OnChecked func(c *Check)
	// Log gets the checks and their results.
	Log *slog.Logger
}

// StatusError is the failure of the last check or update.
type StatusError struct {
	Kind    Kind
	Message string
	At      time.Time
}

// Status is the update state of the engine (engine.update_status).
type Status struct {
	Installed string
	// Available is the channel's version when the last check found it newer.
	Available string
	// Held: Available is the version rolled back last.
	Held bool
	// WaitingIdle, RestartRequested and Applying are the engine's: an
	// update or restart waits for it to be idle, a restart was asked, an
	// update is being applied (SetPhase).
	WaitingIdle      bool
	RestartRequested bool
	Applying         bool
	// Holders are what the engine waits for while WaitingIdle; nil
	// otherwise.
	Holders      *Holders
	Supervised   bool
	LastCheck    time.Time
	NextCheck    time.Time
	LastError    *StatusError
	LastRollback *Rollback
	// Disabled is why the updater is off (ErrManagedByApp, ErrDevBuild,
	// ErrNotConfigured), 0 when it is on.
	Disabled Kind
}

// Phase is what the engine is doing with an update, for the status.
type Phase struct {
	WaitingIdle      bool
	RestartRequested bool
	Applying         bool
	// Holders are what keeps the engine busy while WaitingIdle.
	Holders *Holders
}

// Holders are what keeps the engine from being idle, the condition for
// applying an update or restarting on its own. Each list is
// sorted.
type Holders struct {
	// Turns are the sessions whose agent is in a turn.
	Turns []string
	// Requests are the sessions with a pending permission or question.
	Requests []string
	// Plans are the plans running.
	Plans []string
	// PlanAgents is how many plan agents
	// work.
	PlanAgents int
}

// Idle reports whether nothing keeps the engine busy.
func (h Holders) Idle() bool {
	return len(h.Turns) == 0 && len(h.Requests) == 0 && len(h.Plans) == 0 && h.PlanAgents == 0
}

// Equal reports whether h and o name the same holders.
func (h Holders) Equal(o Holders) bool {
	return slices.Equal(h.Turns, o.Turns) && slices.Equal(h.Requests, o.Requests) &&
		slices.Equal(h.Plans, o.Plans) && h.PlanAgents == o.PlanAgents
}

// Service runs the periodic checks of one engine and keeps their result.
type Service struct {
	cfg ServiceConfig
	log *slog.Logger

	// checkMu serialises the checks (the periodic one and a client's).
	checkMu sync.Mutex

	mu        sync.Mutex
	check     *Check
	lastCheck time.Time
	nextCheck time.Time
	lastErr   *StatusError
	notified  string
	phase     Phase
}

// NewService returns the Service of cfg; Run starts its checks.
func NewService(cfg ServiceConfig) *Service {
	if cfg.Getenv == nil {
		cfg.Getenv = func(string) string { return "" }
	}
	d, i := CheckTiming()
	if cfg.Delay <= 0 {
		cfg.Delay = d
	}
	if cfg.Interval <= 0 {
		cfg.Interval = i
	}
	if cfg.Updater.Now == nil {
		cfg.Updater.Now = time.Now
	}
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log}
}

// Enabled reports whether the updater is on for this engine.
func (s *Service) Enabled() bool { return s.cfg.Disabled == nil }

// Run checks the channel after Delay and then every Interval until ctx
// ends. A failed check is kept for the status and tried again at
// the next one. It returns at once when the updater is off.
func (s *Service) Run(ctx context.Context) {
	if !s.Enabled() {
		return
	}
	wait := s.cfg.Delay
	for {
		s.mu.Lock()
		s.nextCheck = s.cfg.Updater.Now().Add(wait)
		s.mu.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		_, _ = s.Check(cctx)
		cancel()
		wait = s.cfg.Interval
	}
}

// Updater is a new Updater for the current settings: the manifests'
// base.
func (s *Service) Updater() (*Updater, error) {
	if s.cfg.Disabled != nil {
		return nil, s.cfg.Disabled
	}
	cfg := s.cfg.Updater
	settings, err := ReadSettings(s.cfg.ConfigDir)
	if err != nil {
		s.log.Warn("update: settings unreadable; using the defaults", "err", err)
	}
	cfg.Base = settings.BaseFor(s.cfg.Getenv)
	return New(cfg)
}

// Check checks the channel now and records the result. It downloads no
// binary.
func (s *Service) Check(ctx context.Context) (*Check, error) {
	if s.cfg.Disabled != nil {
		return nil, s.cfg.Disabled
	}
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	u, err := s.Updater()
	if err != nil {
		s.Failed(err)
		s.log.Warn("update: check not possible", "err", err)
		return nil, err
	}
	s.log.Info("update: checking", "installed", s.cfg.Updater.Version)
	c, err := u.Check(ctx)
	now := s.cfg.Updater.Now()
	if err == nil && c.Newer && c.Artifact == nil {
		err = fail(ErrNoPlatform, "the manifest of %s has no binary for %s", c.Available, c.Platform)
	}
	s.mu.Lock()
	s.lastCheck = now
	if c != nil {
		s.check = c
	}
	if err != nil {
		s.lastErr = statusError(err, now)
		s.mu.Unlock()
		s.log.Warn("update: check failed", "kind", KindOf(err).String(), "err", err)
		return c, err
	}
	s.lastErr = nil
	held := c.Newer && SkipReverted(s.rollback(), c.Available, now)
	notify := c.Newer && !held && s.notified != c.Available
	if notify {
		s.notified = c.Available
	}
	s.mu.Unlock()
	s.log.Info("update: checked", "installed", c.Installed, "available", c.Available, "newer", c.Newer, "held", held)
	if notify && s.cfg.OnAvailable != nil {
		s.cfg.OnAvailable(c)
	}
	if s.cfg.OnChecked != nil {
		s.cfg.OnChecked(c)
	}
	return c, nil
}

// Failed records an update's failure for the status (an apply that did
// not go through).
func (s *Service) Failed(err error) {
	now := s.cfg.Updater.Now()
	s.mu.Lock()
	s.lastErr = statusError(err, now)
	s.mu.Unlock()
}

// SetPhase records what the engine is doing with an update.
func (s *Service) SetPhase(p Phase) {
	s.mu.Lock()
	s.phase = p
	s.mu.Unlock()
}

func statusError(err error, at time.Time) *StatusError {
	return &StatusError{Kind: KindOf(err), Message: err.Error(), At: at}
}

// rollback is the last rollback record; nil when there is none or it
// cannot be read.
func (s *Service) rollback() *Rollback {
	r, err := ReadRollback(s.cfg.Updater.StateDir)
	if err != nil {
		return nil
	}
	return r
}

// Status is the engine's update state.
func (s *Service) Status() Status {
	st := Status{
		Installed:    s.cfg.Updater.Version,
		Supervised:   s.cfg.Supervised,
		LastRollback: s.rollback(),
	}
	s.mu.Lock()
	// A restart waits for the engine to be idle with the updater off too.
	st.WaitingIdle, st.RestartRequested, st.Applying = s.phase.WaitingIdle, s.phase.RestartRequested, s.phase.Applying
	if h := s.phase.Holders; s.phase.WaitingIdle && h != nil {
		c := Holders{Turns: slices.Clone(h.Turns), Requests: slices.Clone(h.Requests), Plans: slices.Clone(h.Plans), PlanAgents: h.PlanAgents}
		st.Holders = &c
	}
	s.mu.Unlock()
	if s.cfg.Disabled != nil {
		st.Disabled = KindOf(s.cfg.Disabled)
		if st.Disabled == 0 {
			st.Disabled = ErrNotConfigured
		}
		return st
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st.LastCheck, st.NextCheck = s.lastCheck, s.nextCheck
	if s.lastErr != nil {
		e := *s.lastErr
		st.LastError = &e
	}
	if c := s.check; c != nil && c.Newer {
		st.Available = c.Available
		st.Held = SkipReverted(st.LastRollback, c.Available, s.cfg.Updater.Now())
	}
	return st
}
