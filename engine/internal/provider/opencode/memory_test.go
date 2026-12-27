// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// When the engine injected a memory file (Koe's CLAUDE.md), the server
// runs with OpenCode's CLAUDE.md fallback off, so the memory reaches the
// agent once; otherwise the fallback is the user's.
func TestServerEnvMemoryFallback(t *testing.T) {
	off := envNoClaudeMD + "=1"
	if env := serverEnv(provider.SessionConfig{}, "pw"); slices.Contains(env, off) {
		t.Errorf("fallback off without an injected memory: %q", env)
	}
	env := serverEnv(provider.SessionConfig{InjectedMemory: "/k/CLAUDE.md"}, "pw")
	if !slices.Contains(env, off) || !slices.Contains(env, envPassword+"=pw") {
		t.Errorf("env = %q", env)
	}
}
