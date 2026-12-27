// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/selfcmd"
)

// Attach is an agent terminal that joins the session's server: the
// agent's own TUI, started by the engine while somebody watches it
// (provider.TerminalOnDemand) and stopped when the last viewer leaves. The
// session lives on its server whether the TUI runs or not.
//
// It runs `koecode attach-agent` (selfcmd.AttachSpec), never a shell (a
// login shell would print its profile's output over the TUI, which needs
// nothing of it): the TUI, and once more if it falls (exits with an
// error); after a second fall it says that the terminal closed twice and
// keeps the terminal open with it until the engine closes it. An exit
// without error (the user quit the TUI) ends the terminal. Values reach
// the TUI only as its arguments, and secrets only in its environment.
//
// It runs only once the TUI can start: it never waits for anything. A
// provider whose TUI cannot start yet (Codex's, before the thread is on
// disk) gives a provider.Launch with no command and a waiting text
// instead, and emits provider.EvLaunchChanged once it can; the engine then
// starts the TUI in the terminal that showed the text.
type Attach struct {
	// Agent is the agent's name, in the terminal's texts.
	Agent string
	// Argv is the TUI and its arguments.
	Argv []string
	// Dir and Env are the TUI's folder and environment.
	Dir string
	Env []string
}

// Launch is an on-demand agent terminal running a; with no command (the
// engine answers that the terminal is not available) when the engine's
// binary cannot be named.
func (a Attach) Launch() provider.Launch {
	spec, err := selfcmd.AttachSpec(a.Agent, a.Argv, a.Dir, a.Env)
	if err != nil {
		return provider.Launch{Terminal: provider.TerminalOnDemand}
	}
	return provider.Launch{Terminal: provider.TerminalOnDemand, Command: spec}
}
