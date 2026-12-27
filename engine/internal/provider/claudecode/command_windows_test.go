// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// On Windows no shell line carries the user's PATH: the start puts it in
// the environment, with the engine's folder first, which the settings'
// command lines need to find koecode.exe by its name. The agent's spec
// and the queries' commands keep it.
func TestEngineFolderFirstOnTheCLIsPath(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(t.TempDir(), "Ana María", "con espacios")
	cmd := BuildCommand(CommandConfig{Executable: exe, EnginePath: engine, Cwd: t.TempDir()})
	started, err := cmd.Spec("agent").Cmd()
	if err != nil {
		t.Fatal(err)
	}
	path := platform.EnvValue(started.Env, "PATH")
	if first, _, _ := strings.Cut(path, ";"); first != engine {
		t.Fatalf("the CLI's PATH starts with %q, want the engine's folder %q (PATH %q)", first, engine, path)
	}
	if started.Path != exe {
		t.Fatalf("the CLI is %q, want %q", started.Path, exe)
	}

	query, err := cliCmd(UsageQueryOptions{Executable: exe}, t.TempDir(), []string{"--version"})
	if err != nil {
		t.Fatal(err)
	}
	if query.Path != exe || platform.EnvValue(query.Env, "PATH") == "" {
		t.Fatalf("the query's command %q with PATH %q", query.Path, platform.EnvValue(query.Env, "PATH"))
	}
}
