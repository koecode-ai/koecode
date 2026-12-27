// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// What the tests reach Claude Code's profile and keyboard through.

// claudeRoute is cfg with Claude Code's own values: its in-place restart
// rule and how its hooks read for the engine's answers.
func claudeRoute(cfg tuihooks.HookRouteConfig) tuihooks.HookRouteConfig {
	return claudeProfile().Route(cfg)
}

// newTranslator is the translator of a session in folder cwd, with Claude
// Code's values.
func newTranslator(cwd string) *tuihooks.Translator {
	return claudeProfile().Translator(cwd)
}

// WriteSettings writes the session's settings file (SettingsJSON) where
// the profile installs it, and returns its path.
func WriteSettings(stateDir, sessionID, url string, version agentkit.Version, noAttribution, orchestrator bool, userStatus map[string]any) (string, error) {
	data, err := SettingsJSON(url, version, noAttribution, orchestrator, userStatus, nil)
	if err != nil {
		return "", err
	}
	return hookInstall.Write(stateDir, sessionID, data)
}

// RemoveSettings deletes the session's settings file, if any.
func RemoveSettings(stateDir, sessionID string) error {
	return hookInstall.Remove(stateDir, sessionID)
}

// typePrompt types a prompt in pieces and submits it, and typeMessage a
// message the engine sends on its own (guarded).
func (k *keyboard) typePrompt(ctx context.Context, text string) error {
	return k.TypeText(ctx, text, false)
}

func (k *keyboard) typeMessage(ctx context.Context, text string) error {
	return k.TypeText(ctx, text, true)
}
