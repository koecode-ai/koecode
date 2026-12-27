// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package script is the test side of fakeopencode, the double of OpenCode
// 2's `opencode serve`: how to build it, the variables that drive it and the
// requests it logs.
package script

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testbin"
)

// Variables fakeopencode reads.
const (
	// EnvMode changes how it starts (Mode*).
	EnvMode = "FAKEOPENCODE_MODE"
	// EnvVersion replaces the version `--version` and GET /api/info report
	// (its recordings').
	EnvVersion = "FAKEOPENCODE_VERSION"
	// EnvLog is the file it logs every request to, one JSON Request a line.
	EnvLog = "FAKEOPENCODE_LOG"
	// EnvRecording names the recording to replay (package recordings): an
	// embedded one by name, or a file by path.
	EnvRecording = "FAKEOPENCODE_RECORDING"
	// EnvPace spaces the replayed events (a Go duration, e.g. "5ms").
	EnvPace = "FAKEOPENCODE_PACE"
	// EnvDetached, when set, is a file where the fake writes the pid of a
	// `sleep` it starts detached (a process group and session of its own),
	// as OpenCode's shell tool starts commands.
	EnvDetached = "FAKEOPENCODE_DETACHED"
	// EnvSlowMessages delays every answer of GET /api/session/:id/message
	// (a Go duration).
	EnvSlowMessages = "FAKEOPENCODE_SLOW_MESSAGES"
	// EnvEchoPrompts, when not empty, makes a prompt no recording plays
	// come back as a delivered user message with its text, in an execution
	// that succeeds.
	EnvEchoPrompts = "FAKEOPENCODE_ECHO_PROMPTS"
	// EnvAttachLog is the file `fakeopencode --server` (the terminal
	// client) logs each start to, one JSON AttachStart a line.
	EnvAttachLog = "FAKEOPENCODE_ATTACH_LOG"
	// EnvAttachCrash is how many of the first starts of the terminal
	// client (counted in EnvAttachLog) crash at once (exit 3).
	EnvAttachCrash = "FAKEOPENCODE_ATTACH_CRASH"
)

// AttachStart is one start of the terminal client, `fakeopencode --server
// <url> [--session id] [dir]`.
type AttachStart struct {
	PID     int    `json:"pid"`
	URL     string `json:"url"`
	Dir     string `json:"dir,omitempty"`
	Session string `json:"session,omitempty"`
	// Password tells whether it got the server's password (from its
	// environment).
	Password bool `json:"password"`
}

// ReadAttachLog is the starts logged to path so far.
func ReadAttachLog(t testing.TB, path string) []AttachStart {
	t.Helper()
	return testutil.ReadJSONLines[AttachStart](t, path, "fakeopencode attach log")
}

// CutEventsPath is the fake's own route (POST, with the credentials) that
// answers, then ends every /api/event stream, as a dropped connection
// would, while the server goes on: the answer is out before the engine,
// seeing the stream's end, stops the server. Its query "refuse" (a Go
// duration) makes /api/event answer 503 for that long, so what happens
// meanwhile is not streamed.
const CutEventsPath = "/fake/cut-events"

// Start modes.
const (
	// ModeFail prints an error and exits 1.
	ModeFail = "fail"
	// ModeSilent never prints its «listening on» line.
	ModeSilent = "silent"
	// ModeSessionError answers GET /api/session/:id with 500, whether the
	// server has the session or not: a refusal that is not «not found».
	ModeSessionError = "session-error"
)

// Session is a session of the fake server, as it keeps it.
type Session struct {
	ID        string `json:"id"`
	ParentID  string `json:"parentID,omitempty"`
	Title     string `json:"title,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Directory string `json:"directory,omitempty"`
}

// Request is one request the fake server got.
type Request struct {
	Method string `json:"method"`
	// Host is the address the request was sent to (the server's).
	Host   string          `json:"host,omitempty"`
	Path   string          `json:"path"`
	Query  string          `json:"query,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
	Status int             `json:"status"`
	// Time is when the request came, in Unix nanoseconds.
	Time int64 `json:"time,omitempty"`
}

// ReadLog is the requests logged to path so far.
func ReadLog(t testing.TB, path string) []Request {
	t.Helper()
	return testutil.ReadJSONLines[Request](t, path, "fakeopencode log")
}

// ConfigPath is the file next to the request log at path where the fake
// writes the OPENCODE_CONFIG_CONTENT of the last server started.
func ConfigPath(log string) string { return log + ".config" }

// ReadConfig is the OPENCODE_CONFIG_CONTENT the last server started with
// the request log at path got, as raw JSON.
func ReadConfig(t testing.TB, log string) []byte {
	t.Helper()
	b, err := os.ReadFile(ConfigPath(log))
	if err != nil {
		t.Fatalf("fakeopencode config: %v", err)
	}
	return b
}

// Build compiles fakeopencode once per test binary and returns its path
// (named opencode). The package's TestMain calls testbin.Main, which
// removes it when the tests end.
func Build(t testing.TB) string {
	t.Helper()
	return testbin.Build(t, "fakeopencode", "opencode", "koecode.ai/engine/internal/testutil/fakeopencode")
}

// Env is the fake server's environment for one test: its own XDG folders
// under dir (data in dir/data), the request log (returned) and recording
// ("" for none), then env, which wins over all of them.
func Env(dir, recording string, env ...string) (out []string, log string) {
	log = filepath.Join(dir, "requests.jsonl")
	return testutil.MergeEnv([]string{
		"XDG_DATA_HOME=" + filepath.Join(dir, "data"),
		"XDG_CONFIG_HOME=" + filepath.Join(dir, "config"),
		"XDG_STATE_HOME=" + filepath.Join(dir, "xdgstate"),
		"XDG_CACHE_HOME=" + filepath.Join(dir, "cache"),
		EnvLog + "=" + log,
		EnvRecording + "=" + recording,
	}, env...), log
}
