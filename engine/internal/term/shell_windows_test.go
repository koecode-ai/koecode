// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// A bare word is one Git Bash and PowerShell both pass to a program as it
// is: none that needs quoting, and none PowerShell splits (a word that
// starts with - and holds . or :) or drops (-- alone, in Windows
// PowerShell 5.1).
func TestBareWord(t *testing.T) {
	for w, want := range map[string]bool{
		"koecode.exe": true, "statusline": true, "--url": true, "--echo": true,
		"http://127.0.0.1:1234/hook/a-b_C": true, "a=b+c": true,
		"": false, "--": false, "-Dfoo.bar": false, "--url:x": false, "-x.y": false,
		"a b": false, "it's": false, "$x": false, "a&b": false, `C:\x`: false,
	} {
		if got := bareWord(w); got != want {
			t.Errorf("bareWord(%q) = %v, want %v", w, got, want)
		}
	}
}

// A CLI the engine runs itself gets the user's PATH, from the registry, in
// place of the one it was given under any spelling of its name (Path), its
// own folder first, and what the caller sets: one variable per name, as
// Windows compares them.
func TestCLIEnv(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "claude.cmd")
	base := []string{`Path=C:\koecode-test-nowhere`, "SystemRoot=" + os.Getenv("SystemRoot"), "home=base"}
	env := CLIEnv(context.Background(), "", exe, base, "HOME=caller")
	count := func(name string) int {
		n := 0
		for _, kv := range env {
			if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, name) {
				n++
			}
		}
		return n
	}
	if count("PATH") != 1 || count("HOME") != 1 {
		t.Fatalf("env %q: want PATH and HOME once each", env)
	}
	dirs := strings.Split(platform.EnvValue(env, "PATH"), ";")
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if !strings.EqualFold(dirs[0], filepath.Dir(exe)) || slices.Contains(dirs, `C:\koecode-test-nowhere`) ||
		!slices.ContainsFunc(dirs, func(d string) bool { return strings.EqualFold(filepath.Clean(d), system) }) {
		t.Fatalf("PATH %q: want the CLI's folder first, then the user's PATH (with %s)", dirs, system)
	}
	if got := platform.EnvValue(env, "HOME"); got != "caller" {
		t.Fatalf("HOME %q, want the caller's", got)
	}
}

// Each shell the session's terminal can run (platform.UserShell) reads back
// a dropped path as it is, whatever its folder is called.
func TestDroppedPath(t *testing.T) {
	for _, path := range []string{`C:\a\b-c_1.png`, `C:\Users\Ana Gil\x.png`, `C:\it's (1) & co\é.png`, "C:\\$HOME `x`\\é.png", `\\server\ana\x.png`} {
		t.Run("PowerShell "+path, func(t *testing.T) { powerShellReads(t, path) })
		t.Run("bash "+path, func(t *testing.T) { bashReads(t, path) })
	}
	// No spelling serves both shells: PowerShell's, the usual one.
	for _, path := range []string{"C:\\$HOME `x` it's\\é.png", "C:\\$HOME it’s “x”\\é.png"} {
		t.Run("PowerShell "+path, func(t *testing.T) { powerShellReads(t, path) })
	}
}

func powerShellReads(t *testing.T, path string) {
	spec := CommandLine("[Console]::OutputEncoding=[Text.Encoding]::UTF8; Write-Output " + droppedPath(path))
	out, err := exec.Command(spec.Path, spec.Args...).Output()
	if got := strings.TrimSpace(string(out)); err != nil || got != path {
		t.Errorf("%s read as %q (%v)", droppedPath(path), got, err)
	}
}

func bashReads(t *testing.T, path string) {
	bash := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
	if !platform.FileExists(bash) {
		t.Skip("Git Bash is not installed")
	}
	cmd := exec.Command(bash, "--noprofile", "--norc", "-s")
	cmd.Stdin = strings.NewReader("printf %s " + droppedPath(path) + "\n")
	out, err := cmd.Output()
	if err != nil || string(out) != path {
		t.Errorf("%s read as %q (%v)", droppedPath(path), out, err)
	}
}
