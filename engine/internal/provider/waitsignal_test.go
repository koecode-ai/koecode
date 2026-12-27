// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's own signal is as firm as the agent's protocol: firmer than
// the screen, not firmer than a hook.
func TestWaitSignalFirmer(t *testing.T) {
	for _, c := range []struct {
		w, than WaitSignal
		want    bool
	}{
		{SignalHook, SignalEngine, true},
		{SignalEngine, SignalHook, false},
		{SignalEngine, SignalProtocol, false},
		{SignalProtocol, SignalEngine, false},
		{SignalEngine, SignalTerminal, true},
		{SignalTerminal, SignalEngine, false},
		{SignalEngine, SignalNone, true},
	} {
		if got := c.w.Firmer(c.than); got != c.want {
			t.Errorf("%q.Firmer(%q) = %v, want %v", c.w, c.than, got, c.want)
		}
	}
}

// Every signal a provider or the engine gives is a KoeWire WaitSignal.
func TestWaitSignalsAreKoeWire(t *testing.T) {
	for _, w := range []WaitSignal{SignalHook, SignalProtocol, SignalTerminal, SignalEngine} {
		if !koewire.WaitSignal(w).Known() {
			t.Errorf("signal %q is not a KoeWire WaitSignal", w)
		}
	}
}
