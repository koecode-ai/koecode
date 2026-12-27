// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package agentkit

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// TestServerEnvSetAfterLogin: ServerOptions.SetEnv is set after the login
// shell's environment is read: each of its variables replaces the value
// the engine's or the shell's environment had, appears once, and the
// shell never sees it. The same holds when the shell cannot tell its
// environment.
func TestServerEnvSetAfterLogin(t *testing.T) {
	dir := t.TempDir()
	seen := filepath.Join(dir, "shell.env")
	// A login shell that records the environment it was given, exports
	// a variable of its own and of one the engine sets, then runs its -c
	// line.
	shell := filepath.Join(dir, "loginsh")
	script := "#!/bin/sh\nenv > '" + seen + "'\nexport LOGIN_ONLY=yes TOKEN=from-profile\n" +
		"while [ $# -gt 0 ]; do [ \"$1\" = -c ] && exec /bin/sh -c \"$2\"; shift; done\nexit 1\n"
	if err := os.WriteFile(shell, []byte(script), 0o700); err != nil { //nolint:gosec // a test shell that must run
		t.Fatal(err)
	}
	t.Setenv("TOKEN", "inherited")
	opts := ServerOptions{Shell: shell, Env: []string{"EXTRA=1"}, SetEnv: []string{"TOKEN=engine", "CONFIG={}"}}
	cfg := provider.SessionConfig{Cwd: dir}

	env := ServerEnv(context.Background(), cfg, opts, "Test", slog.Default())
	if !slices.Contains(env, "LOGIN_ONLY=yes") || !slices.Contains(env, "EXTRA=1") {
		t.Fatalf("not the login shell's environment: %q", env)
	}
	checkSetOnce(t, env, "TOKEN", "engine")
	checkSetOnce(t, env, "CONFIG", "{}")
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range strings.Split(string(b), "\n") {
		if kv == "TOKEN=engine" || strings.HasPrefix(kv, "CONFIG=") {
			t.Errorf("the login shell saw %s", kv)
		}
	}

	// A shell that cannot tell its environment: the engine's, with the
	// same variables set.
	opts.Shell = filepath.Join(dir, "no-such-shell")
	env = ServerEnv(context.Background(), cfg, opts, "Test", slog.New(slog.DiscardHandler))
	if !slices.Contains(env, "EXTRA=1") || slices.Contains(env, "LOGIN_ONLY=yes") {
		t.Fatalf("not the engine's environment: %q", env)
	}
	checkSetOnce(t, env, "TOKEN", "engine")
	checkSetOnce(t, env, "CONFIG", "{}")
}

// TestServerEnvSessionEnvAfterLogin: a session's own environment (a plan
// agent's job: its build folder and TMPDIR) is set after the login shell,
// which never sees it, and its PathPrepend goes first in the shell's
// PATH, so the profile cannot undo either; the provider's SetEnv still
// wins over it.
func TestServerEnvSessionEnvAfterLogin(t *testing.T) {
	dir := t.TempDir()
	seen := filepath.Join(dir, "shell.env")
	shell := filepath.Join(dir, "loginsh")
	script := "#!/bin/sh\nenv > '" + seen + "'\nexport TMPDIR=/from-profile/ PATH=/profile/bin:/usr/bin\n" +
		"while [ $# -gt 0 ]; do [ \"$1\" = -c ] && exec /bin/sh -c \"$2\"; shift; done\nexit 1\n"
	if err := os.WriteFile(shell, []byte(script), 0o700); err != nil { //nolint:gosec // a test shell that must run
		t.Fatal(err)
	}
	opts := ServerOptions{Shell: shell, SetEnv: []string{"TOKEN=engine"}}
	cfg := provider.SessionConfig{Cwd: dir, Env: []string{"KOECODE_BUILD_DIR=/build/wt", "TMPDIR=/tmp/kc-job/", "TOKEN=job"}, PathPrepend: []string{"/build/bin", "/shim"}}

	env := ServerEnv(context.Background(), cfg, opts, "Test", slog.Default())
	checkSetOnce(t, env, "KOECODE_BUILD_DIR", "/build/wt")
	checkSetOnce(t, env, "TMPDIR", "/tmp/kc-job/")
	checkSetOnce(t, env, "TOKEN", "engine")
	checkSetOnce(t, env, "PATH", "/build/bin:/shim:/profile/bin:/usr/bin")
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	// By its value: a build folder of the engine's own may be inherited.
	if strings.Contains(string(b), "KOECODE_BUILD_DIR=/build/wt") {
		t.Error("the login shell saw the job's environment")
	}
}

// checkSetOnce checks that env has name once, with value.
func checkSetOnce(t *testing.T, env []string, name, value string) {
	t.Helper()
	var got []string
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			got = append(got, v)
		}
	}
	if len(got) != 1 || got[0] != value {
		t.Errorf("%s = %q, want %q once", name, got, value)
	}
}
