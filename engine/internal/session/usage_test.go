// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// usageOf is the session's usage as the manager holds it.
func (f *chatFixture) usageOf(t *testing.T) *koewire.SessionUsage {
	t.Helper()
	s, ok := f.m.Session(f.id)
	if !ok {
		t.Fatalf("session %s gone", f.id)
	}
	return s.Usage
}

// A compacted context goes on with its usage, a cleared one starts again:
// Claude Code's SessionStart of source compact leaves the usage,
// that of source clear removes it.
func TestUsageCompactKeepsClearResets(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent", Source: provider.SourceStartup})
	f.emit(provider.Event{Kind: provider.EvUsage, Usage: &provider.TokenUsage{Input: 10, Output: 4, Model: "m"}})
	testutil.Eventually(t, "the usage", 10*time.Second, func() bool {
		u := f.usageOf(t)
		return u != nil && u.OutputTokens != nil && *u.OutputTokens == 4
	})

	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent", Source: "compact"})
	f.emit(provider.Event{Kind: provider.EvUsage, Usage: &provider.TokenUsage{Input: 1, Output: 2}})
	var u *koewire.SessionUsage
	testutil.Eventually(t, "the usage after compact", 10*time.Second, func() bool {
		u = f.usageOf(t)
		return u != nil && u.OutputTokens != nil && *u.OutputTokens != 4
	})
	if *u.InputTokens != 11 || *u.OutputTokens != 6 || u.Model == nil || *u.Model != "m" {
		t.Errorf("compact did not keep the usage: %+v", u)
	}

	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent2", Source: provider.SourceClear})
	testutil.Eventually(t, "the usage gone after clear", 10*time.Second, func() bool { return f.usageOf(t) == nil })
}
