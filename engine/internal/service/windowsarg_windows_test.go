// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// windowsArg is syscall.EscapeArg, which builds only here.
func TestWindowsArgIsEscapeArg(t *testing.T) {
	for _, c := range windowsArgCases {
		if got, want := windowsArg(c.in), syscall.EscapeArg(c.in); got != want {
			t.Errorf("windowsArg(%q) = %s, syscall.EscapeArg = %s", c.in, got, want)
		}
	}
}

// windowsWords splits a command line as a Go program started with it
// reads its arguments: the test binary, started with each line, says what
// it read.
func TestWindowsWordsIsGoArgs(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range windowsWordsCases {
		cmd := exec.Command(exe)
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(exe) + " " + c.line}
		cmd.Env = platform.ReplaceEnv(os.Environ(), envPrintArgs+"=1")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", c.line, err)
		}
		var args []string
		if err := json.Unmarshal(out, &args); err != nil {
			t.Fatalf("%s: %v: %s", c.line, err, out)
		}
		if got := windowsWords(c.line); !slices.Equal(got, args) {
			t.Errorf("windowsWords(%s) = %q, Go reads %q", c.line, got, args)
		}
	}
}
