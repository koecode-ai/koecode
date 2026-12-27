// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// Applying an update and restarting: engine.update_apply
// and engine.restart_when_idle, and the engine's own update once a
// periodic check found a newer version. Neither cuts a turn unless a
// client forces it: they wait for the engine to be idle (busy), download
// and verify the update (staged, kept across a busy spell), and then
// drain: the turn gate holds every turn opening, the final idle check
// runs, and the engine installs and exits, so its service manager starts
// it again (the new version on trial). Work found at the final check, or
// a failed install, abandons the drain and the held openings go on.

// engineExit asks serveCommand to stop the engine and exit with code,
// saying message: for its service manager to start it again.
type engineExit struct {
	code    int
	message string
}

// applier carries out the updates and restarts of one engine. It looks
// whether a pending update or restart can go ahead on a change signal
// (poke), never on a clock: when something is asked, when a check of the
// channel ends, and when what keeps the engine busy changes (a session's
// part of the busy rule, a plan starting or stopping, a plan agent
// starting or ending, a turn opening released: watch).
type applier struct {
	e    *engine
	kick chan struct{}
	// busy is what keeps the engine busy now (engine.busy; a test's).
	busy func() updater.Holders
	// now is the clock of the wait's start, for the log.
	now func() time.Time
	// drained, when set, is called with the turn gate draining, before
	// the final idle check (a test seam).
	drained func()
	// checked, when set, is called by engine.update_apply without force
	// between its check and taking the request (a test seam).
	checked func(*applier)

	mu sync.Mutex
	// wantUpdate: a client asked to apply the channel's version once the
	// engine is idle (explicit: also a version rolled back before, and
	// without a service manager).
	wantUpdate bool
	// wantRestart: a client asked to restart once the engine is idle.
	wantRestart bool
	// applying: an update is being downloaded or installed, or the
	// engine drains before an exit.
	applying bool
	// staged is the verified download kept for the channel's version
	// until it is installed, superseded or the engine stops; stopped: the
	// engine stops, and a download that ends now is deleted.
	staged  *updater.Staged
	stopped bool
	// exiting: the engine is on its way out.
	exiting bool
	// checking counts the engine.update_apply requests without force
	// whose check of the channel runs: the engine does not apply on its
	// own meanwhile, so the version a request's check finds is the
	// request's to take.
	checking int
	// autoTried is the check after which the engine last tried, and
	// failed, to apply on its own: it tries again after the next check.
	autoTried time.Time
	// waitingSince is when the engine started waiting to be idle, for
	// the log (zero when it does not wait).
	waitingSince time.Time
	// holders are what the wait waits for, as last logged and given to
	// the status; nil when it does not wait.
	holders *updater.Holders
}

func newApplier(e *engine) *applier {
	return &applier{e: e, kick: make(chan struct{}, 1), busy: e.busy, now: time.Now}
}

// watch pokes the applier on every change of what keeps the engine busy.
func (a *applier) watch() {
	e := a.e
	e.mgr.WatchBusy(a.poke)
	e.planSvc.Store().OnRunning(a.poke)
	e.jobs.OnLive(func(int) { a.poke() })
	e.gate.OnRelease(a.poke)
}

// register answers engine.update_apply and engine.restart_when_idle. Their
// x-auth keeps the session role out.
func (a *applier) register(reg *rpc.Registry) {
	server.RegisterUpdateActions(reg, a)
}

// run looks, on each change signal (poke), whether a pending update or
// restart can go ahead, until ctx ends.
func (a *applier) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.kick:
		}
		a.step(ctx)
	}
}

