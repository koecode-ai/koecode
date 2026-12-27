// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/testguard"
)

// The executable of every built-in provider is a CLI the tests may not
// run (testguard.Agents); the ACP catalogue's commands are checked in
// package acp (TestIncludedCommandsAreGuarded).
func TestNativeExecutablesAreGuarded(t *testing.T) {
	for _, exe := range []string{claudecode.DefaultExecutable, codex.DefaultExecutable, opencode.DefaultExecutable, mcpconfig.DefaultExecutable} {
		if !slices.Contains(testguard.Agents, exe) {
			t.Errorf("%s is not in testguard.Agents", exe)
		}
	}
}
