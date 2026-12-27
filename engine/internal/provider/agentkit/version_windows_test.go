// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/fakecli/script"
)

// Codex and OpenCode installed by npm are their .cmd shims: the version
// check runs the program a shim stands for, never cmd.exe, and the CLI
// found is the shim, which a session starts the same way.
func TestVersionGateNPMShim(t *testing.T) {
	shim := script.WriteNPM(t, t.TempDir(), "agentcli", script.Spec{Stdout: "agentcli 0.175.0\n"})
	notFound := errors.New("not found")
	p := NewServerProvider(ServerOptions{Executable: shim}, "agentcli", 0, notFound)
	g := NewVersionGate(p, "Agent", "0.170.0", "npm i -g agentcli", nil)
	exe, err := g.Check(context.Background())
	if err != nil || !strings.EqualFold(exe, shim) {
		t.Fatalf("check: %q, %v", exe, err)
	}
	if _, err := os.Stat(script.NPMShimMark(shim)); !os.IsNotExist(err) {
		t.Fatalf("cmd.exe ran the shim (%v)", err)
	}

	old := script.WriteNPM(t, t.TempDir(), "agentcli", script.Spec{Stdout: "agentcli 0.160.0\n"})
	g = NewVersionGate(NewServerProvider(ServerOptions{Executable: old}, "agentcli", 0, notFound), "Agent", "0.170.0", "", nil)
	var verr *VersionError
	if _, err := g.Check(context.Background()); !errors.As(err, &verr) || verr.Found != "0.160.0" {
		t.Fatalf("an old CLI: %v, want too old", err)
	}
}
