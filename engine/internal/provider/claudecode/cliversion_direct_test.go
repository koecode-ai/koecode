// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package claudecode

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
)

// rcShell is a login shell as zsh is, of the test's own (so the engine
// keeps an environment for it alone): a login shell reads ~/.fakeprofile
// and an interactive one ~/.fakerc, where most installers put their folder
// on PATH. Each run adds a line to ~/runs. The test's HOME is its home and
// its PATH the system's folders.
type rcShell struct {
	shell, home string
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
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("ENV", "")
	return rcShell{shell: shell, home: home}
}

func (s rcShell) write(t *testing.T, name, content string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(s.home, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func (s rcShell) runs(t *testing.T) int {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.home, "runs"))
	return strings.Count(string(b), "run\n")
}

// Once the engine keeps the user's environment, checking the CLI starts no
// shell: the CLI runs each time (its version cannot be read, so it is not
// kept) and the login shell not once more.
func TestCLIVersionStartsNoShell(t *testing.T) {
	s := newRCShell(t)
	exe, runs := fakeVersionCLI(t, "claude, some build")
	p := New(Options{Executable: exe, Shell: s.shell, Home: t.TempDir()})
	if info := p.Describe(t.Context()); info.Available {
		t.Fatalf("a CLI with no version is offered: %+v", info)
	}
	shells, before := s.runs(t), probes(t, runs)
	if shells == 0 {
		t.Fatal("the user's environment was not read")
	}
	const checks = 3
	for range checks {
		if info := p.Describe(t.Context()); info.Available {
			t.Fatalf("a CLI with no version is offered: %+v", info)
		}
	}
	if n := probes(t, runs) - before; n != checks {
		t.Fatalf("the CLI ran %d times in %d checks", n, checks)
	}
	if n := s.runs(t) - shells; n != 0 {
		t.Fatalf("%d shells started by %d checks of a CLI that is found", n, checks)
	}
}

// What the interactive login shell was there for still works: a CLI whose
// folder only the rc file puts on PATH is found, and one that needs a
// program of that PATH to start (an npm install of Claude Code is a script
// of `node`) answers its version.
func TestCLIVersionWithTheRCFilesPath(t *testing.T) {
	s := newRCShell(t)
	s.write(t, ".fakerc", "export PATH=\"$HOME/.npm/bin:$PATH\"\n", 0o600)
	s.write(t, ".npm/bin/koe-node", "#!/bin/sh\nexec /bin/sh \"$@\"\n", 0o755)
	s.write(t, ".npm/bin/koe-claude", "#!/usr/bin/env koe-node\necho '"+MinVersion.String()+" (Claude Code)'\n", 0o755)
	p := New(Options{Executable: "koe-claude", Shell: s.shell, Home: t.TempDir()})
	if info := p.Describe(t.Context()); !info.Available {
		t.Fatalf("not offered: %q %q", info.Unavailable, info.UnavailableText.Text)
	}
}

// A login shell that hangs after the environment was read neither hides an
// installed CLI nor makes its version check run out of time.
func TestCLIVersionWhenTheShellHangsLater(t *testing.T) {
	s := newRCShell(t)
	s.write(t, ".fakerc", "export PATH=\"$HOME/.local/bin:$PATH\"\n", 0o600)
	s.write(t, ".local/bin/koe-claude", "#!/bin/sh\necho '"+MinVersion.String()+" (Claude Code)'\n", 0o755)
	if env := term.UserEnv(t.Context(), s.shell, nil); env == nil {
		t.Fatal("the user's environment was not read")
	}
	s.write(t, ".fakerc", "sleep 30\n", 0o600)
	p := New(Options{Executable: "koe-claude", Shell: s.shell, Home: t.TempDir()})
	start := time.Now()
	info := p.Describe(t.Context())
	if !info.Available {
		t.Fatalf("not offered: %q %q", info.Unavailable, info.UnavailableText.Text)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("the check took %v", took)
	}
}

