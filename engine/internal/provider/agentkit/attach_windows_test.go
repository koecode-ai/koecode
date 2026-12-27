// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakecli/script"
)

// An agent terminal whose TUI was installed by npm runs the program the
// shim stands for, decided by the engine, never the shim through cmd.exe:
// its arguments arrive as they are.
func TestAttachNPMShim(t *testing.T) {
	shim := script.WriteNPM(t, t.TempDir(), "agenttui", script.Spec{Stdout: "agenttui ran\n"})
	args := []string{"resume", "a&echo INJECTED&", "%PATH%"}
	l := Attach{Agent: "Agent", Argv: append([]string{shim}, args...), Dir: t.TempDir()}.Launch()
	if l.Command.Path == "" {
		t.Fatal("no agent terminal for an npm TUI")
	}
	i := slices.Index(l.Command.Args, "--")
	if i < 0 || i+1 >= len(l.Command.Args) {
		t.Fatalf("attach-agent args %q", l.Command.Args)
	}
	tui := l.Command.Args[i+1:]
	if strings.EqualFold(tui[0], shim) || !strings.EqualFold(tui[0][len(tui[0])-4:], ".exe") || !slices.Equal(tui[1:], args) {
		t.Fatalf("the TUI runs as %q, want the shim's program with %q", tui, args)
	}
	var out bytes.Buffer
	if err := term.Run(t.Context(), l.Command, &out, &out); err != nil || !strings.Contains(out.String(), "agenttui ran") {
		t.Fatalf("attach-agent: %v, %q", err, out.String())
	}
	if _, err := os.Stat(script.NPMShimMark(shim)); !os.IsNotExist(err) {
		t.Fatalf("cmd.exe ran the shim (%v)", err)
	}
}
