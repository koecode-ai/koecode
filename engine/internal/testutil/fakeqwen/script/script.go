// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package script is how a test runs fakeqwen, the test double of the Qwen
// Code CLI: its environment, and Build.
package script

import (
	"testing"

	"koecode.ai/engine/internal/testutil/testbin"
)

// The environment of fakeqwen.
const (
	// EnvRecording names the recording fakeqwen replays: an embedded
	// one by name, or a file (recordings.Load).
	EnvRecording = "FAKEQWEN_RECORDING"
	// EnvReplayPace is a duration (Go's syntax) the replay waits after a
	// run of lines the engine follows on its own (the dual output, the
	// reports to the terminal) before a line of another kind: with it, a
	// session reads them before the CLI goes on, as goldens need. Unset,
	// no wait.
	EnvReplayPace = "FAKEQWEN_REPLAY_PACE"
	// EnvInputPoll is how often fakeqwen looks at its input file (Go's
	// syntax); unset, every 500 ms, as Qwen Code does.
	EnvInputPoll = "FAKEQWEN_INPUT_POLL"
	// EnvLog names a file where fakeqwen appends what it did, one line
	// each: its start, each input line and key read, each hook's answer,
	// "replay done" when the recording reaches its rest, a late answer,
	// a line it did not expect.
	EnvLog = "FAKEQWEN_LOG"
	// EnvArgs names a file where fakeqwen writes its command line, a
	// JSON array.
	EnvArgs = "FAKEQWEN_ARGS"
	// EnvDropArgs is a JSON array of arguments fakeqwen takes out of its
	// command line, wherever they are, before it reads it: what the engine
	// passes and the recording was made without.
	EnvDropArgs = "FAKEQWEN_DROP_ARGS"
	// EnvDropStream, set to 1, makes fakeqwen close its dual output with
	// no session_end once the recording reaches its rest, and go on
	// running: a dual output lost while the CLI runs.
	EnvDropStream = "FAKEQWEN_DROP_STREAM"
	// EnvNoReports, set to 1, makes fakeqwen write none of the recording's
	// OSC 7501 reports to its terminal (a terminal that does not pass them
	// on): its hooks and dual output are the same.
	EnvNoReports = "FAKEQWEN_NO_REPORTS"
	// EnvVersion is the version `qwen --version` prints; unset, the
	// recording's (or Version's, with no recording).
	EnvVersion = "FAKEQWEN_VERSION"
)

// Build compiles fakeqwen once per test binary, named as the CLI is, and
// returns its path. The package must run its tests with testbin.Main.
func Build(t testing.TB) string {
	t.Helper()
	return testbin.Build(t, "fakeqwen", "qwen", "koecode.ai/engine/internal/testutil/fakeqwen")
}
