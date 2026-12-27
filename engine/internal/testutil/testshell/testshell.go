// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package testshell is the shell the tests run a command line in, as a
// project's process or a session's shell runs one: bash or sh on Unix,
// the user's (PowerShell) on Windows, with what each line says there.
package testshell

import (
	"os"
	"runtime"

	"koecode.ai/enginetest"
)

// Path is the shell: bash where there is one, as /bin/sh is dash on Debian,
// and an interactive dash given -c does not end on Ctrl+C (it goes back to
// its prompt), so a stop waits for its timeout. On Windows it is "", the
// user's: PowerShell (term.LoginShell).
func Path() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	if _, err := os.Stat("/bin/bash"); err == nil {
		return "/bin/bash"
	}
	return "/bin/sh"
}

// Line is the command line unix on Unix (bash or sh) and windows on
// Windows (PowerShell).
func Line(unix, windows string) string {
	if runtime.GOOS == "windows" {
		return windows
	}
	return unix
}

// Run is the command line that runs the program at exe and waits for it.
func Run(exe string) string { return Line("'"+exe+"'", "& '"+exe+"'") }

// Background is the command line that starts the program at exe and does
// not wait for it.
func Background(exe string) string {
	return Line("'"+exe+"' &", "Start-Process -NoNewWindow '"+exe+"'")
}

// Env is the environment of a shell in home with a prompt of its own and
// no startup file: the home, and on Windows what every program there needs
// (enginetest.HomeEnv: without SystemRoot, PowerShell does not know a
// console program from a window's and does not wait for it); the PATH.
func Env(home string) []string {
	return append(enginetest.HomeEnv(home), "PATH="+os.Getenv("PATH"), "ENV=", "PS1=$ ")
}
