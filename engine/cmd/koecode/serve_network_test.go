// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// TestServeWatchesNetwork: serve starts the system's network monitor, the
// engine's one reading of the network, and a test's network replaces it.
func TestServeWatchesNetwork(t *testing.T) {
	t.Run("system", func(t *testing.T) {
		r := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.network = nil })
		if _, ok := r.engine.network.(*platform.NetworkMonitor); !ok {
			t.Fatalf("engine.network = %T, want the system's *platform.NetworkMonitor", r.engine.network)
		}
	})
	t.Run("test", func(t *testing.T) {
		fake := platform.NewFakeNetwork(platform.NetOffline)
		r := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.network = fake })
		if r.engine.network != fake {
			t.Fatalf("engine.network = %v, want the test's fake", r.engine.network)
		}
	})
}
