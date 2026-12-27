// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
)

// ErrNotProgram is the error of a file the engine does not start as a
// program: on Windows, a batch file (.bat, or a .cmd that is no npm shim),
// a PowerShell script, a file of no program's extension, or a shim whose
// program cannot be found (launch). LookPath does not find one, so a CLI
// that is only that counts as not installed; one named by its path cannot
// run. An npm shim of a JavaScript bin with no node on PATH is found: the
// CLI is installed, and it cannot run until node is there.
var ErrNotProgram = errors.New("term: not a program the engine starts")

// NotStartedError is Run's error for a program that did not start: the
// spec's (Cmd: not found, ErrNotProgram) or the system's (an *fs.PathError
// of the start). Err tells why.
type NotStartedError struct {
	Err error
}

func (e *NotStartedError) Error() string { return e.Err.Error() }

func (e *NotStartedError) Unwrap() error { return e.Err }

// outputDrain is how long Run reads a program's output once the program
// exited: what the program wrote is read by then, and a process that left
// its tree (one that started a session of its own, on Unix) and keeps the
// output open holds Run no longer.
const outputDrain = 500 * time.Millisecond

// Run is the one way the engine runs a program it found (a CLI of the
// user's, git) to its end, without a terminal: spec as every start takes
// it (Cmd: on Windows the program the launch rule decides, an npm shim's
// own program and never cmd.exe), in a tree of its own (platform.StartTree)
// that the end of ctx kills, with what it started; its stdin is the null
// device, and its stdout and stderr go to stdout and stderr (nil discards
// them). What is left of its tree when it exits is killed.
//
// The error is nil when it exited with 0; an *exec.ExitError when it
// exited with another status; a *NotStartedError when it did not start;
// ctx's error, when ctx ended first.
func Run(ctx context.Context, spec Spec, stdout, stderr io.Writer) error {
	cmd, err := spec.Cmd()
	if err != nil {
		return &NotStartedError{Err: err}
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, stdout, stderr
	cmd.WaitDelay = outputDrain
	tree, err := platform.StartTree(cmd, platform.TreeSpec{}, nil)
	if err != nil {
		return &NotStartedError{Err: err}
	}
	stop := context.AfterFunc(ctx, tree.Kill)
	err = cmd.Wait()
	stop()
	tree.Kill()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// Version is what the program exe says of its version: its stdout for
// `exe --version`, run with env (nil is the engine's) in the system's
// temporary folder (Run). It is the one way the engine asks a CLI its
// version. A program that exits with an error fails with the first line
// of its stderr; one that did not start, with a *NotStartedError; ctx's
// end, with ctx's error.
func Version(ctx context.Context, exe string, env []string) (string, error) {
	var stdout, stderr bytes.Buffer
	err := Run(ctx, Spec{Path: exe, Args: []string{"--version"}, Dir: os.TempDir(), Env: env}, &stdout, &stderr)
	if err != nil {
		if line, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); line != "" && ctx.Err() == nil {
			return stdout.String(), fmt.Errorf("%w: %s", err, strings.TrimSpace(line))
		}
		return stdout.String(), err
	}
	return stdout.String(), nil
}
