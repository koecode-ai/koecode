// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// agent_terminal follows the session's terminal need: Claude Code
// (always), OpenCode and Codex (on demand) have it, ACP and Codex on
// Windows (never) not, whatever the provider said.
func TestWithAgentTerminal(t *testing.T) {
	at, resume := koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityResume
	for _, c := range []struct {
		in   []koewire.ProviderCapability
		need provider.TerminalNeed
		want []koewire.ProviderCapability
	}{
		{[]koewire.ProviderCapability{resume}, provider.TerminalAlways, []koewire.ProviderCapability{resume, at}},
		{[]koewire.ProviderCapability{resume, at}, provider.TerminalOnDemand, []koewire.ProviderCapability{resume, at}},
		{[]koewire.ProviderCapability{at, resume}, provider.TerminalNever, []koewire.ProviderCapability{resume}},
		{nil, provider.TerminalNever, []koewire.ProviderCapability{}},
	} {
		in := slices.Clone(c.in)
		if got := session.WithAgentTerminal(c.in, c.need); !slices.Equal(got, c.want) || got == nil {
			t.Errorf("%v %v: %v, want %v", c.in, c.need, got, c.want)
		}
		if !slices.Equal(in, c.in) {
			t.Errorf("caps changed: %v", c.in)
		}
	}
}