// Checks that arrive together share one run of the CLI: sixteen reads of an
// install whose version is not kept (it cannot be read) launch it once and
// take about one run, not sixteen in a row.
func TestCLIVersionConcurrentChecksShareOneRun(t *testing.T) {
	dir := t.TempDir()
	exe, runs := filepath.Join(dir, "claude"), filepath.Join(dir, "runs")
	const run = 500 * time.Millisecond
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho run >> '"+runs+"'\nsleep 0.5\necho 'claude, some build'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := New(Options{Executable: exe, Shell: "/bin/sh", Home: t.TempDir(), Logger: slog.New(slog.DiscardHandler)})
	// The engine keeps the user's environment from its start.
	term.UserEnv(t.Context(), "/bin/sh", nil)
	const readers = 16
	var wg sync.WaitGroup
	offered := make([]bool, readers)
	begin := make(chan struct{})
	for i := range readers {
		wg.Go(func() {
			<-begin
			offered[i] = p.Describe(t.Context()).Available
		})
	}
	start := time.Now()
	close(begin)
	wg.Wait()
	took := time.Since(start)
	if slices.Contains(offered, true) {
		t.Fatalf("a CLI with no version is offered: %v", offered)
	}
	if n := probes(t, runs); n != 1 {
		t.Fatalf("the CLI ran %d times for %d reads at once, want 1", n, readers)
	}
	if took > 4*run {
		t.Fatalf("%d reads at once took %v, about one run is %v", readers, took, run)
	}
}

// A CLI in the official installer's folder, which is not on the user's
// PATH, is offered, and everything that starts it runs that same file: a
// session, a plan agent and the models' query.
func TestCLIInTheInstallersFolder(t *testing.T) {
	s := newRCShell(t)
	exe := s.write(t, ".local/bin/claude", `#!/bin/sh
[ "$1" = --version ] && { echo '`+MinVersion.String()+` (Claude Code)'; exit; }
read -r request
echo '{"type":"control_response","response":{"response":{"models":[{"value":"opus"}]}}}'
`, 0o755)
	p := New(Options{Executable: DefaultExecutable, Shell: s.shell, Home: s.home})
	t.Cleanup(func() { _ = p.Close() })
	if info := p.Describe(t.Context()); !info.Available {
		t.Fatalf("not offered: %q %q", info.Unavailable, info.UnavailableText.Text)
	}
	session, err := p.Open(t.Context(), provider.SessionConfig{SessionID: "s1", Cwd: t.TempDir(), StateDir: t.TempDir()}, provider.AllowAll{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if program := session.Launch().Command.Program; program != exe {
		t.Errorf("a session runs %q, want %q", program, exe)
	}
	if got, err := NewPrintRunner(PrintOptions{Executable: DefaultExecutable, Shell: s.shell}).runnable(provider.PrintJob{}); err != nil || got != exe {
		t.Errorf("a plan agent runs %q (%v), want %q", got, err, exe)
	}
	if models, err := QueryModels(t.Context(), DefaultExecutable, s.shell, nil); err != nil || len(models) != 1 {
		t.Errorf("models %v (%v), want the CLI's one", models, err)
	}
}

// A CLI on the user's PATH is started by its name, which the login shell
// looks up at each start: a version switched after the engine read the
// environment (nvm), or one set for a folder (mise, direnv), is the one that
// runs, also with a copy in the installer's folder. What runs here has a name
// of its own: the guard lets no test start a bare «claude» (testguard).
func TestCLIOnThePathStartsByItsName(t *testing.T) {
	s := newRCShell(t)
	cli := func(file, model string) {
		s.write(t, file, `#!/bin/sh
[ "$1" = --version ] && { echo '`+MinVersion.String()+` (Claude Code)'; exit; }
read -r request
echo '{"type":"control_response","response":{"response":{"models":[{"value":"`+model+`"}]}}}'
`, 0o755)
	}
	const name = "koe-path-cli"
	cli("v1/"+name, "one")
	cli("v2/"+name, "two")
	cli("v1/claude", "one")
	cli(".local/bin/claude", "installer")
	s.write(t, ".fakerc", "export PATH=\"$HOME/v1:$PATH\"\n", 0o600)
	p := New(Options{Executable: DefaultExecutable, Shell: s.shell, Home: s.home})
	t.Cleanup(func() { _ = p.Close() })
	runs := func(want string) {
		t.Helper()
		if models, err := QueryModels(t.Context(), name, s.shell, nil); err != nil || len(models) != 1 || models[0].Value != want {
			t.Errorf("models %+v (%v), want %s", models, err, want)
		}
	}
	runs("one")
	s.write(t, ".fakerc", "export PATH=\"$HOME/v2:$PATH\"\n", 0o600)
	runs("two")
	session, err := p.Open(t.Context(), provider.SessionConfig{SessionID: "s1", Cwd: t.TempDir(), StateDir: t.TempDir()}, provider.AllowAll{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if program := session.Launch().Command.Program; program != DefaultExecutable {
		t.Errorf("a session runs %q, want %q", program, DefaultExecutable)
	}
}
