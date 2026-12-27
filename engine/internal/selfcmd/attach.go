// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// An agent terminal that joins its session's server (agentkit.Attach) is
// `koecode attach-agent --agent <name> -- <TUI> <args…>`, started by the
// engine in the terminal: it runs the TUI in the same terminal, and once
// more if it falls (exits with an error). After a second fall it prints
// that the terminal closed twice and keeps the terminal open with it,
// swallowing what is typed (raw, so no echo and no key signals), until the
// engine closes it. An exit without error (the user quit the TUI) ends
// the terminal. It never runs a shell: the TUI's arguments are passed as
// they are, and secrets go in its environment.

const attachName = "attach-agent"

// AttachTries is how many times the TUI runs before the terminal gives up.
const AttachTries = 2

// AttachFailed is what the agent terminal of agent shows when its TUI
// fell AttachTries times. Text in a terminal carries no text code, so it
// is in English, as the TUIs'.
func AttachFailed(agent string) string {
	return fmt.Sprintf("The %s terminal closed twice and is not opened again. The session goes on working from the chat.", agent)
}

// AttachSpec is the agent terminal of agent running argv (the TUI and its
// arguments) in dir with env. The caller sets the rest of the spec. The
// TUI is decided here, in the engine, as every start decides its program
// (term.Spec.Cmd: on Windows an npm shim is the program it stands for,
// never cmd.exe), and attach-agent runs what was decided; a TUI that
// cannot start that way is an error.
func AttachSpec(agent string, argv []string, dir string, env []string) (term.Spec, error) {
	if agent == "" || len(argv) == 0 || argv[0] == "" {
		return term.Spec{}, errors.New("selfcmd: an agent terminal needs its agent and its TUI")
	}
	self, err := Path()
	if err != nil {
		return term.Spec{}, err
	}
	tui, err := term.Spec{Path: argv[0], Args: argv[1:], Env: env}.Cmd()
	if err != nil {
		return term.Spec{}, err
	}
	args := append([]string{attachName, "--agent", agent, "--"}, tui.Args...)
	return term.Spec{Path: self, Args: args, Dir: dir, Env: env}, nil
}

// runAttach is `koecode attach-agent --agent <name> -- <TUI> <args…>`.
func runAttach(args []string, stdio Stdio) int {
	fs := flag.NewFlagSet(attachName, flag.ContinueOnError)
	fs.SetOutput(stdio.Err)
	agent := fs.String("agent", "", "the agent's name, for the terminal's texts")
	if fs.Parse(args) != nil || strings.TrimSpace(*agent) == "" || fs.NArg() == 0 {
		return 2
	}
	argv := fs.Args()
	// A key that interrupts while the TUI is not in raw mode reaches the
	// whole foreground group: the TUI decides what it does, and this
	// process stays to run it again. Caught, not ignored: the TUI starts
	// with the default action.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	for range AttachTries {
		// The program the engine decided (AttachSpec), as it is.
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdio.In, stdio.Out, stdio.Err
		if cmd.Run() == nil {
			return 0
		}
	}
	fmt.Fprintf(stdio.Out, "\r\n%s\r\n", AttachFailed(*agent))
	if f, ok := stdio.In.(*os.File); ok {
		if restore, err := platform.MakeRaw(int(f.Fd())); err == nil {
			defer func() { _ = restore() }()
		}
	}
	_, _ = io.Copy(io.Discard, stdio.In)
	return 0
}
