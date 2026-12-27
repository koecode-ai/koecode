// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/release"
)

// LockFile serialises the updates of one engine (the command with the
// engine stopped, and the engine itself), in its state directory.
const LockFile = "update.lock"

// Lock takes the update lock of stateDir, waiting while another update
// holds it.
func Lock(stateDir string) (*platform.FileLock, error) {
	if err := platform.EnsureDir(stateDir); err != nil {
		return nil, err
	}
	return platform.LockFile(filepath.Join(stateDir, LockFile))
}

// InsideApp reports whether exe is inside a macOS application bundle
// (…/Name.app/Contents/…): the engine the Mac app carries, which Sparkle
// updates. The engine of the Linux desktop app is not in a bundle:
// it runs with serve --embedded.
func InsideApp(exe string) bool {
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(exe)), "/") {
		if len(part) > len(".app") && strings.HasSuffix(part, ".app") {
			return true
		}
	}
	return false
}

// DesktopAppUpdates is why the updater does nothing for the engine of a
// desktop app (ErrManagedByApp): the app that carries it updates it, with
// Sparkle on the Mac and with its own updater on Linux.
const DesktopAppUpdates = "the desktop app updates this engine"

// Disabled says why the updater does nothing for this binary, nil when it
// is enabled: the engine of a desktop app (a binary inside the Mac app's
// .app, or started with serve --embedded, on any system: ErrManagedByApp), a development build
// (ErrDevBuild) or a binary without a release key (ErrNotConfigured). In
// that order: the app's engine is the app's business whatever its version.
func Disabled(exe string, embedded bool, version string) error {
	if embedded || InsideApp(exe) {
		return fail(ErrManagedByApp, DesktopAppUpdates)
	}
	if _, err := release.ParseVersion(version); err != nil {
		return wrap(ErrDevBuild, err)
	}
	if _, err := EmbeddedKeys(); err != nil {
		if KindOf(err) == 0 {
			return wrap(ErrNotConfigured, err)
		}
		return err
	}
	return nil
}

// PendingFor returns the marker of an update to another version than
// running, of exe, written after this process started: another process
// swapped exe while this one ran, so this process is the old binary and
// must not update over the new one (ErrPending). A marker older than the
// process (a swap cut before the rename) is not pending: Install replaces
// it.
func PendingFor(stateDir, exe, running string, started time.Time) *Marker {
	m, err := ReadMarker(stateDir)
	if err != nil || m == nil || m.Exe != exe || m.To == running || !m.Started.After(started) {
		return nil
	}
	return m
}
