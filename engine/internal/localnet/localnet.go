// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package localnet keeps the switch and additional address of the direct
// listener (local_network.set).
package localnet

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/pairlink"
)

// SettingsFile is the setting, in the engine's config directory
// (Dirs.Config).
const SettingsFile = "local-network.json"

// Settings is SettingsFile. A missing file, or one without the setting, is
// the system's default (DefaultOn).
type Settings struct {
	// Enabled is the user's setting (local_network.set); nil is the
	// default.
	Enabled *bool `json:"enabled,omitempty"`
	// Nil permits a first import from --remote-host. Empty is an explicit removal.
	AdditionalAddress *string `json:"additional_address,omitempty"`
}

// DefaultOn is whether connections from the local network are on when the
// user has not said, on system (a runtime.GOOS): the one place that decides
// it. Off on every system: devices pair and connect through Tailcat, and
// the port, which on Windows makes the system's firewall ask the user,
// opens only once the user turns it on.
func DefaultOn(system string) bool {
	_ = system
	return false
}

// On is the setting, or the default of system when the user has not said.
func (s Settings) On(system string) bool {
	if s.Enabled == nil {
		return DefaultOn(system)
	}
	return *s.Enabled
}

// Read reads SettingsFile in configDir; a missing file is no setting.
func Read(configDir string) (Settings, error) {
	p, err := jsonfile.Read[Settings](filepath.Join(configDir, SettingsFile))
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", SettingsFile, err)
	}
	if p == nil {
		return Settings{}, nil
	}
	return *p, nil
}

// Save stores the user's setting in configDir's SettingsFile, atomically.
func Save(configDir string, enabled bool) error {
	_, err := Update(configDir, Settings{Enabled: &enabled}, slog.Default())
	return err
}

// Serialize the read and replacement, including callers of the old Save API.
var settingsMu sync.Mutex

// Load imports the legacy flag only until an address has been saved or
// cleared. A file that cannot be read does not prevent startup: the defaults
// and the flag apply, unsaved, and the file stays as it is.
func Load(configDir, remoteHost string, log *slog.Logger) (Settings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s, err := Read(configDir)
	if err != nil {
		log.Warn("cannot read direct settings, using defaults", "err", err)
	}
	if s.AdditionalAddress != nil || remoteHost == "" {
		return s, nil
	}
	patch := Settings{AdditionalAddress: &remoteHost}
	if err != nil && !errors.Is(err, jsonfile.ErrDamaged) {
		return s, s.apply(patch)
	}
	return save(configDir, patch, log)
}

// Update applies both fields atomically. Nil fields leave the disk value alone.
func Update(configDir string, patch Settings, log *slog.Logger) (Settings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return save(configDir, patch, log)
}

func save(dir string, patch Settings, log *slog.Logger) (Settings, error) {
	s, aside, err := jsonfile.Change(filepath.Join(dir, SettingsFile), func(s *Settings) error { return s.apply(patch) })
	if aside != "" {
		log.Warn("the direct settings were damaged: replaced, and a copy kept", "copy", aside)
	}
	return s, err
}

func (s *Settings) apply(patch Settings) error {
	if patch.AdditionalAddress != nil {
		if _, _, err := pairlink.ParseAddress(*patch.AdditionalAddress); err != nil {
			return err
		}
		s.AdditionalAddress = patch.AdditionalAddress
	}
	if patch.Enabled != nil {
		s.Enabled = patch.Enabled
	}
	return nil
}