func (a *applier) poke() {
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

func (a *applier) updates() *updater.Service {
	if u := a.e.updates; u != nil && u.Enabled() {
		return u
	}
	return nil
}

// autoPending reports whether the engine should apply, on its own, the
// version the last check found: newer, not the one rolled back
// last, under a service manager, and not already tried since that check.
// Without a service manager it only tells the clients (the notice).
func (a *applier) autoPending() bool {
	u := a.updates()
	if u == nil {
		return false
	}
	st := u.Status()
	return st.Supervised && st.Available != "" && !st.Held && st.LastCheck.After(a.autoTried)
}

// setPhase gives the update's status what the engine does now: waiting
// for a.holders, or not waiting. Called with a.mu held.
func (a *applier) setPhase(waiting bool) {
	if !waiting {
		a.holders = nil
	}
	if u := a.e.updates; u != nil {
		u.SetPhase(updater.Phase{WaitingIdle: waiting, RestartRequested: a.wantRestart, Applying: a.applying || a.e.gate.Draining(), Holders: a.holders})
	}
}

// step applies a pending update or restart when the engine is idle:
// outside the drain it stages the update's binary, then it drains and
// makes the final idle check, and installs and exits inside the drain.
func (a *applier) step(ctx context.Context) {
	a.mu.Lock()
	if a.applying || a.exiting {
		a.mu.Unlock()
		return
	}
	auto := !a.wantUpdate && a.checking == 0 && a.autoPending()
	update := a.wantUpdate || auto
	if !update && !a.wantRestart {
		a.waitingSince = time.Time{}
		a.setPhase(false)
		a.mu.Unlock()
		return
	}
	if b := a.busy(); !b.Idle() {
		a.waitIdle(update, auto, b)
		a.mu.Unlock()
		return
	}
	a.applying = true
	explicit := a.wantUpdate
	if auto {
		a.autoTried = a.e.updates.Status().LastCheck
	}
	a.setPhase(false)
	a.mu.Unlock()

	var st *updater.Staged
	if update {
		a.e.log.Info("update: the engine is idle; applying", "automatic", auto, "waited", a.waited().String())
		var upToDate bool
		var err error
		st, upToDate, err = a.stage(ctx, false, !explicit)
		if err != nil || upToDate {
			a.mu.Lock()
			a.applying = false
			a.wantUpdate = false
			restart := a.wantRestart
			a.setPhase(false)
			a.mu.Unlock()
			if err == nil && restart {
				a.poke()
			}
			return
		}
	}

	// The drain: from here no turn starts until the exit or Reopen.
	inFlight := a.e.gate.Drain()
	a.mu.Lock()
	a.setPhase(false)
	a.mu.Unlock()
	if a.drained != nil {
		a.drained()
	}
	if b := a.busy(); inFlight || !b.Idle() {
		a.e.log.Info("update: busy at the final idle check; waiting again", append([]any{"update", update, "opening_in_flight", inFlight}, holdersLog(b)...)...)
		a.reopen(func() {
			if auto {
				a.autoTried = time.Time{}
			}
		})
		return
	}
	if !update {
		a.e.log.Info("restart: the engine is idle; exiting for the service manager", "waited", a.waited().String())
		a.exit(exitRestart, a.restartMessage())
		return
	}
	m, err := a.installStaged(st, false)
	if err != nil {
		a.reopen(func() { a.wantUpdate = false })
		return
	}
	a.exit(exitRestart, a.updateMessage(m))
}

// waitIdle notes that a pending update or restart waits for the engine to
// be idle, for b. The log names the holders when the wait begins and each
// time they change, and only then. Called with a.mu held.
func (a *applier) waitIdle(update, auto bool, b updater.Holders) {
	switch {
	case a.waitingSince.IsZero():
		a.waitingSince = a.now()
		a.e.log.Info("update: waiting for the engine to be idle", append([]any{"update", update, "automatic", auto, "restart", a.wantRestart}, holdersLog(b)...)...)
	case a.holders == nil || !a.holders.Equal(b):
		a.e.log.Info("update: still waiting; what keeps the engine busy changed", holdersLog(b)...)
	}
	a.holders = &b
	a.setPhase(true)
}

// reopen abandons the drain: the held turn openings go on, and the
// pending update or restart waits again, from the next change signal
// (then, under a.mu, says how). The staged binary stays.
func (a *applier) reopen(then func()) {
	a.e.gate.Reopen()
	a.mu.Lock()
	a.applying = false
	then()
	a.setPhase(false)
	a.mu.Unlock()
}

func (a *applier) waited() time.Duration {
	if a.waitingSince.IsZero() {
		return 0
	}
	return a.now().Sub(a.waitingSince).Round(time.Millisecond)
}

// options are the updater's options for this engine.
func (a *applier) options(automatic, force bool) updater.ApplyOptions {
	return updater.ApplyOptions{
		Automatic: automatic,
		Running:   a.e.updateVersion,
		Started:   a.e.updateStarted,
		Downloading: func(c *updater.Check) {
			a.e.log.Info("update: downloading", "installed", c.Installed, "available", c.Available, "force", force)
		},
	}
}

// stage checks the channel and makes sure a verified binary of its newer
// version is staged: the one kept from before when the channel still
// offers it, else a new download (the one kept is deleted first). An
// automatic update leaves the version rolled back last alone. A failure
// is kept for the status and logged.
func (a *applier) stage(ctx context.Context, force, automatic bool) (st *updater.Staged, upToDate bool, err error) {
	u := a.e.updates
	ctx, cancel := context.WithTimeout(ctx, updateCommandTimeout)
	defer cancel()
	a.mu.Lock()
	have := a.staged
	a.staged = nil
	a.mu.Unlock()
	up, err := u.Updater()
	if err != nil {
		have.Discard()
		return nil, false, a.failed(err)
	}
	res, err := up.Stage(ctx, a.options(automatic, force), have)
	if res != nil && res.Staged != nil {
		a.mu.Lock()
		if a.stopped {
			// The engine stops: nothing installs it.
			res.Staged.Discard()
			a.mu.Unlock()
			return nil, false, a.failed(errors.New("the engine is stopping"))
		}
		a.staged = res.Staged
		a.mu.Unlock()
	}
	switch {
	case err != nil:
		return nil, false, a.failed(err)
	case res.UpToDate:
		a.e.log.Info("update: already up to date", "installed", res.Check.Installed, "available", res.Check.Available)
		return nil, true, nil
	case res.Held != nil:
		a.e.log.Info("update: the channel's version was rolled back; not applied on the engine's own", "available", res.Check.Available)
		return nil, true, nil
	}
	return res.Staged, false, nil
}

// installStaged swaps the staged binary in. It does not exit. A failure
// (the staged file gone, another process's update installed meanwhile) is
// kept for the status and logged, and the staged binary is gone: the next
// attempt downloads again.
func (a *applier) installStaged(st *updater.Staged, force bool) (*updater.Marker, error) {
	a.mu.Lock()
	if a.staged == st {
		a.staged = nil
	}
	a.mu.Unlock()
	up, err := a.e.updates.Updater()
	if err != nil {
		st.Discard()
		return nil, a.failed(err)
	}
	m, err := up.InstallStaged(a.options(false, force), st)
	if err != nil {
		return nil, a.failed(err)
	}
	a.e.log.Info("update: installed; exiting for the new version's trial", "from", m.From, "to", m.To, "supervised", a.e.updates.Status().Supervised)
	return m, nil
}

// failed keeps err for the update's status and logs it.
func (a *applier) failed(err error) error {
	a.e.updates.Failed(err)
	a.e.log.Warn("update: not applied", "kind", updater.KindOf(err).String(), "err", err)
	return err
}

// stop is the engine stopping: the staged binary is deleted, and one whose
// download ends now too (a crash leaves it to updater.LeftoverDownloads
// at the next start).
func (a *applier) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopped = true
	a.staged.Discard()
	a.staged = nil
}

