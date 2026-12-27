// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// An agent that cannot run at all, whatever the task: its binary is there
// but the system refuses to execute it, or its CLI rejects the arguments
// the engine gives it. Trying again cannot help; only the user can (a
// reinstall, an update of the agent or of the engine). A binary that is
// not there is the agent not installed (ErrAgentNotInstalled), not this.

// ErrCannotRun: the agent is installed but cannot run (CannotRunError).
var ErrCannotRun = errors.New("the agent cannot run")

// CannotRunError is an agent that cannot run: it wraps ErrCannotRun, and
// Err when set, and carries the agent's own error text.
type CannotRunError struct {
	// Agent is the agent's name as the user sees it.
	Agent string
	// Text is the agent's error, in its own words (its CLI's message, or
	// the system's refusal to execute it).
	Text string
	// Err is the error it came from (an exec error), nil when none.
	Err error
}

func (e *CannotRunError) Error() string { return e.Agent + " cannot run: " + e.Text }

func (e *CannotRunError) Unwrap() []error {
	if e.Err == nil {
		return []error{ErrCannotRun}
	}
	return []error{ErrCannotRun, e.Err}
}

// ExecError classifies err, the error of executing agent's binary in the
// folder dir ("" for the engine's): an *fs.PathError of os.StartProcess
// (op fork/exec, its Path the binary). A binary that is not there is the
// agent not installed (it wraps ErrAgentNotInstalled); one the system
// refuses to execute (no permission, not an executable format of the
// system's (NotExecutable), a script whose interpreter is missing) cannot
// run (*CannotRunError), as does a file the engine does not start as a
// program (term.ErrNotProgram: on Windows a batch file, or an npm shim
// whose program is not there). Any other error, and any error when dir is
// not a folder (the start fails on it, not on the binary), is returned as
// it is.
func ExecError(agent, dir string, err error) error {
	if errors.Is(err, term.ErrNotProgram) {
		return &CannotRunError{Agent: agent, Text: err.Error(), Err: err}
	}
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Op != "fork/exec" {
		return err
	}
	if dir != "" {
		if fi, serr := os.Stat(dir); serr != nil || !fi.IsDir() {
			return err
		}
	}
	switch {
	case errors.Is(pe.Err, fs.ErrNotExist):
		if _, serr := os.Stat(pe.Path); serr != nil {
			return fmt.Errorf("%w: %w", ErrAgentNotInstalled, err)
		}
		// The binary is there: what is missing is its interpreter.
		return &CannotRunError{Agent: agent, Text: pe.Path + ": " + pe.Err.Error(), Err: err}
	case errors.Is(pe.Err, fs.ErrPermission), NotExecutable(pe.Err):
		return &CannotRunError{Agent: agent, Text: pe.Path + ": " + pe.Err.Error(), Err: err}
	}
	return err
}

// AgentNotFoundStartError is the start error of an agent (name) whose CLI
// (command) is not found: it wraps ErrAgentNotInstalled and err.
func AgentNotFoundStartError(name, command string, err error) *StartError {
	return &StartError{Message: texts.AgentNotFound(name, command), Err: fmt.Errorf("%w: %w", ErrAgentNotInstalled, err)}
}

// ArgumentWords are the messages of the argument parsers agents' CLIs are
// built on, in lower case, one line each: commander's (Node: Claude Code,
// most ACP agents), clap's (Rust: Codex), yargs' (OpenCode) and argparse's
// (Python). A CLI writes one when it rejects its arguments, before doing
// anything else.
var ArgumentWords = words(
	// commander
	`^error: unknown option '`,
	`^error: unknown command '`,
	`^error: too many arguments`,
	`^error: missing required argument '`,
	`^error: required option '`,
	`^error: option '[^']+' argument `,
	// clap
	`^error: unexpected argument '`,
	`^error: unrecognized subcommand '`,
	`^error: invalid value '[^']*' for '`,
	`^error: a value is required for '`,
	`^error: the argument '[^']+' cannot be used with`,
	// yargs
	`^unknown arguments?: `,
	`^missing required arguments?: `,
	`^not enough non-option arguments`,
	// argparse
	`^[\w.-]+: error: unrecognized arguments: `,
	`^[\w.-]+: error: argument -`,
)

// RejectedArguments is the line of text (an agent's stderr) where its CLI
// rejected its arguments by words (ArgumentWords, then more), "" when no
// line does.
func RejectedArguments(text string, more ...*regexp.Regexp) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		for _, p := range append(ArgumentWords[:len(ArgumentWords):len(ArgumentWords)], more...) {
			if p.MatchString(lower) {
				return line
			}
		}
	}
	return ""
}

// words are exprs compiled, for the lists of words above.
func words(exprs ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(exprs))
	for i, e := range exprs {
		out[i] = regexp.MustCompile(e)
	}
	return out
}
