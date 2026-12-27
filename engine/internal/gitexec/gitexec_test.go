// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package gitexec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/testutil/testbin"
)

func TestMain(m *testing.M) { testbin.Main(m) }

// fakeGit puts fakecli where a git is, doing s, and returns a Runner that
// runs it.
func fakeGit(t *testing.T, s fakecli.Spec) *Runner {
	t.Helper()
	path := fakecli.Write(t, filepath.Join(t.TempDir(), "git"), s)
	return New(Options{LookPath: func() (string, error) { return path, nil }})
}

// hermetic keeps the user's git configuration out of the tests.
func hermetic(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// The environment of git: it never prompts, takes no optional locks, reads
// pathspecs literally, speaks English, and gets none of the variables that
// point it at another repository; stdin is /dev/null.
func TestGitEnvironment(t *testing.T) {
	t.Setenv("GIT_DIR", "/elsewhere/.git")
	t.Setenv("GIT_INDEX_FILE", "/elsewhere/index")
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("LC_ALL", "es_ES.UTF-8")
	dir := t.TempDir()
	envFile, stdin := filepath.Join(dir, "env"), filepath.Join(dir, "stdin")
	r := fakeGit(t, fakecli.Spec{Env: envFile, Stdin: stdin})
	if _, err := r.Run(context.Background(), Read, t.TempDir(), 0, nil, "status"); err != nil {
		t.Fatal(err)
	}
	seen, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for line := range strings.Lines(string(seen)) {
		k, v, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		env[k] = v
	}
	for k, want := range map[string]string{"GIT_TERMINAL_PROMPT": "0", "GIT_OPTIONAL_LOCKS": "0", "GIT_LITERAL_PATHSPECS": "1", "LC_ALL": "C"} {
		if env[k] != want {
			t.Errorf("%s = %q, want %q", k, env[k], want)
		}
	}
	for _, k := range []string{"GIT_DIR", "GIT_INDEX_FILE"} {
		if _, ok := env[k]; ok {
			t.Errorf("%s reached git", k)
		}
	}
	if in, err := os.ReadFile(stdin); err != nil || len(in) > 0 {
		t.Errorf("stdin is not empty: %q, %v", in, err)
	}
}

// A git that hangs (a hook that ignores SIGTERM, with a child) is killed
// at its deadline with its whole tree, the call is unavailable, and the
// next git runs.
func TestGitHangKillsGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile, childFile := filepath.Join(dir, "pid"), filepath.Join(dir, "child.pid")
	child := fakecli.Write(t, filepath.Join(dir, "child"), fakecli.Spec{SleepMS: 600_000})
	r := fakeGit(t, fakecli.Spec{
		Cases:      []fakecli.Case{{Prefix: append(slices.Clone(platformArgs), "ok"), Spec: fakecli.Spec{Stdout: "fine\n"}}},
		IgnoreStop: true, Pid: pidFile, Spawn: []string{child}, ChildPid: childFile, SleepMS: 600_000,
	})
	// The first run of a new executable is slow on macOS (it is scanned):
	// pay it before the deadline is short.
	if _, err := r.Run(context.Background(), Read, dir, 0, nil, "ok"); err != nil {
		t.Fatal(err)
	}
	r.readTimeout = 500 * time.Millisecond
	r.grace = 300 * time.Millisecond

	start := time.Now()
	_, err := r.Run(context.Background(), Read, dir, 0, nil, "hang")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("hung git: %v, want ErrUnavailable", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("hung git took %s to be killed", d)
	}
	procs.WaitExited(t, 3*time.Second, testutil.ReadPid(t, pidFile, time.Second), testutil.ReadPid(t, childFile, time.Second))
	out, err := r.Run(context.Background(), Read, dir, 0, nil, "ok")
	if err != nil || strings.TrimSpace(string(out.Stdout)) != "fine" {
		t.Fatalf("next git = %q, %v", out.Stdout, err)
	}
}

