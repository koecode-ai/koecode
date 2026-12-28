// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLookPath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "koe-lookpath-cli")
	env := append(os.Environ(), "PATH="+dir+":/usr/bin:/bin")
	// The login shell is a sh that does not read the system's profile:
	// Debian's /etc/profile sets its own PATH, which would hide dir.
	shell := filepath.Join(t.TempDir(), "login-sh")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\n[ \"$1\" = -l ] && shift\nexec /bin/sh \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := LookPath(context.Background(), shell, "koe-lookpath-cli", env); got != "" {
		t.Fatalf("found %q before it exists", got)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, path := LookPath(context.Background(), shell, "koe-lookpath-cli", env)
	if got != exe || !strings.Contains(path, dir) {
		t.Fatalf("LookPath = %q, PATH %q; want %q in %q", got, path, exe, dir)
	}
	// Not in the login shell's PATH but in the engine's: found, no PATH.
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	if got, path := LookPath(context.Background(), shell, "koe-lookpath-cli", []string{"PATH=/usr/bin:/bin"}); got != exe || path != "" {
		t.Fatalf("engine's PATH: %q, %q", got, path)
	}
}

// LoginEnv is the login shell's environment, with what its profile exports,
// and the profile reads nothing from stdin (it is /dev/null: a `read` there
// does not wait nor take a program's input); what the profile prints is not
// part of it.
func TestLoginEnv(t *testing.T) {
	home := t.TempDir()
	profile := "export KOE_LOGIN_ENV='from the profile'\nread swallowed\necho noise\nprintf 'odd\\000'\n"
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	env, err := LoginEnv(ctx, "/bin/sh", dir, []string{"HOME=" + home, "PATH=/usr/bin:/bin", "ENV=", "KOE_GIVEN=1"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "KOE_LOGIN_ENV=from the profile") || !slices.Contains(env, "KOE_GIVEN=1") {
		t.Fatalf("environment %q", env)
	}
	for _, kv := range env {
		if strings.Contains(kv, "noise") || strings.Contains(kv, "odd") {
			t.Fatalf("the profile's output in the environment: %q", kv)
		}
	}
}

// What AfterProfile sets is set after the profile: each pair exported as
// given (quotes included), names that are not names skipped, the folders
// put first in PATH; nothing at all when it sets nothing.
func TestAfterProfilePrelude(t *testing.T) {
	if got := (AfterProfile{}).prelude(); got != "" {
		t.Fatalf("prelude of nothing: %q", got)
	}
	after := AfterProfile{
		Env:         []string{"KOECODE_BUILD_DIR=/b/it's here", "TMPDIR=/t/", "1BAD=x", "BAD NAME=x", "NOEQUALS"},
		PathPrepend: []string{"/shim one", "/shim2"},
	}
	prelude := after.prelude()
	if strings.Contains(prelude, "BAD") || strings.Contains(prelude, "NOEQUALS") {
		t.Fatalf("invalid names exported: %q", prelude)
	}
	for _, sh := range []string{"/bin/sh", "/bin/zsh", "/bin/bash"} {
		if _, err := os.Stat(sh); err != nil {
			continue
		}
		cmd := exec.Command(sh, "-c", prelude+`printf '%s\n%s\n%s' "$KOECODE_BUILD_DIR" "$TMPDIR" "$PATH"`)
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		want := "/b/it's here\n/t/\n/shim one:/shim2:/usr/bin:/bin"
		if string(out) != want {
			t.Fatalf("%s:\n got %q\nwant %q", sh, out, want)
		}
	}
}

// UserCommand execs argv, every word reaching the program as one
// argument, byte for byte, after the profile's exports.
func TestUserCommand(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "print args")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nprintf '%s\\0' \"$KOE_AFTER\" \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	argv := []string{exe, "it's", "two words", "$HOME `x` \\ \"q\"", "line\nbreak", "-x"}
	spec := UserCommand("/bin/sh", argv, AfterProfile{Env: []string{"KOE_AFTER=set after"}})
	if spec.Path != "/bin/sh" || len(spec.Args) != 4 || spec.Args[0] != "-l" || spec.Args[1] != "-i" || spec.Args[2] != "-c" {
		t.Fatalf("spec %q %q", spec.Path, spec.Args)
	}
	if !strings.HasPrefix(spec.Args[3], "export KOE_AFTER='set after'; exec ") {
		t.Fatalf("line %q", spec.Args[3])
	}
	// -l -i would read the user's profile; the quoting is what is tested.
	out, err := exec.Command("/bin/sh", "-c", spec.Args[3]).Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if want := append([]string{"set after"}, argv[1:]...); !slices.Equal(got, want) {
		t.Fatalf("args =\n%q\nwant\n%q", got, want)
	}
}

// A shell reads back a dropped path as it is, whatever its folder is called.
func TestDroppedPath(t *testing.T) {
	for _, path := range []string{"/a/b-c_1.png", "/Application Support/x.png", "/it's \"$HOME\" & `x` (1) \\ñ;~*/é.png"} {
		out, err := exec.Command("/bin/sh", "-c", "printf %s "+droppedPath(path)).Output()
		if err != nil || string(out) != path {
			t.Errorf("%s read as %q (%v)", droppedPath(path), out, err)
		}
	}
}

func TestStartupTailLimit(t *testing.T) {
	terminal := startTerm(t, "printf '\033]0;title\007'; printf '%0300d' 0")
	if code := terminal.ExitCode(); code != 0 {
		t.Fatal(code)
	}
	got := terminal.StartupTail(Spec{Env: []string{}})
	if !slices.Equal(got, []string{strings.Repeat("0", 256)}) {
		t.Fatalf("tail %q", got)
	}
}

func TestStartupTail(t *testing.T) {
	dir := t.TempDir()
	shell := filepath.Join(dir, "login-shell")
	const script = `#!/bin/sh
echo old
echo "unknown option '--plugin-dir'"
echo 'Copilot 1.0.129 SHLVL=1'
printf '\033[31mfailed\033[0m %s\n' "$TOKEN"
echo '--token=argument-private'
echo 'separate-private'
exit 23
`
	if err := os.WriteFile(shell, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	spec := UserCommand(shell, []string{"fake", "--plugin-dir", "separate-private", "--token=argument-private"}, AfterProfile{})
	spec.Env = []string{"HOME=" + dir, "TOKEN=environment-private", "SHLVL=1"}
	spec.Cols, spec.Rows = 12, 3
	terminal, err := StartTerminal(SlotAgent, spec, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	if code := terminal.ExitCode(); code != 23 {
		t.Fatalf("profile exit %d", code)
	}
	want := []string{"unknown option '--plugin-dir'", "Copilot 1.0.129 [redacted]", "failed [redacted]", "--token=[redacted]", "[redacted]"}
	if got := terminal.StartupTail(spec); !slices.Equal(got, want) {
		t.Fatalf("tail %q, want %q", got, want)
	}
}
