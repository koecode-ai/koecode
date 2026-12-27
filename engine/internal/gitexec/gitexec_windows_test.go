// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package gitexec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/term"
)

// A git that is a batch file (a git.cmd, not npm's shim of a program) is
// not run: cmd.exe would parse a commit message's or a path's &, % and
// quotes again. It is refused by the rule of every program the engine
// starts (term.Spec.Cmd: not a program), before anything starts, and git
// is unavailable.
func TestGitBatchFileIsNotRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "git.cmd")
	if err := os.WriteFile(path, []byte("@ECHO off\r\nECHO ran>>\"%~f0.ran\"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := New(Options{LookPath: func() (string, error) { return path, nil }})
	_, err := r.Run(context.Background(), Write, t.TempDir(), 0, nil, "commit", "-m", "a & echo INJECTED")
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, term.ErrNotProgram) {
		t.Fatalf("run: %v, want git unavailable, not a program", err)
	}
	if _, err := os.Stat(path + ".ran"); !os.IsNotExist(err) {
		t.Fatalf("cmd.exe ran git.cmd (%v)", err)
	}
	if n := r.Started(); n != 0 {
		t.Fatalf("%d git started", n)
	}
}