// A read is also cancelled with its call (the connection closed); a
// mutation is not, only by its deadline.
func TestGitCancel(t *testing.T) {
	r := fakeGit(t, fakecli.Spec{SleepMS: 1000, Stdout: "done\n"})
	r.grace = 100 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	if _, err := r.Run(ctx, Read, t.TempDir(), 0, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("cancelled read: %v, want ErrUnavailable", err)
	}
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("cancelled read took %s", d)
	}
	ctx, cancel = context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	out, err := r.Run(ctx, Write, t.TempDir(), 0, nil)
	if err != nil || strings.TrimSpace(string(out.Stdout)) != "done" {
		t.Fatalf("mutation after its call ended = %q, %v; want it finished", out.Stdout, err)
	}
}

// At most 4 git at once per runner; the rest wait.
func TestGitLimit(t *testing.T) {
	r := fakeGit(t, fakecli.Spec{SleepMS: 300})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := r.Run(context.Background(), Read, t.TempDir(), 0, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := r.Started(); n != 10 {
		t.Errorf("started %d, want 10", n)
	}
	if p := r.Peak(); p != maxConcurrent {
		t.Errorf("at most %d ran at once, want %d", p, maxConcurrent)
	}
}

// A mutation whose connection has already closed still runs, every time:
// a free slot and a closed connection are both ready, and the mutation
// must not depend on which one is picked. discard_all, run that way, does
// both of its steps.
func TestGitWriteAfterCloseRuns(t *testing.T) {
	r := fakeGit(t, fakecli.Spec{Stdout: "done\n"})
	closed, cancel := context.WithCancel(context.Background())
	cancel()
	for i := range 32 {
		out, err := r.Run(closed, Write, t.TempDir(), 0, nil)
		if err != nil || strings.TrimSpace(string(out.Stdout)) != "done" {
			t.Fatalf("mutation %d on a closed connection = %q, %v; want it run", i, out.Stdout, err)
		}
	}
}

// Output past the limit kills git and is marked overflow; what fits is
// kept.
func TestGitOutputBounded(t *testing.T) {
	r := fakeGit(t, fakecli.Spec{Stdout: strings.Repeat("0123456789\n", 1000)})
	out, err := r.Run(context.Background(), Read, t.TempDir(), 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Overflow || len(out.Stdout) != 1000 || !out.OK() {
		t.Fatalf("overflow %v, %d bytes, ok %v", out.Overflow, len(out.Stdout), out.OK())
	}
}

// A Write with env added: the runner's environment plus the caller's
// (which may set what the runner drops), the exit status and both
// outputs; a missing folder is git unavailable.
func TestRunEnv(t *testing.T) {
	hermetic(t)
	t.Setenv("GIT_INDEX_FILE", "/elsewhere/index")
	r := New(Options{})
	run := func(dir string, env []string, args ...string) (Output, error) {
		return r.Run(context.Background(), Write, dir, 0, env, args...)
	}
	dir := t.TempDir()
	if _, err := run(dir, nil, "init", "-q", "-b", "main"); err != nil {
		t.Fatal(err)
	}
	out, err := run(dir, []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "private.index")}, "rev-parse", "--git-path", "index")
	if err != nil || out.Code != 0 || strings.TrimSpace(string(out.Stdout)) != filepath.Join(dir, "private.index") {
		t.Fatalf("index: %+v %v", out, err)
	}
	out, err = run(dir, nil, "rev-parse", "--verify", "nope")
	if err != nil || out.Code == 0 || out.Message() == "" {
		t.Fatalf("failing git: %+v %v", out, err)
	}
	if _, err := run(filepath.Join(dir, "missing"), nil, "status"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing folder: %v", err)
	}
}

// Message is stderr trimmed, or stdout when stderr is empty, or the exit
// status when both are.
func TestMessage(t *testing.T) {
	for _, c := range []struct {
		out  Output
		want string
	}{
		{Output{Stderr: []byte("  fatal: bad\n"), Stdout: []byte("ignored"), Code: 128}, "fatal: bad"},
		{Output{Stderr: []byte(" \n"), Stdout: []byte("nothing to commit\n"), Code: 1}, "nothing to commit"},
		{Output{Code: 2}, "git exited with status 2"},
	} {
		if got := c.out.Message(); got != c.want {
			t.Errorf("Message() = %q, want %q", got, c.want)
		}
	}
}
