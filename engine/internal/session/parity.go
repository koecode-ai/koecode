// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// WithAgentTerminal is caps announcing agent_terminal exactly when need
// says the session has an agent terminal (TerminalAlways or
// TerminalOnDemand). caps is not changed.
func WithAgentTerminal(caps []koewire.ProviderCapability, need provider.TerminalNeed) []koewire.ProviderCapability {
	return withCap(caps, koewire.ProviderCapabilityAgentTerminal, need == provider.TerminalAlways || need == provider.TerminalOnDemand)
}

// withCap is a copy of caps (never nil) that has c exactly when want.
func withCap(caps []koewire.ProviderCapability, c koewire.ProviderCapability, want bool) []koewire.ProviderCapability {
	out := slices.DeleteFunc(slices.Clone(caps), func(x koewire.ProviderCapability) bool { return x == c })
	if out == nil {
		out = []koewire.ProviderCapability{}
	}
	if want {
		out = append(out, c)
	}
	return out
}

// sessionMode is what a session publishes as permission_mode and
// permission_mode_saved: the mode it runs with (effective, its own or its
// agent's default) and whether it is its own. No mode: both absent.
func sessionMode(effective, own koewire.PermissionMode) (*koewire.PermissionMode, *bool) {
	if effective == "" {
		return nil, nil
	}
	if own == "" {
		return &effective, nil
	}
	saved := true
	return &effective, &saved
}
