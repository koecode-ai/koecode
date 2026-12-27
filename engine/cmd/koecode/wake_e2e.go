// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package main

// The plans' [KoeCode] notices coalesce in half a second instead of the
// production window, only in a binary built with -tags e2e and only when
// the end-to-end test of the orchestration cycle (in e2e/) asks for it with
// KOECODE_E2E_FAST_WAKE. The delivery to Koe itself has no clock to
// shorten: an event reaches Koe's queue as soon as it opens. And the
// engine runs the Claude Code CLI KOECODE_E2E_CLAUDE names, when set.

import (
	"context"
	"os"
	"time"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider/builtin"
)

// envE2EFastWake turns the short coalescing on.
const envE2EFastWake = "KOECODE_E2E_FAST_WAKE"

// envE2EClaude is the path of the Claude Code CLI the engine runs: the
// tests' fakeclaude on Windows, where the engine finds the CLI on the
// user's PATH as the registry holds it, which a test cannot set without
// changing the user's (on Unix the test's login profile puts fakeclaude
// first). The plan agents run it too, and the account's usage is not
// asked, as in the tests that give serve a printExecutable: no test runs
// the user's real CLI.
const envE2EClaude = "KOECODE_E2E_CLAUDE"

// e2eServeHooks reads an idle machine for the plans' load guard (the
// end-to-end tests run beside other tests, whose load must not hold their
// plans), lists a documentation IP in the pairing link and, when the
// test asks for them, runs its Claude Code CLI and shortens the notices' coalescing.
func e2eServeHooks(hooks *serveHooks) {
	hooks.nativeDiscovery = false
	hooks.readLoad = func() platform.MachineLoad {
		return platform.MachineLoad{LoadOK: true, CPUOK: true, PortsOK: true, PortsTotal: 16384}
	}
	hooks.hosts = func(context.Context) pairlink.LinkHosts {
		return pairlink.LinkHosts{IPs: []string{"192.0.2.1"}}
	}
	if exe := os.Getenv(envE2EClaude); exe != "" {
		edit := hooks.agents
		hooks.agents = func(o *builtin.Options) {
			if edit != nil {
				edit(o)
			}
			o.ClaudeCode.Executable = exe
		}
		hooks.printExecutable = exe
	}
	if os.Getenv(envE2EFastWake) != "" {
		hooks.noticeCoalesce = 500 * time.Millisecond
	}
}
