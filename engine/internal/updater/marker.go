// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"errors"
	"io/fs"
	"koecode.ai/engine/internal/jsonfile"
	"os"
	"path/filepath"
	"time"
)

// MarkerFile is the pending update's marker, in the engine's state
// directory.
const MarkerFile = "update-marker.json"

// Marker is an update on trial: written atomically before the new binary
// is renamed into place, read by the next engine start before it opens
// anything, removed when the new version confirms or rolls back.
type Marker struct {
	// From is the version that was installed before the update.
	From string `json:"from"`
	// To is the version being tried.
	To string `json:"to"`
	// Exe is the real path (symlinks resolved) of the installed binary.
	Exe string `json:"exe"`
	// Previous is the copy of the binary of From, in Exe's directory.
	Previous string `json:"previous"`
	// Attempts counts the starts of To that did not confirm yet.
	Attempts int `json:"attempts"`
	// Started is when the update was applied.
	Started time.Time `json:"started"`
}

// ReadMarker returns the marker in stateDir, nil when there is none.
func ReadMarker(stateDir string) (*Marker, error) {
	return jsonfile.Read[Marker](filepath.Join(stateDir, MarkerFile))
}

// WriteMarker writes m into stateDir atomically (0600), creating the
// directory (0700) if needed.
func WriteMarker(stateDir string, m *Marker) error {
	return jsonfile.Write(filepath.Join(stateDir, MarkerFile), m)
}

// RemoveMarker deletes the marker in stateDir; no marker is not an error.
func RemoveMarker(stateDir string) error {
	err := os.Remove(filepath.Join(stateDir, MarkerFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
