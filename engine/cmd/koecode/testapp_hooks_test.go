// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build koecode_testapp

package main

import (
	"testing"

	"koecode.ai/engine/internal/platform"
)

// TestTestAppBuildReadsAnIdleMachine: serve in a koecode_testapp build
// gives the load guard an idle machine, whatever the real load is, and a
// test's own reader wins over it.
func TestTestAppBuildReadsAnIdleMachine(t *testing.T) {
	env := &cliEnv{}
	h := env.serveHooks()
	if h.readLoad == nil {
		t.Fatal("a koecode_testapp build reads the real machine load")
	}
	if got := h.readLoad(); got != idleMachineLoad() {
		t.Errorf("load %+v, want an idle machine", got)
	}

	busy := platform.MachineLoad{LoadPerCore: 5, LoadOK: true, CPUBusy: 1, CPUOK: true, PortsOK: true, PortsTotal: 16384}
	env = &cliEnv{hooks: cliHooks{serve: &serveHooks{readLoad: func() platform.MachineLoad { return busy }}}}
	if got := env.serveHooks().readLoad(); got != busy {
		t.Errorf("a test's reader was replaced: load %+v, want %+v", got, busy)
	}
}
