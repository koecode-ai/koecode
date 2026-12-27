// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"errors"
	"fmt"
	"koecode.ai/engine/internal/jsonfile"
	"os"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/platform"
)

// RollbackFile is the record of the last rollback, in the engine's state
// directory. It outlives the marker: the update status shows it,
// and the periodic check does not apply the reverted version again on its
// own.
const RollbackFile = "update-rollback.json"

// Reason says why an update was rolled back.
type Reason string

const (
	// ReasonDeadline: the new version did not confirm within the deadline
	// of its start.
	ReasonDeadline Reason = "deadline"
	// ReasonCrashLoop: the new version started more than MaxAttempts times
	// without confirming.
	ReasonCrashLoop Reason = "crash_loop"
)

// Rollback is the record of a rollback.
type Rollback struct {
	// Version is the version that was reverted.
	Version string `json:"version"`
	// RestoredTo is the version that was put back.
	RestoredTo string `json:"restored_to"`
	// Reason is why.
	Reason Reason `json:"reason"`
	// Attempts is how many starts the reverted version had.
	Attempts int `json:"attempts"`
	// At is when it was rolled back.
	At time.Time `json:"at"`
	// Times is how many rollbacks of Version in a row this one makes: the
	// automatic check waits longer before trying it again each time
	// (RevertedCooldown).
	Times int `json:"times,omitempty"`
}

// ReadRollback returns the rollback record in stateDir, nil when there is
// none.
func ReadRollback(stateDir string) (*Rollback, error) {
	return jsonfile.Read[Rollback](filepath.Join(stateDir, RollbackFile))
}

// WriteRollback writes r into stateDir atomically (0600).
func WriteRollback(stateDir string, r *Rollback) error {
	return jsonfile.Write(filepath.Join(stateDir, RollbackFile), r)
}

// The cooldown of a reverted version: the automatic check
// leaves it alone for revertedCooldown after its first rollback, twice that
// after a second one in a row, and so on up to maxRevertedCooldown. A
// version that only failed because the machine was slow or busy that once
// is tried again on its own; one that keeps failing costs a few restarts a
// week at most. `koecode update` applies it at any time.
const (
	revertedCooldown    = 24 * time.Hour
	maxRevertedCooldown = 7 * 24 * time.Hour
)

// RevertedCooldown is how long after r the automatic check leaves r's
// version alone.
func RevertedCooldown(r *Rollback) time.Duration {
	d := revertedCooldown
	for i := 1; i < r.Times && d < maxRevertedCooldown; i++ {
		d *= 2
	}
	return min(d, maxRevertedCooldown)
}

// SkipReverted reports whether the automatic check must leave candidate
// alone at now because it is the version last rolled back and its cooldown
// has not passed. A fix ships as a newer version, which no
// longer matches.
func SkipReverted(r *Rollback, candidate string, now time.Time) bool {
	return r != nil && r.Version != "" && r.Version == candidate && now.Before(r.At.Add(RevertedCooldown(r)))
}

// Restore puts the previous binary of m back: it renames
// m.Previous over m.Exe (atomic: the path always holds a whole binary),
// removes the marker and records the rollback. The copy is consumed by the
// rename. The rename comes first because it needs no space: on a full disk
// the previous binary is back even if the record cannot be written. A
// non-nil Rollback means the binary was restored, whatever the error says
// about the rest; the caller then exits, so the service manager starts the
// previous version. Without the copy nothing can be restored: the marker
// is removed and the error says so.
func Restore(stateDir string, m *Marker, reason Reason, now time.Time) (*Rollback, error) {
	if _, err := os.Stat(m.Previous); err != nil {
		_ = RemoveMarker(stateDir)
		return nil, fmt.Errorf("no previous binary to restore: %w", err)
	}
	r := &Rollback{Version: m.To, RestoredTo: m.From, Reason: reason, Attempts: m.Attempts, At: now.UTC(), Times: 1}
	if last, err := ReadRollback(stateDir); err == nil && last != nil && last.Version == m.To {
		r.Times = last.Times + 1
	}
	if err := swap(m.Previous, m.Exe); err != nil {
		return nil, fmt.Errorf("restoring %s: %w", m.Exe, err)
	}
	platform.SyncDir(filepath.Dir(m.Exe))
	var errs []error
	if err := RemoveMarker(stateDir); err != nil {
		errs = append(errs, fmt.Errorf("removing the marker: %w", err))
	}
	if err := WriteRollback(stateDir, r); err != nil {
		errs = append(errs, fmt.Errorf("writing the rollback record: %w", err))
	}
	return r, errors.Join(errs...)
}
