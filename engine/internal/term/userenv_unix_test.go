// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// rcShell is a shell as zsh is: a login shell reads the profile
// (~/.fakeprofile), an interactive one the rc file (~/.fakerc), where most
// installers put their folder on PATH. Each run adds a line to ~/runs.
type rcShell struct {
	shell, home string
	env         []string
}

func newRCShell(t *testing.T) rcShell {
	t.Helper()
	home := t.TempDir()
	shell := filepath.Join(t.TempDir(), "zsh")
	script := `#!/bin/sh
echo run >> "$HOME/runs"
login= inter= cmd=
while [ $# -gt 0 ]; do
  case "$1" in
    -l) login=1 ;;
    -i) inter=1 ;;
    -c) shift; cmd=$1 ;;
  esac
  shift
done
[ -n "$login" ] && [ -f "$HOME/.fakeprofile" ] && . "$HOME/.fakeprofile"
[ -n "$inter" ] && [ -f "$HOME/.fakerc" ] && . "$HOME/.fakerc"
eval "$cmd"
`
	if err := os.WriteFile(shell, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return rcShell{shell: shell, home: home, env: []string{"HOME=" + home, "PATH=/usr/bin:/bin", "ENV="}}
}

func (s rcShell) write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.home, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// install puts an executable name in the home's folder dir and returns
// its path.
func (s rcShell) install(t *testing.T, dir, name string) string {
	t.Helper()
	d := filepath.Join(s.home, dir)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(d, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func (s rcShell) runs(t *testing.T) int {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.home, "runs"))
	return strings.Count(string(b), "run\n")
}

// A CLI whose folder only the rc file puts on PATH (OpenCode's
// ~/.opencode/bin in ~/.zshrc) is found, whatever the rc file prints
// around it; and the environment is read once: a second lookup that finds
// starts no shell.
func TestLookPathReadsTheRCFile(t *testing.T) {
	s := newRCShell(t)
	s.write(t, ".fakerc", "echo 'Welcome!'; printf 'odd\\000=x\\000'\nexport PATH=\"$HOME/.opencode/bin:$PATH\"\n")
	exe := s.install(t, ".opencode/bin", "koe-rc-cli")
	ctx := context.Background()
	got, path := LookPath(ctx, s.shell, "koe-rc-cli", s.env)
	if got != exe || !strings.HasPrefix(path, filepath.Join(s.home, ".opencode/bin")+":") {
		t.Fatalf("LookPath = %q, PATH %q; want %q", got, path, exe)
	}
	runs := s.runs(t)
	if got, _ := LookPath(ctx, s.shell, "koe-rc-cli", s.env); got != exe || s.runs(t) != runs {
		t.Fatalf("second lookup: %q, %d shells after %d", got, s.runs(t), runs)
	}
	env := UserEnv(ctx, s.shell, s.env)
	for _, kv := range env {
		if strings.Contains(kv, "Welcome") || strings.Contains(kv, "odd") {
			t.Fatalf("the rc file's output in the environment: %q", kv)
		}
	}
	if s.runs(t) != runs {
		t.Fatal("UserEnv read the environment again")
	}
}

// An rc file that hangs costs the timeout: the login shell's PATH, which
// is not interactive, is used then, and what the rc file started is ended.
func TestLookPathWhenTheRCFileHangs(t *testing.T) {
	defer func(d time.Duration) { interactiveTimeout = d }(interactiveTimeout)
	interactiveTimeout = 500 * time.Millisecond
	s := newRCShell(t)
	s.write(t, ".fakeprofile", "export PATH=\"$HOME/profile/bin:$PATH\"\n")
	s.write(t, ".fakerc", "sleep 30\n")
	exe := s.install(t, "profile/bin", "koe-hang-cli")
	start := time.Now()
	got, _ := LookPath(context.Background(), s.shell, "koe-hang-cli", s.env)
	if got != exe {
		t.Fatalf("LookPath = %q, want %q", got, exe)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
}

// A miss is not kept: once the CLI is installed and its installer added
// its folder to the rc file, the next lookup finds it without a restart.
func TestLookPathAfterTheInstallerEditsTheRCFile(t *testing.T) {
	s := newRCShell(t)
	s.write(t, ".fakerc", "true\n")
	ctx := context.Background()
	if got, _ := LookPath(ctx, s.shell, "koe-later-cli", s.env); got != "" {
		t.Fatalf("found %q before it is installed", got)
	}
	exe := s.install(t, ".later/bin", "koe-later-cli")
	s.write(t, ".fakerc", "export PATH=\"$HOME/.later/bin:$PATH\"\n")
	if got, _ := LookPath(ctx, s.shell, "koe-later-cli", s.env); got != exe {
		t.Fatalf("LookPath = %q, want %q", got, exe)
	}
}

// Sessions that start their agent with LoginEnv get the PATH the
// catalogue found it in.
func TestLoginEnvHasTheRCFilesPath(t *testing.T) {
	s := newRCShell(t)
	s.write(t, ".fakerc", "export PATH=\"$HOME/.opencode/bin:$PATH\"\n")
	s.install(t, ".opencode/bin", "koe-rc-cli")
	ctx := context.Background()
	_, path := LookPath(ctx, s.shell, "koe-rc-cli", s.env)
	env, err := LoginEnv(ctx, s.shell, t.TempDir(), s.env)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := lookIn("koe-rc-cli", env); got == "" || !strings.Contains(path, ".opencode/bin") {
		t.Fatalf("LoginEnv's PATH misses the rc file's folder: %q (catalogue: %q)", env, path)
	}
}

// A CLI the engine runs itself gets the user's environment, its shell
// started with base (the profile's PATH and variables), with the CLI's own
// folder first on its PATH and what the caller sets over it: each name
// once.
func TestCLIEnv(t *testing.T) {
	s := newRCShell(t)
	s.write(t, ".fakeprofile", "export PATH=\"$HOME/tools:$PATH\"\nexport KOECODE_TEST_SET=profile\n")
	exe := filepath.Join(t.TempDir(), "claude")
	env := CLIEnv(context.Background(), s.shell, exe, s.env, "KOECODE_TEST_SET=caller")
	count := func(name string) int {
		n := 0
		for _, kv := range env {
			if strings.HasPrefix(kv, name+"=") {
				n++
			}
		}
		return n
	}
	if count("PATH") != 1 || count("KOECODE_TEST_SET") != 1 {
		t.Fatalf("env %q: want PATH and KOECODE_TEST_SET once each", env)
	}
	want := filepath.Dir(exe) + ":" + filepath.Join(s.home, "tools") + ":/usr/bin:/bin"
	if got := platform.EnvValue(env, "PATH"); got != want {
		t.Fatalf("PATH %q, want %q", got, want)
	}
	if got := platform.EnvValue(env, "KOECODE_TEST_SET"); got != "caller" {
		t.Fatalf("KOECODE_TEST_SET %q, want the caller's", got)
	}
}

// The user's PATH goes before the installer's folder, also once it was
// read: a CLI only in that folder starts no shell at each lookup, and one
// that appears on the PATH later is the one that counts.
func TestLookPathBeforeTheInstallersFolder(t *testing.T) {
	s := newRCShell(t)
	s.write(t, ".fakerc", "export PATH=\"$HOME/tools:$PATH\"\n")
	installed := s.install(t, ".local/bin", "claude")
	ctx := context.Background()
	for range 3 {
		if got, _ := LookPath(ctx, s.shell, "claude", s.env); got != installed {
			t.Fatalf("LookPath = %q, want %q", got, installed)
		}
	}
	if n := s.runs(t); n != 1 {
		t.Fatalf("%d shells for three lookups, want 1", n)
	}
	onPath := s.install(t, "tools", "claude")
	if got, _ := LookPath(ctx, s.shell, "claude", s.env); got != onPath {
		t.Fatalf("LookPath = %q, want the PATH's %q", got, onPath)
	}
}

// An rc file that takes too long the first time leaves the PATH of the shell
// that does not read it. A copy in the installer's folder is used meanwhile,
// and does not stop the environment from being read again: once the rc file
// answers, the CLI it puts on the PATH counts, and no more shells start.
func TestLookPathInstalledUntilTheRCFileAnswers(t *testing.T) {
	defer func(d time.Duration) { interactiveTimeout = d }(interactiveTimeout)
	interactiveTimeout = 500 * time.Millisecond
	s := newRCShell(t)
	s.write(t, ".fakerc", "sleep 30\n")
	installed := s.install(t, ".local/bin", "claude")
	ctx := context.Background()
	if got := Find(ctx, s.shell, "claude", s.env); got != (Found{Exe: installed, Installer: true}) {
		t.Fatalf("Find = %+v, want the installer's %q", got, installed)
	}
	onPath := s.install(t, "tools", "claude")
	s.write(t, ".fakerc", "export PATH=\"$HOME/tools:$PATH\"\n")
	interactiveTimeout = 5 * time.Second
	if got := Find(ctx, s.shell, "claude", s.env); got.Exe != onPath || got.LoginPath == "" || got.Installer {
		t.Fatalf("Find = %+v, want the PATH's %q", got, onPath)
	}
	runs := s.runs(t)
	if got := Find(ctx, s.shell, "claude", s.env); got.Exe != onPath || s.runs(t) != runs {
		t.Fatalf("Find = %+v, %d shells after %d", got, s.runs(t), runs)
	}
}
