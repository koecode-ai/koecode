// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package launchrec records how the engine launches a program through the
// user's shell, for golden tests that must not see the launch change.
//
// A Recorder writes two scripts: a shell that records its own argv,
// environment and working folder and then runs its -c line with /bin/sh,
// and an executable that records the argv and environment it was finally
// given. A launch site is pointed at both (its shell and its executable);
// Check compares the two records with the files in testdata/golden:
//
//   - <name>.argv.golden is what the program finally gets (argv and the
//     environment it adds or drops). It must never change.
//   - <name>.spec.golden is how the shell was called (path, arguments,
//     folder, environment). It may change on purpose: rewrite it with
//     KOECODE_UPDATE_GOLDEN=1 and check that the argv file did not move.
package launchrec

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
)

// Recorder is a recording shell and executable in a folder of their own.
type Recorder struct {
	// Dir holds the scripts and their records.
	Dir string
	// Shell is the recording shell: give it to the launch site as its
	// login shell.
	Shell string
	// Exe is the recording executable: give it to the launch site as the
	// program it runs.
	Exe string
}

// New writes the recording scripts in a temporary folder. On Windows it
// skips the test: the launch it records goes through the user's POSIX
// login shell, and the scripts are shell scripts; Windows has neither, and
// launches a program by itself.
func New(t testing.TB) *Recorder {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a launch through a POSIX login shell, which Windows has not")
	}
	dir := t.TempDir()
	r := &Recorder{Dir: dir, Shell: filepath.Join(dir, "recshell"), Exe: filepath.Join(dir, "recexe")}
	q := quote(dir)
	shell := `#!/bin/sh
d=` + q + `
printf '%s\0' "$0" "$@" > "$d/shell.args"
env -0 > "$d/shell.env"
pwd -P > "$d/shell.dir"
line=
while [ $# -gt 0 ]; do
	if [ "$1" = -c ]; then line=$2; break; fi
	shift
done
if [ -n "$line" ]; then exec /bin/sh -c "$line"; fi
exit 0
`
	exe := `#!/bin/sh
d=` + q + `
printf '%s\0' "$0" "$@" > "$d/exe.args.tmp"
env -0 > "$d/exe.env"
mv "$d/exe.args.tmp" "$d/exe.args"
exit 0
`
	for path, body := range map[string]string{r.Shell: shell, r.Exe: exe} {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil { //nolint:gosec // a test script that must run
			t.Fatal(err)
		}
	}
	return r
}

// FixedEnv replaces the test process's environment with a fixed one (a
// short PATH, a made-up HOME, TMPDIR set to the temporary folder, then set, "NAME=value" each)
// until the test ends, so what a launch adds or drops does not depend on
// the machine. Not for parallel tests.
func FixedEnv(t testing.TB, set ...string) {
	t.Helper()
	saved := os.Environ()
	tmp := os.TempDir()
	os.Clearenv()
	t.Cleanup(func() {
		os.Clearenv()
		for _, kv := range saved {
			k, v, _ := strings.Cut(kv, "=")
			_ = os.Setenv(k, v)
		}
	})
	fixed := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=/nonexistent/home", "TMPDIR=" + tmp}
	for _, kv := range append(fixed, set...) {
		k, v, _ := strings.Cut(kv, "=")
		if err := os.Setenv(k, v); err != nil {
			t.Fatal(err)
		}
	}
}

// Run starts path with args in dir with env as a launch site would, and
// waits for it.
func (r *Recorder) Run(t testing.TB, path string, args []string, dir string, env []string) {
	t.Helper()
	cmd := exec.Command(path, args...) //nolint:gosec // the spec under test
	cmd.Dir, cmd.Env = dir, env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run %s: %v\n%s", path, err, out)
	}
}

// Launch is what the recorder saw.
type Launch struct {
	// Shell is the shell's argv; Dir its working folder; ShellEnv how its
	// environment differs from the test's.
	Shell    []string
	Dir      string
	ShellEnv []string
	// Argv is what the executable got (nil when the line did not run it);
	// ExeEnv how its environment differs from the test's.
	Argv   []string
	ExeEnv []string
}

