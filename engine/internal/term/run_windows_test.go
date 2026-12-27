// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakecli/script"
)

// awkwardArgs are arguments cmd.exe would parse again, were it to run an
// npm shim: a definition with & (a second command), %PATH% (expanded), ^
// and quotes, as `claude mcp add-json` takes one.
var awkwardArgs = []string{
	"mcp", "add-json", "-s", "user", "srv",
	`{"type":"http","url":"https://x.example/mcp?a=1&echo INJECTED&b=2","headers":{"k":"%PATH% ^ \"q\""}}`,
	"a b", `C:\t&x\"`,
}

// A CLI installed by npm (its .cmd shim) runs as the program it stands
// for, never through cmd.exe: Run gives it its arguments as they are, and
// Version reads its version, and the shim itself never runs.
func TestRunNPMShim(t *testing.T) {
	prefix := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args")
	shim := script.WriteNPM(t, prefix, "fakecli", script.Spec{
		Args:  argsFile,
		Cases: []script.Case{{Prefix: []string{"--version"}, Spec: script.Spec{Stdout: "fakecli 1.2.3\n"}}},
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := term.Run(ctx, term.Spec{Path: shim, Args: awkwardArgs}, nil, nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"); !slices.Equal(got, awkwardArgs) {
		t.Fatalf("arguments %q, want %q", got, awkwardArgs)
	}
	v, err := term.Version(ctx, shim, nil)
	if err != nil || strings.TrimSpace(v) != "fakecli 1.2.3" {
		t.Fatalf("version %q, %v", v, err)
	}
	if found := term.FindIn([]string{prefix}, "fakecli"); !strings.EqualFold(found, shim) {
		t.Fatalf("found %q, want the shim %q", found, shim)
	}
	if _, err := os.Stat(script.NPMShimMark(shim)); !os.IsNotExist(err) {
		t.Fatalf("cmd.exe ran the shim (%v)", err)
	}
}

// A .cmd that is no npm shim is not started: Run fails before anything
// runs, with term.ErrNotProgram.
func TestRunBatchFile(t *testing.T) {
	bat := filepath.Join(t.TempDir(), "tool.cmd")
	ran := bat + ".ran"
	if err := os.WriteFile(bat, []byte("@ECHO ran>\""+ran+"\"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := term.Run(context.Background(), term.Spec{Path: bat}, nil, nil)
	if _, ok := errors.AsType[*term.NotStartedError](err); !ok || !errors.Is(err, term.ErrNotProgram) {
		t.Fatalf("run: %v, want not started: not a program", err)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Fatalf("the batch file ran (%v)", err)
	}
}
