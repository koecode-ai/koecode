// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"log/slog"
	"testing"

	"koecode.ai/engine/internal/loopback"
)

// The engine's configured TCP port is one of its kept ports from the start,
// also while a deferred port waits for the Mac app's identity, until the
// engine stops: no loopback tunnel reaches it. --listen none keeps nothing.
func TestTCPPortIsKept(t *testing.T) {
	const port = 47651
	p := newTCPPort(tcpDeferred, "127.0.0.1:47651", func() bool { return false }, true, "", slog.New(slog.DiscardHandler))
	if !loopback.EngineReserved.Has(port) {
		t.Fatal("the configured TCP port is not kept while it waits")
	}
	p.close()
	if loopback.EngineReserved.Has(port) {
		t.Fatal("the TCP port is still kept after the engine stopped")
	}
	none := newTCPPort(tcpNone, "", func() bool { return false }, true, "", slog.New(slog.DiscardHandler))
	defer none.close()
	if loopback.EngineReserved.Has(0) {
		t.Fatal("--listen none keeps a port")
	}
}