// Result reads the records, waiting up to 10 s for them (the site may
// launch in the background). withExe: the line is expected to run Exe.
func (r *Recorder) Result(t testing.TB, withExe bool) Launch {
	t.Helper()
	want := []string{"shell.args", "shell.env", "shell.dir"}
	if withExe {
		want = append(want, "exe.args")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		missing := false
		for _, f := range want {
			if _, err := os.Stat(filepath.Join(r.Dir, f)); err != nil {
				missing = true
			}
		}
		if !missing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the launch left no record in %s", r.Dir)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var l Launch
	l.Shell = r.fields(t, "shell.args")
	l.ShellEnv = envDiff(r.fields(t, "shell.env"))
	l.Dir = strings.TrimSpace(string(r.read(t, "shell.dir")))
	if withExe {
		l.Argv = r.fields(t, "exe.args")
		l.ExeEnv = envDiff(r.fields(t, "exe.env"))
	}
	return l
}

func (r *Recorder) read(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (r *Recorder) fields(t testing.TB, name string) []string {
	t.Helper()
	b := bytes.TrimSuffix(r.read(t, name), []byte{0})
	if len(b) == 0 {
		return nil
	}
	return strings.Split(string(b), "\x00")
}

// shellOwn are variables a shell sets by itself.
var shellOwn = map[string]bool{"PWD": true, "OLDPWD": true, "SHLVL": true, "_": true, "__CF_USER_TEXT_ENCODING": true}

// envDiff is env against the test's own environment: the pairs added or
// changed, then "-NAME" for each variable dropped, each part sorted.
func envDiff(env []string) []string {
	parent := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		parent[k] = v
	}
	seen := map[string]bool{}
	var added, dropped []string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		seen[k] = true
		if shellOwn[k] {
			continue
		}
		if pv, ok := parent[k]; !ok || pv != v {
			added = append(added, kv)
		}
	}
	for k := range parent {
		if !seen[k] && !shellOwn[k] {
			dropped = append(dropped, "-"+k)
		}
	}
	slices.Sort(added)
	slices.Sort(dropped)
	return append(added, dropped...)
}

// Check compares l with testdata/golden/<name>.argv.golden and
// <name>.spec.golden, after replacing the recorder's folder, the
// temporary folder and each key of replace by placeholders.
func (r *Recorder) Check(t testing.TB, name string, l Launch, replace map[string]string) {
	t.Helper()
	pairs := map[string]string{}
	for k, v := range replace {
		pairs[k] = v
		pairs[realPath(k)] = v
	}
	for _, dir := range []string{r.Dir, os.TempDir()} {
		for _, d := range []string{dir, realPath(dir)} {
			d = strings.TrimSuffix(d, "/")
			if d == "" {
				continue
			}
			if dir == r.Dir {
				pairs[d] = "$REC"
			} else if _, ok := pairs[d]; !ok {
				pairs[d] = "$TMPDIR"
			}
		}
	}
	// Longest first: the recorder's folder is inside the temporary one.
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int { return len(b) - len(a) })
	clean := func(s string) string {
		for _, k := range keys {
			s = replacePath(s, k, pairs[k])
		}
		return s
	}
	section := func(title string, lines []string) string {
		var b strings.Builder
		b.WriteString("[" + title + "]\n")
		for _, s := range lines {
			b.WriteString(strings.ReplaceAll(clean(s), "\n", `\n`) + "\n")
		}
		return b.String()
	}
	argv := section("argv", l.Argv) + section("env", l.ExeEnv)
	spec := section("shell", l.Shell) + section("dir", []string{l.Dir}) + section("env", l.ShellEnv)
	testutil.Golden(t, filepath.Join("testdata", "golden", name+".argv.golden"), argv)
	testutil.Golden(t, filepath.Join("testdata", "golden", name+".spec.golden"), spec)
}

// replacePath replaces each occurrence of the folder dir in s that stands
// as a whole path, or begins one, by placeholder: not one inside another
// path or name (with TMPDIR=/tmp, "/jobs/tmp one" stays as it is).
func replacePath(s, dir, placeholder string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, dir)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(dir)
		whole := (i == 0 || !pathByte(s[i-1])) && (end == len(s) || s[end] == '/' || !pathByte(s[end]))
		b.WriteString(s[:i])
		if whole {
			b.WriteString(placeholder)
		} else {
			b.WriteString(dir)
		}
		s = s[end:]
	}
}

// pathByte reports whether c can be part of a file name next to a folder
// (so the folder is not standing on its own there).
func pathByte(c byte) bool {
	return c == '/' || c == '.' || c == '_' || c == '-' ||
		'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// quote wraps s in POSIX single quotes.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
