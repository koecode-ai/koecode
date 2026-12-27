// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/tailscale/hujson"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
)

// Preflight checks conditions that OSC idle cannot distinguish.
func Preflight(cfg provider.SessionConfig, env []string) (string, error) {
	return preflight(cfg, env, deviceHooksAllowed, hooksAllowed)
}

func preflight(cfg provider.SessionConfig, env []string, device func() bool, allowed func(string) bool) (string, error) {
	if cfg.AgentSessionID != "" {
		return "", errors.New("saved Copilot permissions cannot be verified")
	}
	if !filepath.IsAbs(cfg.Cwd) {
		//lint:ignore ST1005 Copilot is a product name in the fallback notice.
		return "", errors.New("Copilot needs a trusted folder")
	}
	if cfg.GrantTerminalTrust == nil {
		return "", provider.ErrFolderUntrusted
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := platform.EnvValue(env, "COPILOT_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".copilot")
	}
	if !filepath.IsAbs(dir) {
		//lint:ignore ST1005 Copilot is a product name in the fallback notice.
		return "", errors.New("Copilot home must be absolute")
	}
	paths := []string{filepath.Join(dir, "settings.json"), filepath.Join(dir, "managed-settings.json")}
	if !device() {
		//lint:ignore ST1005 Copilot is a product name in the fallback notice.
		return "", errors.New("Copilot device policy prevents terminal hooks")
	}
	for d := filepath.Clean(cfg.Cwd); ; d = filepath.Dir(d) {
		for _, sub := range []string{".github/copilot", ".claude"} {
			for _, file := range []string{"settings.json", "settings.local.json"} {
				paths = append(paths, filepath.Join(d, sub, file))
			}
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	for _, path := range paths {
		if !allowed(path) {
			//lint:ignore ST1005 Copilot is a product name in the fallback notice.
			return "", errors.New("Copilot hooks disabled or settings unreadable")
		}
	}
	if err := cfg.GrantTerminalTrust(dir); err != nil {
		if errors.Is(err, provider.ErrFolderUntrusted) {
			return "", err
		}
		// The grant writer already logged the underlying configuration error.
		//lint:ignore ST1005 Copilot is a product name in the fallback notice.
		return "", errors.New("Copilot needs a trusted folder")
	}
	return dir, nil
}

func hooksAllowed(path string) bool {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	if filepath.Ext(path) == ".plist" {
		b, err = exec.Command("/usr/bin/plutil", "-convert", "json", "-o", "-", path).Output()
	} else {
		b, err = hujson.Standardize(b)
	}
	var policy struct{ DisableAllHooks, AllowManagedHooksOnly bool }
	return err == nil && json.Unmarshal(b, &policy) == nil && !policy.DisableAllHooks && !policy.AllowManagedHooksOnly
}
