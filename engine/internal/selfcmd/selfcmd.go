// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package selfcmd is what the programs the engine launches run of the
// engine's own binary instead of a shell script, the same on every system:
// `koecode statusline` and
// `koecode hook`, Claude Code's statusLine and command hooks, `koecode
// attach-agent`, the agent terminal of an agent whose session lives on its
// own server, and on Windows `koecode console-probe`, which tells a
// terminal whether its program reads its input (term). Each command is built here (its argv or its command line)
// and run here (Commands), so its flags have one owner.
//
// A test binary acts as the engine's binary for these commands when its
// TestMain serves them (testbin.Main, which calls Serve); Path refuses to
// name any other test binary, which would run its tests again instead.
package selfcmd

import (
	"io"
	"os"

	"koecode.ai/engine/internal/selfexe"
	"koecode.ai/engine/internal/term"
)

// Stdio is a command's standard streams.
type Stdio struct {
	In       io.Reader
	Out, Err io.Writer
}

// OS is the process's own streams.
func OS() Stdio { return Stdio{In: os.Stdin, Out: os.Stdout, Err: os.Stderr} }

// Command is one of the engine's own commands.
type Command struct {
	Name    string
	Summary string
	// Run runs it with args (after its name) and returns its exit code.
	Run func(args []string, stdio Stdio) int
}

// Commands are the engine's own commands, for its command line.
func Commands() []Command {
	return []Command{
		{Name: statusLineName, Summary: "Claude Code's status line (run by the agent)", Run: runStatusLine},
		{Name: hookName, Summary: "Claude Code's command hook (run by the agent)", Run: runHook},
		{Name: attachName, Summary: "An agent terminal (run by the engine)", Run: runAttach},
		{Name: term.ConsoleProbeCommand, Summary: "Whether a console's program reads its input (run by the engine, Windows)", Run: runConsoleProbe},
	}
}

// Serve runs the command args[0] names when it is one of Commands, and
// exits with its code; for a test binary's TestMain, before its tests run
// (testbin.Main), and it marks this test binary as one Path may name.
// Anything else returns.
func Serve(args []string) {
	selfexe.SetServed(true)
	if len(args) == 0 {
		return
	}
	for _, c := range Commands() {
		if c.Name == args[0] {
			os.Exit(c.Run(args[1:], OS()))
		}
	}
}

// ErrNotServed is a test binary that does not serve the engine's commands
// (Serve), asked to name itself as the engine's binary.
var ErrNotServed = selfexe.ErrNotServed

// Path is the engine's binary, symbolic links resolved: what the agents
// run for the engine's commands and its MCP server. In a test binary, the
// test binary, only when it serves them (Serve).
func Path() (string, error) { return selfexe.Path() }