// exit asks serveCommand to stop the engine and exit.
func (a *applier) exit(code int, message string) {
	a.mu.Lock()
	a.exiting = true
	a.mu.Unlock()
	select {
	case a.e.exitReq <- engineExit{code: code, message: message}:
	default:
	}
}

// supervised reports whether a service manager starts the engine again.
func (a *applier) supervised() bool {
	return a.e.updates.Status().Supervised
}

// updateMessage says, in English, that m is installed and
// the engine exits: for its service manager, or for the user to start it
// again (edge case «motor sin gestor de servicios»).
func (a *applier) updateMessage(m *updater.Marker) string {
	if a.supervised() {
		return fmt.Sprintf("Version %s installed: the engine exits so the service manager starts it with it", m.To)
	}
	return fmt.Sprintf("Version %s installed: the engine exits; start it again with «koecode serve» (unless it is running within %s, it goes back to %s by itself)", m.To, updater.Deadline(), m.From)
}

func (a *applier) restartMessage() string {
	if a.supervised() {
		return "Restart asked: the engine exits so the service manager starts it again"
	}
	return "Restart asked: the engine exits; start it again with «koecode serve»"
}

// busyError answers an apply or restart while an update is being applied
// or the engine is on its way out (edge case «dos peticiones a la vez»).
func busyError() error {
	return rpc.Errorf(koewire.RPCErrorCodeConflict, "an update is already being applied")
}

