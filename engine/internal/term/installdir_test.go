// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"koecode.ai/engine/internal/testguard"
)

// An agent's CLI that is not on PATH is found where its official installer
// puts it, under the home of the user's environment, and only the agent's
// own: another program of that folder is not looked for there.
func TestLookPathInTheInstallersFolder(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home, "PATH=/usr/bin:/bin", "ENV="}
	want := map[string]string{"claude": ".local/bin", "codex": ".local/bin", "opencode": ".opencode/bin"}
	ext := ""
	if runtime.GOOS == "windows" {
		local := filepath.Join(home, "local")
		env = append(os.Environ(), "USERPROFILE="+home, "LOCALAPPDATA="+local)
		want["codex"] = "local/Programs/OpenAI/Codex/bin"
		ext = ".EXE" // as PATHEXT spells it
	}
	put := func(dir, name string) string {
		exe := filepath.Join(home, filepath.FromSlash(dir), name+ext)
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return exe
	}
	for name, dir := range want {
		exe := put(dir, name)
		if got, path := LookPath(context.Background(), "/bin/sh", name, env); got != exe || path != "" {
			t.Errorf("LookPath(%s) = %q, PATH %q; want %q and no PATH", name, got, path, exe)
		}
	}
	put(".local/bin", "koe-other-cli")
	if got, _ := LookPath(context.Background(), "/bin/sh", "koe-other-cli", env); got != "" {
		t.Errorf("a program with no installer's folder was found at %q", got)
	}
}

// Every name of the list is an agent's CLI the tests are guarded against.
func TestInstallDirsNameAgents(t *testing.T) {
	for name := range installDirs {
		if !slices.Contains(testguard.Agents, name) {
			t.Errorf("%s is no agent's CLI", name)
		}
	}
}
