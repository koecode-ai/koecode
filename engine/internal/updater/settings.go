// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"fmt"
	"koecode.ai/engine/internal/jsonfile"
	"path/filepath"
	"strings"
)

// SettingsFile is the updater's part of the engine's configuration, in the
// engine's config directory (Dirs.Config): for tests and local servers, the
// manifests' base.
const SettingsFile = "update.json"

// BaseEnv changes the manifests' base for one process, before the
// settings' base (local servers and tests). It does not change the
// key the manifests must be signed with.
const BaseEnv = "KOECODE_UPDATE_BASE"

// Settings is SettingsFile.
type Settings struct {
	// Base is the manifests' base URL; DefaultBase when empty.
	Base string `json:"base,omitempty"`
}

// BaseFor is the manifests' base this process uses: $KOECODE_UPDATE_BASE,
// else the settings' base, else DefaultBase.
func (s Settings) BaseFor(getenv func(string) string) string {
	if getenv != nil {
		if v := strings.TrimSpace(getenv(BaseEnv)); v != "" {
			return v
		}
	}
	if s.Base != "" {
		return s.Base
	}
	return DefaultBase
}

// ReadSettings reads SettingsFile in configDir; a missing file is the
// default settings.
func ReadSettings(configDir string) (Settings, error) {
	p, err := jsonfile.Read[Settings](filepath.Join(configDir, SettingsFile))
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", SettingsFile, err)
	}
	if p == nil {
		return Settings{}, nil
	}
	return *p, nil
}