// UpdateApply is engine.update_apply: it checks the channel and applies
// its newer version once the engine is idle, or at once with force (the
// engine then exits). A version rolled back before is applied too: a
// client asked.
func (a *applier) UpdateApply(call rpc.Call, p *koewire.EngineUpdateApplyParams) (*koewire.EngineUpdateApplyResult, error) {
	u := a.updates()
	if u == nil {
		reason := "the engine's updates are not available"
		if s := a.e.updates; s != nil {
			reason = fmt.Sprintf("the updater is off for this engine (%s)", s.Status().Disabled)
		}
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s", reason)
	}
	force := p.Force != nil && *p.Force
	a.mu.Lock()
	if a.applying || a.exiting {
		a.mu.Unlock()
		return nil, busyError()
	}
	if force {
		// Taken now: a second request gets the conflict.
		a.applying = true
		a.setPhase(false)
	} else {
		a.checking++
	}
	a.mu.Unlock()
	installed := a.e.updateVersion
	a.e.log.Info("update: a client asks to apply", "force", force, "role", string(call.Principal.Role))

	if force {
		// Force bypasses the drain: the user asked to cut what runs.
		var m *updater.Marker
		st, upToDate, err := a.stage(context.Background(), true, false)
		if err == nil && !upToDate {
			m, err = a.installStaged(st, true)
		}
		a.mu.Lock()
		a.applying = false
		if m != nil {
			// On its way out: a request now gets the conflict.
			a.wantUpdate = false
			a.exiting = true
		}
		a.setPhase(false)
		a.mu.Unlock()
		switch {
		case err != nil:
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%v", err)
		case upToDate:
			return &koewire.EngineUpdateApplyResult{Outcome: koewire.EngineUpdateOutcomeUpToDate, Installed: installed}, nil
		}
		// The exit once the answer is written (or will never be): the
		// client learns the version was installed.
		msg := a.updateMessage(m)
		call.AfterAnswer(func(*koewire.RPCResult, bool) { a.exit(exitRestart, msg) })
		to := m.To
		return &koewire.EngineUpdateApplyResult{Outcome: koewire.EngineUpdateOutcomeNow, Installed: installed, Available: &to}, nil
	}

	ctx, cancel := context.WithTimeout(call.Ctx, checkRPCTimeout)
	defer cancel()
	c, err := u.Check(ctx)
	if a.checked != nil {
		a.checked(a)
	}
	// step leaves the automatic update alone while a check of
	// engine.update_apply runs: whatever this one finds, the applier looks
	// again once it is over, so an update the periodic check found
	// meanwhile is applied.
	defer a.poke()
	a.mu.Lock()
	a.checking--
	switch {
	case err != nil:
		a.mu.Unlock()
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%v", err)
	case !c.Newer:
		a.mu.Unlock()
		return &koewire.EngineUpdateApplyResult{Outcome: koewire.EngineUpdateOutcomeUpToDate, Installed: installed}, nil
	case a.applying || a.exiting:
		a.mu.Unlock()
		return nil, busyError()
	}
	a.wantUpdate = true
	a.mu.Unlock()
	v := c.Available
	return &koewire.EngineUpdateApplyResult{Outcome: koewire.EngineUpdateOutcomeScheduled, Installed: installed, Available: &v}, nil
}

// checkRPCTimeout bounds the check of an engine.update_apply that waits
// for the engine to be idle.
const checkRPCTimeout = 2 * time.Minute

// RestartWhenIdle is engine.restart_when_idle: the engine exits, for its
// service manager to start it again, once it is idle or at once with
// force.
func (a *applier) RestartWhenIdle(call rpc.Call, p *koewire.EngineRestartWhenIdleParams) (*koewire.EngineRestartWhenIdleResult, error) {
	force := p.Force != nil && *p.Force
	a.mu.Lock()
	if a.applying || a.exiting {
		a.mu.Unlock()
		return nil, busyError()
	}
	a.e.log.Info("restart: a client asks to restart", "force", force, "role", string(call.Principal.Role))
	if force {
		a.exiting = true
		a.mu.Unlock()
		msg := a.restartMessage()
		call.AfterAnswer(func(*koewire.RPCResult, bool) { a.exit(exitRestart, msg) })
		return &koewire.EngineRestartWhenIdleResult{Outcome: koewire.EngineUpdateOutcomeNow}, nil
	}
	a.wantRestart = true
	a.setPhase(false)
	a.mu.Unlock()
	a.poke()
	return &koewire.EngineRestartWhenIdleResult{Outcome: koewire.EngineUpdateOutcomeScheduled}, nil
}
