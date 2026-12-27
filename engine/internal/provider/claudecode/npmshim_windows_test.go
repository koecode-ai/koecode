// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"os"
	"strings"
	"testing"

	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

// Claude Code installed by npm is claude.cmd, its shim: the provider
// reads its version and offers it, and a plan agent finds it on the PATH
// it is given and checks it, each one running the program the shim stands
// for, never cmd.exe.
func TestNPMInstalledCLI(t *testing.T) {
	prefix := t.TempDir()
	shim := fakecli.WriteNPM(t, prefix, "claude", fakecli.Spec{Stdout: MinVersion.String() + " (Claude Code)\n"})

	p := New(Options{Home: t.TempDir(), Executable: shim})
	if v, err := p.checkCLI(context.Background()); err != nil || v != MinVersion {
		t.Fatalf("check: %v, %v", v, err)
	}

	r := NewPrintRunner(PrintOptions{Executable: "claude"})
	job := printJob(t)
	job.PathPrepend = []string{prefix}
	exe, err := r.runnable(job)
	if err != nil || !strings.EqualFold(exe, shim) {
		t.Fatalf("runnable: %q, %v, want the shim %q", exe, err, shim)
	}
	if _, err := os.Stat(fakecli.NPMShimMark(shim)); !os.IsNotExist(err) {
		t.Fatalf("cmd.exe ran the shim (%v)", err)
	}
}
