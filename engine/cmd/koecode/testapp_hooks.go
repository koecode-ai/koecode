// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build koecode_testapp

package main

import "koecode.ai/engine/internal/platform"

// testAppServeHooks reads an idle machine for the plans' load guard in a
// koecode_testapp build, the engine of the Mac app's scenarios: they run
// beside other sessions' builds, whose load must not hold their plans (a
// step would wait for the machine and the scenario would fail on
// how busy the Mac is). A test of this package that brings its own reader
// keeps it. The tag never ships (docs/development.md).
func testAppServeHooks(hooks *serveHooks) {
	hooks.nativeDiscovery = false
	if hooks.readLoad == nil {
		hooks.readLoad = idleMachineLoad
	}
}

// idleMachineLoad is a machine with no load and no ephemeral port in use.
func idleMachineLoad() platform.MachineLoad {
	return platform.MachineLoad{LoadOK: true, CPUOK: true, PortsOK: true, PortsTotal: 16384}
}
