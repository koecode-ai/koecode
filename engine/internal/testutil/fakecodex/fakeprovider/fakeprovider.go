// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package fakeprovider wires fakecodex into the Codex provider for tests
// outside package codex: the binary built once, its own CODEX_HOME, a
// recording to replay and the message log.
package fakeprovider

import (
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// Options are the provider's options to run fakecodex replaying recording
// ("" for none: the fake's default echo turns), with env added to the
// fake's environment (it wins over the defaults), and the fake's message
// log (script.ReadLog). A new engine run takes a new provider from the
// same options, so it finds the threads the previous one kept.
func Options(t testing.TB, recording string, env ...string) (codex.Options, string) {
	t.Helper()
	full, log := script.Env(t.TempDir(), recording, env...)
	return codex.Options{Executable: script.Build(t), Shell: "/bin/sh", Env: full, StartTimeout: 10 * time.Second}, log
}

// TempDir points the system's temporary folder (TMPDIR) at a new, empty
// folder of the test's own, removed with it, and returns it: a test that
// checks its sessions leave nothing there. Call it after Options, which
// may build the fake in the temporary folder.
func TempDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", dir)
	return dir
}

// New is the Codex provider over fakecodex (see Options) and the fake's
// message log.
func New(t testing.TB, recording string, env ...string) (*codex.Provider, string) {
	t.Helper()
	opts, log := Options(t, recording, env...)
	return codex.New(opts), log
}
