// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The argument errors of the parsers agents' CLIs are built on are found
// on their own line, whatever comes around it; an agent's other errors,
// its service's among them, are not.
func TestRejectedArguments(t *testing.T) {
	for text, want := range map[string]string{
		"error: unknown option '--name'\n":                                         "error: unknown option '--name'",
		"sh: can't access tty\nerror: option '--model <model>' argument missing\n": "error: option '--model <model>' argument missing",
		"error: unexpected argument '--foo' found\n\n  tip: …":                     "error: unexpected argument '--foo' found",
		"Unknown argument: port":                                                   "Unknown argument: port",
		"agent: error: unrecognized arguments: --acp":                              "agent: error: unrecognized arguments: --acp",
		"API Error: 529 overloaded":                                                "",
		"Segmentation fault":                                                       "",
		"the build failed: error: unknown option '--x' in Makefile":                "",
	} {
		if got := RejectedArguments(text); got != want {
			t.Errorf("RejectedArguments(%q) = %q, want %q", text, got, want)
		}
	}
}

// An exec error is the agent not installed when its binary is not there,
// cannot run when the system refuses it; an error of the start that is
// not of executing the binary, or of a working folder that is not there,
// stays as it is.
func TestExecError(t *testing.T) {
	dir := t.TempDir()
	noexec := filepath.Join(dir, "noexec")
	if err := os.WriteFile(noexec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	start := func(path string) error {
		// os.StartProcess on Windows takes exactly the three standard files.
		_, err := os.StartProcess(path, []string{path}, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
		return err
	}
	missing := start(filepath.Join(dir, "missing"))
	if err := ExecError("A", "", missing); !errors.Is(err, ErrAgentNotInstalled) || errors.Is(err, ErrCannotRun) {
		t.Errorf("missing: %v", err)
	}
	var cr *CannotRunError
	if err := ExecError("A", dir, start(noexec)); !errors.As(err, &cr) || cr.Agent != "A" || !errors.Is(err, ErrCannotRun) {
		t.Errorf("not executable: %v", err)
	}
	if err := ExecError("A", filepath.Join(dir, "gone"), missing); err != missing {
		t.Errorf("working folder not there: %v", err)
	}
	other := &os.PathError{Op: "open", Path: noexec, Err: os.ErrPermission}
	if err := ExecError("A", "", other); err != other {
		t.Errorf("not an exec error: %v", err)
	}
}
