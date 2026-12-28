// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"errors"
	"strings"

	"koecode.ai/engine/internal/platform"
)

// UserCommand is a PTY spec running argv as the user's terminal would run
// it: through their login shell, interactive, which gives the program the
// user's PATH and what their profile exports, and then after:
// `$SHELL -l -i -c '<after> exec <argv, each word quoted>'`. exec makes the
// shell's pid the program's own, so signals reach it. It is the one way the
// engine launches a CLI for the user. shell empty is the user's
// (platform.UserShell). The caller sets the rest of the spec (Dir, Env,
// size, label).
func UserCommand(shell string, argv []string, after AfterProfile) Spec {
	quoted := make([]string, len(argv))
	for i, w := range argv {
		quoted[i] = SingleQuote(w)
	}
	spec := LoginShell(shell, after.prelude()+"exec "+strings.Join(quoted, " "))
	spec.user = &after
	spec.userArgs = argv
	if len(argv) > 0 {
		spec.Program = argv[0]
	}
	return spec
}

// prelude is the shell statements that set a: an `export NAME=value` per
// Env pair and PathPrepend put first in PATH, one `export` per statement,
// which zsh, bash and fish all take. Empty when a sets nothing.
func (a AfterProfile) prelude() string {
	var b strings.Builder
	for _, kv := range a.Env {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || !validEnvName(name) {
			continue
		}
		b.WriteString("export " + name + "=" + SingleQuote(value) + "; ")
	}
	if len(a.PathPrepend) > 0 {
		quoted := make([]string, 0, len(a.PathPrepend))
		for _, d := range a.PathPrepend {
			quoted = append(quoted, SingleQuote(d))
		}
		b.WriteString("export PATH=" + strings.Join(quoted, ":") + `:"$PATH"; `)
	}
	return b.String()
}

// LoginShell is a PTY spec running the login shell, interactive: `$SHELL -l
// -i`, or `$SHELL -l -i -c line` when line is not empty. It is for what is a
// shell line by definition (a project's process, the session's terminal); a
// program goes through UserCommand. shell empty is the user's
// (platform.UserShell). The caller sets the rest of the spec (Dir, Env, size,
// label).
func LoginShell(shell, line string) Spec {
	if shell == "" {
		shell = platform.UserShell()
	}
	args := []string{"-l", "-i"}
	if line != "" {
		args = append(args, "-c", line)
	}
	return Spec{Path: shell, Args: args, user: &AfterProfile{}}
}

// CommandLine is a spec running line with the POSIX shell, `/bin/sh -c
// line`, with no profile: for a command line given whole by a program
// whose environment is set already (an ACP agent's terminal/create with
// no args, Claude Code's statusLine and command hooks, as the CLI runs
// them). The caller sets the rest of the spec (Dir, Env, label).
func CommandLine(line string) Spec {
	return Spec{Path: "/bin/sh", Args: []string{"-c", line}}
}

// QuotesAnyWord: QuotedLine takes any word (it quotes it).
const QuotesAnyWord = true

// CommandWord is how a command line names the program at path: its path
// itself, which QuotedLine quotes; no folder needs to be on PATH ("").
func CommandWord(path string) (word, pathDir string) { return path, "" }

// QuotedLine is the text of a command line that CommandLine's shell runs
// as argv, each word as given: every word single-quoted.
func QuotedLine(argv []string) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("term: an empty command line")
	}
	quoted := make([]string, len(argv))
	for i, w := range argv {
		quoted[i] = SingleQuote(w)
	}
	return strings.Join(quoted, " "), nil
}

// prepareSpec has nothing to do on Unix: the login shell gives a program
// the user's environment, and the kernel finds it.
func prepareSpec(*Spec) error { return nil }

// droppedPath is path as terminals write a dropped file: a backslash before
// each character a shell may take for something else. Agents undo it as they
// do a drag's.
func droppedPath(path string) string {
	var b strings.Builder
	for _, r := range path {
		if !plainPath(r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
