// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/platform"
)

// MaxAttempts is how many starts a new version gets to confirm; the next
// start rolls it back.
const MaxAttempts = 3

// BootAction is what an engine does with the marker when it starts.
type BootAction int

const (
	// BootClean: no marker; stale leftovers (a copy without a marker, cut
	// downloads) are deleted and the engine starts.
	BootClean BootAction = iota + 1
	// BootArm: this is the version on trial and it has starts left; the
	// marker is saved with one more attempt and the watchdog armed.
	BootArm
	// BootRollback: the version on trial has used up its starts without
	// confirming; the previous binary is restored before anything opens and
	// the engine exits.
	BootRollback
	// BootClearNoRevert: the running version is not the marker's target
	// (the swap never happened); the marker and its copy are dropped,
	// never reverting.
	BootClearNoRevert
	// BootForeign: the marker belongs to another binary sharing the state
	// directory; it is left alone and the engine starts.
	BootForeign
	// BootBusy: another process held the update lock for the whole wait
	// (`koecode update` installing a version), or the marker could not be
	// read: nothing is counted or deleted, and the engine starts.
	BootBusy
)

// saveAttempt saves the marker with its new attempt (tests make it fail as
// a full disk does).
var saveAttempt = WriteMarker

// bootLockWait is how long Boot waits for the update lock: longer than an
// install's swap, shorter than a service manager's patience.
const bootLockWait = 5 * time.Second

var bootActionNames = map[BootAction]string{
	BootClean:         "clean_start",
	BootArm:           "arm",
	BootRollback:      "rollback",
	BootClearNoRevert: "clear_no_revert",
	BootForeign:       "foreign_marker",
	BootBusy:          "update_lock_busy",
}

func (a BootAction) String() string {
	if s, ok := bootActionNames[a]; ok {
		return s
	}
	return fmt.Sprintf("boot_action(%d)", int(a))
}

// BootDecision is DecideBoot's answer.
type BootDecision struct {
	Action BootAction
	// Marker is the marker to act on: for BootArm and BootRollback, with
	// Attempts already incremented.
	Marker *Marker
	// Detail is the reason, for the log.
	Detail string
}

// DecideBoot is the pure decision at an engine's start: m is the marker
// read from disk (nil when there is none or it cannot be read), running the
// version that just started and exe its real path.
func DecideBoot(m *Marker, running, exe string) BootDecision {
	if m == nil {
		return BootDecision{Action: BootClean, Detail: "no update marker"}
	}
	if m.Exe != "" && m.Exe != exe {
		return BootDecision{Action: BootForeign, Marker: m, Detail: "the marker is for another binary: " + m.Exe}
	}
	if running != m.To {
		// Not the binary the swap installed: the swap never completed (still
		// the known-good From) or the marker is unrelated. Never revert.
		return BootDecision{Action: BootClearNoRevert, Marker: m, Detail: "the running version is not the update's target; clearing without reverting"}
	}
	armed := *m
	armed.Attempts++
	if armed.Attempts > MaxAttempts {
		return BootDecision{Action: BootRollback, Marker: &armed, Detail: "crash loop: starts used up without confirming"}
	}
	return BootDecision{Action: BootArm, Marker: &armed, Detail: "new version on trial; arming the watchdog"}
}

// BootResult is what Boot did.
type BootResult struct {
	BootDecision
	// Rollback is the record written when Action is BootRollback and the
	// previous binary was restored: the caller exits so the service manager
	// starts it.
	Rollback *Rollback
	// Err is a failure while carrying the decision out (for the log). With
	// BootRollback and no Rollback the restore failed and the engine starts
	// as it is.
	Err error
}

