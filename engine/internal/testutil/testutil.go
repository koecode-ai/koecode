// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package testutil holds small helpers the tests share. It imports only the
// standard library, so any package's tests can use it.
package testutil

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/enginetest"
)

// Eventually polls cond until it holds, failing the test with what after
// timeout.
func Eventually(t testing.TB, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	EventuallyEvery(t, what, timeout, 20*time.Millisecond, cond)
}

// EventuallyEvery is Eventually polling every interval, for a cond that
// costs (a process, a request).
func EventuallyEvery(t testing.TB, what string, timeout, interval time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", timeout, what)
		}
		time.Sleep(interval)
	}
}

// EnvOpenCodeBin names the real OpenCode CLI for the tests that run it
// (the e2e tests and the recorder).
const EnvOpenCodeBin = "KOECODE_OPENCODE_BIN"

// OpenCodeBinary is the real OpenCode CLI: $KOECODE_OPENCODE_BIN, opencode
// in the PATH or the installer's ~/.opencode/bin/opencode.
func OpenCodeBinary() (string, error) {
	return agentBinary(EnvOpenCodeBin, "opencode", filepath.Join(".opencode", "bin", "opencode"))
}

// EnvCodexBin names the real Codex CLI for the tests that run it (the e2e
// tests and the recorder).
const EnvCodexBin = "KOECODE_CODEX_BIN"

// CodexBinary is the real Codex CLI: $KOECODE_CODEX_BIN, codex in the
// PATH or the standalone installer's ~/.local/bin/codex.
func CodexBinary() (string, error) {
	return agentBinary(EnvCodexBin, "codex", filepath.Join(".local", "bin", "codex"))
}

// EnvClaudeBin names the real Claude Code CLI for its recorder.
const EnvClaudeBin = "KOECODE_CLAUDE_BIN"

// ClaudeBinary is the real Claude Code CLI: $KOECODE_CLAUDE_BIN, claude in
// the PATH or the native installer's ~/.local/bin/claude.
func ClaudeBinary() (string, error) {
	return agentBinary(EnvClaudeBin, "claude", filepath.Join(".local", "bin", "claude"))
}

// agentBinary is a real agent CLI: the path in the variable env, name in
// the PATH, or fallback (relative to the home folder: its installer's
// place).
func agentBinary(env, name, fallback string) (string, error) {
	if b := os.Getenv(env); b != "" {
		if _, err := os.Stat(b); err != nil {
			return "", fmt.Errorf("%s: %v", env, err)
		}
		return b, nil
	}
	if b, err := exec.LookPath(name); err == nil {
		return b, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		b := filepath.Join(home, fallback)
		if _, err := os.Stat(b); err == nil {
			return b, nil
		}
	}
	return "", fmt.Errorf("no %s binary (set %s)", name, env)
}

// Context is a context cancelled after d or when the test ends.
func Context(t testing.TB, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// SetHome makes home this process's home folder until the test ends, as
// os.UserHomeDir and the engine read it on every system (HOME, and
// USERPROFILE on Windows: enginetest.HomeEnv).
func SetHome(t testing.TB, home string) {
	t.Helper()
	for _, kv := range enginetest.HomeEnv(home) {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
}

// SocketDir is a directory with a short path for Unix sockets (104 bytes at
// most on macOS, which t.TempDir often exceeds), removed when the test ends.
func SocketDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ks")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// ReadPids waits until path holds at least n pids, one per line, and
// returns them; it fails the test after timeout.
func ReadPids(t testing.TB, path string, n int, timeout time.Duration) []int {
	t.Helper()
	var pids []int
	Eventually(t, strconv.Itoa(n)+" pids in "+path, timeout, func() bool {
		data, _ := os.ReadFile(path)
		pids = pids[:0]
		sc := bufio.NewScanner(bytes.NewReader(data))
		for sc.Scan() {
			if pid, err := strconv.Atoi(strings.TrimSpace(sc.Text())); err == nil && pid > 0 {
				pids = append(pids, pid)
			}
		}
		return len(pids) >= n
	})
	return pids
}

// ReadPid waits for a pid written to path.
func ReadPid(t testing.TB, path string, timeout time.Duration) int {
	t.Helper()
	return ReadPids(t, path, 1, timeout)[0]
}

// Sockets is every unix socket file under dirs (that exist), by path: for
// the tests that check a process opened none or left none behind.
func Sockets(t testing.TB, dirs ...string) []string {
	t.Helper()
	var found []string
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.Type()&os.ModeSocket != 0 {
				found = append(found, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("looking for sockets in %s: %v", dir, err)
		}
	}
	return found
}

// ReadJSONLines reads a JSON-lines file of T, as the fakes' logs are
// (nothing when it does not exist yet); what names it in a failure.
func ReadJSONLines[T any](t testing.TB, path, what string) []T {
	t.Helper()
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		out = append(out, v)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return out
}

// MergeEnv is defaults (KEY=value entries) with env added after them: an
// entry of env replaces the default of the same key.
func MergeEnv(defaults []string, env ...string) []string {
	out := append([]string(nil), defaults...)
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		out = slices.DeleteFunc(out, func(d string) bool { return strings.HasPrefix(d, key+"=") })
		out = append(out, kv)
	}
	return out
}

// EnvUpdateGolden set to 1 makes Golden rewrite its files instead of
// comparing.
const EnvUpdateGolden = "KOECODE_UPDATE_GOLDEN"

// updateGolden is read once, before a test can change the environment.
var updateGolden = os.Getenv(EnvUpdateGolden) == "1"

// Golden compares got with the file at path (testdata/golden/…), or
// rewrites the file when KOECODE_UPDATE_GOLDEN=1. A golden file pins what
// a change must not move: rewrite it only on purpose, and say why.
func Golden(t testing.TB, path, got string) {
	t.Helper()
	if updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // test data
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil { //nolint:gosec // test data
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // test data
	if err != nil {
		t.Fatalf("%v (write it with %s=1)", err, EnvUpdateGolden)
	}
	if string(want) != got {
		t.Errorf("%s changed (rewrite with %s=1 only on purpose):\n--- want\n%s--- got\n%s", path, EnvUpdateGolden, want, got)
	}
}

// Path is p, a path a test writes the Unix way ("/r/p/a.txt", "a/b"), as
// a path of this system: p itself on Unix; on Windows with its separator,
// and an absolute one on drive C: (`C:\r\p\a.txt`), so a test's sample
// paths are absolute on every system. Nothing is made on disk.
func Path(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	if strings.HasPrefix(p, "/") {
		return "C:" + filepath.FromSlash(p)
	}
	return filepath.FromSlash(p)
}

// UnderDir writes the paths in s that are dir or under it as mark and the
// rest of the path with slashes ("$TMP/a/b"), also where they are escaped
// as in a JSON string: a golden file then reads the same on every system.
// A path ends at a quote, a comma, a space or the end of a line.
func UnderDir(s, dir, mark string) string {
	escaped, _ := json.Marshal(dir)
	for _, form := range []string{string(escaped[1 : len(escaped)-1]), dir} {
		re := regexp.MustCompile(regexp.QuoteMeta(form) + `[^"\s,]*`)
		s = re.ReplaceAllStringFunc(s, func(p string) string {
			rest := strings.ReplaceAll(p[len(form):], `\\`, "/")
			if filepath.Separator == '\\' {
				rest = strings.ReplaceAll(rest, `\`, "/")
			}
			return mark + rest
		})
	}
	return s
}
