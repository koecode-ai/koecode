// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package script is the test side of fakecodex, the double of `codex
// app-server`: how to build it, the variables that drive it and the
// messages it logs.
package script

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/testbin"
)

// Variables fakecodex reads.
const (
	// EnvLog is the file it logs every message it reads to, one JSON
	// Received a line.
	EnvLog = "FAKECODEX_LOG"
	// EnvRecording names the recording to replay (package recordings): an
	// embedded one by name, or a file by path.
	EnvRecording = "FAKECODEX_RECORDING"
	// EnvPace spaces the replayed messages (a Go duration, e.g. "5ms").
	EnvPace = "FAKECODEX_PACE"
	// EnvVersion is what `fakecodex --version` reports (default: the
	// recordings' version), as `codex-cli <version>`.
	EnvVersion = "FAKECODEX_VERSION"
	// EnvRateLimits drives account/rateLimits/read and the snapshots its
	// turns send (see fakecodex's doc).
	EnvRateLimits = "FAKECODEX_RATE_LIMITS"
	// EnvAccount is account/read's whole result, when set.
	EnvAccount = "FAKECODEX_ACCOUNT"
	// EnvMode changes how it behaves (Mode*).
	EnvMode = "FAKECODEX_MODE"
	// EnvEffective is a JSON object whose fields replace those of the
	// thread/start and thread/resume responses (the policy in effect,
	// e.g. {"approvalPolicy":"untrusted"}).
	EnvEffective = "FAKECODEX_EFFECTIVE"
	// EnvTUI changes how its TUI (`resume --remote`) behaves: TUICrash
	// exits 3 right after it resumed the thread, without closing its
	// connection.
	EnvTUI = "FAKECODEX_TUI"
	// EnvListen changes how its server on the loopback behaves:
	// ListenDie exits 2 before it listens, after a line on stderr
	// (ListenDieLine); ListenDrop closes the engine's connection when a
	// turn/start holds ListenDropMark, and goes on running; ListenChatty
	// writes ListenChattySize bytes of log lines on stderr before its
	// listening line.
	EnvListen = "FAKECODEX_LISTEN"
)

// TUICrash is EnvTUI's TUI that dies once it joined the server.
const TUICrash = "crash"

// EnvListen's values, and what they write or look for.
const (
	ListenDie      = "die"
	ListenDieLine  = "fakecodex: cannot listen (as asked by the test)"
	ListenDrop     = "drop"
	ListenDropMark = "[drop]"
	ListenChatty   = "chatty"
	// ListenChattySize is more than the start of stderr a snapshot of
	// 16 KiB would keep.
	ListenChattySize = 64 << 10
)

// Modes.
const (
	// ModeFail prints an error to stderr and exits 1 at once.
	ModeFail = "fail"
	// ModeDieOnTurn exits 3 when it gets turn/start, as a server that
	// crashes mid-session.
	ModeDieOnTurn = "die-on-turn"
	// ModeSilent reads everything and answers nothing.
	ModeSilent = "silent"
	// ModeNoise writes a line that is not JSON-RPC to stdout and a few
	// to stderr before anything else.
	ModeNoise = "noise"
	// ModeDebugLog writes every message it reads to stderr, as Codex with
	// RUST_LOG=debug logs the requests it gets (thread/start's config
	// included), and its arguments to the log's path plus ArgvSuffix.
	ModeDebugLog = "debug-log"
	// ModeLateAnswer answers turn/start only after the turn's
	// turn/completed: everything the turn wrote comes before the answer.
	ModeLateAnswer = "late-answer"
	// ModeHoldTurn answers turn/start at once and plays the turn
	// (turn/started onwards) only once a MethodRelease request comes.
	ModeHoldTurn = "hold-turn"
	// ModeItemsFail answers thread/items/list with -32603 (internal
	// error).
	ModeItemsFail = "items-fail"
	// ModeItemsMalformed answers thread/items/list with a result that is
	// not a ThreadItemsListResponse.
	ModeItemsMalformed = "items-malformed"
	// ModeItemsDie exits 3 when it gets thread/items/list, before
	// answering it.
	ModeItemsDie = "items-die"
	// ModeResumeRefused answers every thread/resume with -32600 and
	// ResumeRefusedMessage: a refusal with the code of the not-found
	// answer and another message.
	ModeResumeRefused = "resume-refused"
	// ModeSignedOut answers account/read with no account and OpenAI's
	// sign-in required, as Codex does before `codex login`.
	ModeSignedOut = "signed-out"
)

// ResumeRefusedMessage is ModeResumeRefused's message, one of the real
// server's other -32600 refusals of thread/resume.
const ResumeRefusedMessage = "thread already has an active writer"

// MethodRelease is the request that lets a turn held by ModeHoldTurn
// play; it is answered {}.
const MethodRelease = "fakecodex/release"

// ArgvSuffix is the suffix of the file, beside the log, where ModeDebugLog
// writes the fake's arguments, one per line.
const ArgvSuffix = ".argv"

// Received is one message the fake read from its stdin.
type Received struct {
	// Time is when it came, in Unix nanoseconds.
	Time    int64           `json:"time"`
	Message json.RawMessage `json:"message"`
}

// Decode is the message decoded.
func (r Received) Decode() recordings.Message { return recordings.Decode(r.Message) }

// ReadLog is the messages logged to path so far.
func ReadLog(t testing.TB, path string) []Received {
	t.Helper()
	return testutil.ReadJSONLines[Received](t, path, "fakecodex log")
}

// Requests is the requests (and notifications) of method in the log, in
// order.
func Requests(t testing.TB, path, method string) []recordings.Message {
	t.Helper()
	var out []recordings.Message
	for _, r := range ReadLog(t, path) {
		if m := r.Decode(); m.Method == method {
			out = append(out, m)
		}
	}
	return out
}

// Methods is the method of every request and notification in the log,
// in order (responses are left out).
func Methods(t testing.TB, path string) []string {
	t.Helper()
	var out []string
	for _, r := range ReadLog(t, path) {
		if m := r.Decode(); m.Method != "" {
			out = append(out, m.Method)
		}
	}
	return out
}

// Build compiles fakecodex once per test binary and returns its path
// (named codex). The package's TestMain calls testbin.Main, which removes
// it when the tests end.
func Build(t testing.TB) string {
	t.Helper()
	return testbin.Build(t, "fakecodex", "codex", "koecode.ai/engine/internal/testutil/fakecodex")
}

// Env is the fake server's environment for one test: its own CODEX_HOME
// (dir/codex-home, where it keeps its threads), the message log
// (returned) and recording ("" for none), then env, which wins over all
// of them.
func Env(dir, recording string, env ...string) (out []string, log string) {
	log = filepath.Join(dir, "fakecodex.jsonl")
	return testutil.MergeEnv([]string{
		"CODEX_HOME=" + filepath.Join(dir, "codex-home"),
		EnvLog + "=" + log,
		EnvRecording + "=" + recording,
	}, env...), log
}