// Boot reads the marker in stateDir and carries out DecideBoot for the
// running version and exe, as the very first thing serve
// does: a start that fails at any later point has been counted. It holds
// the update lock meanwhile, so it never acts on a marker, a copy or a
// download that `koecode update` is writing (BootBusy when the lock stays
// taken). A damaged marker is deleted and taken as no marker. One that
// cannot be read stays, with the copy of the previous binary, for a later
// start (BootBusy). An attempt that cannot be saved (a full disk) cannot be counted
// either, so the version on trial is rolled back at once instead of
// starting with a count that never grows.
func Boot(stateDir, running, exe string, now time.Time) BootResult {
	return boot(stateDir, running, exe, now, bootLockWait)
}

func boot(stateDir, running, exe string, now time.Time, wait time.Duration) BootResult {
	if err := platform.EnsureDir(stateDir); err != nil {
		return BootResult{BootDecision: BootDecision{Action: BootBusy, Detail: "no state directory"}, Err: err}
	}
	lock, lerr := platform.LockFileWithin(filepath.Join(stateDir, LockFile), wait)
	switch {
	case errors.Is(lerr, platform.ErrLockBusy):
		return BootResult{BootDecision: BootDecision{Action: BootBusy, Detail: "the update lock is held; the marker is left as it is"}, Err: lerr}
	case lerr == nil:
		defer func() { _ = lock.Unlock() }()
	}
	// A lock that cannot be opened at all (a full disk cannot create its
	// file) is no reason to skip the count: the start goes on without it.
	m, rerr := ReadMarker(stateDir)
	if rerr != nil {
		if !errors.Is(rerr, jsonfile.ErrDamaged) {
			return BootResult{BootDecision: BootDecision{Action: BootBusy, Detail: "the marker cannot be read; it is left as it is"}, Err: rerr}
		}
		_ = RemoveMarker(stateDir)
	}
	res := BootResult{BootDecision: DecideBoot(m, running, exe)}
	if rerr != nil {
		res.Err = fmt.Errorf("damaged update marker removed: %w", rerr)
	}
	if lerr != nil {
		res.Err = errors.Join(res.Err, fmt.Errorf("update lock not taken: %w", lerr))
	}
	switch res.Action {
	case BootClean:
		removeLeftovers(exe, PreviousPath(exe, stateDir))
	case BootClearNoRevert:
		res.Err = errors.Join(res.Err, RemoveMarker(stateDir))
		removeLeftovers(exe, res.Marker.Previous)
	case BootArm:
		if err := saveAttempt(stateDir, res.Marker); err != nil {
			res.Err = errors.Join(res.Err, fmt.Errorf("saving the attempt: %w", err))
			res.Action, res.Detail = BootRollback, "the attempt could not be saved; rolling back instead of starting uncounted"
			r, rerr := Restore(stateDir, res.Marker, ReasonCrashLoop, now)
			res.Rollback = r
			res.Err = errors.Join(res.Err, rerr)
		}
	case BootRollback:
		r, err := Restore(stateDir, res.Marker, ReasonCrashLoop, now)
		res.Rollback = r
		res.Err = errors.Join(res.Err, err)
		if r == nil {
			removeLeftovers(exe, "")
		}
	}
	return res
}

// removeLeftovers deletes the leftovers next to exe (LeftoverDownloads)
// and, when not empty, retires the stale copy previous. A leftover that
// something still runs stays for a later start.
func removeLeftovers(exe, previous string) {
	for _, p := range LeftoverDownloads(exe) {
		_ = os.Remove(p)
	}
	if previous != "" {
		_ = retire(previous, exe)
	}
}

// Confirm ends a trial: the new version works, so the marker goes
// and then the copy of the previous binary (retired: on Windows the
// supervisor of `koecode service run` may still run it). In that order: a
// crash in between leaves only a stale copy, which the next clean start
// deletes.
func Confirm(stateDir string, m *Marker) error {
	if err := RemoveMarker(stateDir); err != nil {
		return err
	}
	if m.Previous != "" {
		return retire(m.Previous, m.Exe)
	}
	return nil
}
