// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package fakeprovider wires fakeopencode into the OpenCode provider for
// tests outside package opencode: the binary built once, its own XDG
// folders, a recording to replay and the request log.
package fakeprovider

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// Model is the model the tests give OpenCode sessions (the recorder's
// scripted provider).
const Model = "scripted/model"

// Options are the provider's options to run fakeopencode replaying
// recording ("" for none), with env added to the fake's environment (it
// wins over the defaults), and the fake's request log (script.ReadLog). A
// new engine run takes a new provider from the same options.
func Options(t testing.TB, recording string, env ...string) (opencode.Options, string) {
	t.Helper()
	full, log := script.Env(t.TempDir(), recording, env...)
	return opencode.Options{Executable: script.Build(t), Shell: "/bin/sh", Env: full, StartTimeout: 10 * time.Second}, log
}

// New is the OpenCode provider over fakeopencode (see Options) and the
// fake's request log.
func New(t testing.TB, recording string, env ...string) (*opencode.Provider, string) {
	t.Helper()
	opts, log := Options(t, recording, env...)
	return opencode.New(opts), log
}
