// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package script is the test side of fakeacp, the scripted double of an
// ACP agent: the script it plays, the variables that drive it, the
// messages it logs, how to build it, and the scripts of
// providertest.CheckReplies.
package script

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testbin"
)

// Variables fakeacp reads.
const (
	// EnvScript is the path of the script (a JSON Script) it plays; unset,
	// it is an agent that answers every prompt with an echo.
	EnvScript = "FAKEACP_SCRIPT"
	// EnvLog is the file it logs every message it reads to, and the
	// answers to its own requests, one JSON Received a line.
	EnvLog = "FAKEACP_LOG"
	// EnvHome is the folder it keeps its sessions in, so a new process
	// of the same home loads or resumes them; unset, they live as long
	// as the process.
	EnvHome = "FAKEACP_HOME"
	// EnvRecording is a recording of a real agent to replay instead of a
	// script: the name of one of fakeacp/recordings, or the path of a
	// file.
	EnvRecording = "FAKEACP_RECORDING"
)

// AfterMethod is the fake's own notification (a test control, not ACP)
// that plays the After steps of the turn last answered: the test sends it
// once the session handled the answer, so those steps come after it.
const AfterMethod = "_fake/after"

// Script is what fakeacp plays. The zero Script is an agent of protocol
// version 1 that loads and resumes sessions and echoes every prompt.
type Script struct {
	// ProtocolVersion is the version initialize answers; 0 is 1.
	ProtocolVersion int `json:"protocol_version,omitempty"`
	// Capabilities replaces the agentCapabilities initialize answers
	// (verbatim); NoLoad, NoResume and SystemPrompt shape the default.
	Capabilities json.RawMessage `json:"capabilities,omitempty"`
	// NoLoad leaves loadSession out, and session/load is "method not
	// found".
	NoLoad bool `json:"no_load,omitempty"`
	// NoResume leaves sessionCapabilities.resume out, and session/resume
	// is "method not found".
	NoResume bool `json:"no_resume,omitempty"`
	// SystemPrompt announces sessionCapabilities.systemPrompt.
	SystemPrompt bool `json:"system_prompt,omitempty"`
	// ReplayPause is the pause before each update session/load replays (a
	// Go duration): a long conversation replayed slowly.
	ReplayPause string `json:"replay_pause,omitempty"`
	// IgnoreCancel reads session/cancel (it is logged) and does nothing
	// with it, nor with a permission answered "cancelled": a turn waiting
	// for the cancel (WaitCancel) waits until stdin ends, so session/prompt
	// is never answered. An agent that does not stop when asked.
	IgnoreCancel bool `json:"ignore_cancel,omitempty"`
	// AuthMethods are initialize's authMethods (verbatim).
	AuthMethods json.RawMessage `json:"auth_methods,omitempty"`
	// AuthRequired: session/new, session/load and session/resume fail
	// with auth_required (-32000), as an agent nobody logged in to.
	AuthRequired bool `json:"auth_required,omitempty"`
	// Modes are the modes session/new answers (a SessionModeState,
	// verbatim); session/set_mode then switches among them. Without
	// them, session/set_mode is "method not found".
	Modes json.RawMessage `json:"modes,omitempty"`
	// ConfigOptions are the configOptions session/new answers (verbatim).
	ConfigOptions json.RawMessage `json:"config_options,omitempty"`
	// RejectOption is an option the agent does not know: when its
	// arguments hold it, it writes commander's «error: unknown option
	// '<option>'» on stderr and exits 1 before anything else.
	RejectOption string `json:"reject_option,omitempty"`
	// KnownOptions are the only options the agent knows, with their
	// dashes, when set: an argument that starts with a dash and whose
	// name, before any "=", is not among them is refused as Antigravity
	// CLI's Go flag set refuses it, «Error: flags provided but not
	// defined: -<name>» on stderr, and exit 1 before anything else.
	KnownOptions []string `json:"known_options,omitempty"`
	// Banner is written to stdout, line by line, before anything else:
	// what an agent prints that is not JSON-RPC.
	Banner []string `json:"banner,omitempty"`
	// Answers answers a method (a request the client sends) as given
	// instead of the fake's own way, every time it comes.
	Answers map[string]Answer `json:"answers,omitempty"`
	// Turns are played on the session/prompt requests: each prompt plays
	// the first turn not played yet whose When it holds; with none left,
	// it is answered with "echo: " and the prompt's first text block.
	Turns []Turn `json:"turns,omitempty"`
}

// Answer is how the fake answers a method: Exit, Error or Result, the
// first one set ({} when none is).
type Answer struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
	// Exit exits the process with this code instead of answering.
	Exit *int `json:"exit,omitempty"`
}

// Error is a JSON-RPC error.
type Error struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Turn is what the agent does with a prompt: its steps in order, then the
// answer to session/prompt with StopReason ("end_turn" when empty;
// "cancelled" once session/cancel came), then After. A tool call the
// steps leave in_progress stays open when the turn is answered.
type Turn struct {
	// When is a string the prompt's text must hold for the turn to play;
	// empty matches any prompt.
	When       string `json:"when,omitempty"`
	Steps      []Step `json:"steps"`
	StopReason string `json:"stop_reason,omitempty"`
	// After are steps played once session/prompt was answered and the
	// client sent AfterMethod: updates of a turn the agent already ended
	// (a tool call's late end).
	After []Step `json:"after,omitempty"`
	// ExitAfter, when set, exits the process with this code the moment
	// session/prompt is answered: the answer is the last thing it writes.
	ExitAfter *int `json:"exit_after,omitempty"`
}

// Step is one thing the agent does in a turn: the first field set.
//
// The strings of Request.Params, ToolCall and ToolUpdate are expanded:
// {{cwd}} is the session's folder, {{session}} its id and {{terminal}}
// the terminalId the last terminal/create gave.
type Step struct {
	// Text is an agent_message_chunk, with MessageID as its messageId
	// (left out when empty).
	Text      string `json:"text,omitempty"`
	MessageID string `json:"message_id,omitempty"`
	// Thought is an agent_thought_chunk.
	Thought string `json:"thought,omitempty"`
	// Plan is a plan update with these entries (verbatim).
	Plan json.RawMessage `json:"plan,omitempty"`
	// ToolCall is a tool_call update.
	ToolCall *ToolCall `json:"tool_call,omitempty"`
	// ToolUpdate is a tool_call_update.
	ToolUpdate *ToolCall `json:"tool_update,omitempty"`
	// Update is any session/update, verbatim (its "update" member).
	Update json.RawMessage `json:"update,omitempty"`
	// Stdout is a line written to stdout as is: not JSON-RPC.
	Stdout string `json:"stdout,omitempty"`
	// Stderr is a line written to stderr.
	Stderr string `json:"stderr,omitempty"`
	// Request is a request to the client; the turn waits for its answer,
	// which is logged (Received.Answer).
	Request *Request `json:"request,omitempty"`
	// MCP starts an MCP server session/new handed over and calls it.
	MCP *MCP `json:"mcp,omitempty"`
	// WaitCancel waits for session/cancel (or the end of stdin): a turn
	// the client cuts. The turn then ends "cancelled".
	WaitCancel bool `json:"wait_cancel,omitempty"`
	// Sleep pauses the turn (a Go duration).
	Sleep string `json:"sleep,omitempty"`
	// Exit exits the process with this code, mid-turn.
	Exit *int `json:"exit,omitempty"`
	// CloseStdout closes the agent's stdout, mid-turn, and keeps running
	// until its stdin ends or it is killed: the client's connection ends
	// while the process lives.
	CloseStdout bool `json:"close_stdout,omitempty"`
}

// ToolCall is a tool_call or tool_call_update. Only ID is required in an
// update; the fake fills the rest of a tool_call (kind "other", status
// "pending", Title the ID).
type ToolCall struct {
	ID     string `json:"id"`
	Title  string `json:"title,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Status string `json:"status,omitempty"`
	// Paths are its locations.
	Paths     []string        `json:"paths,omitempty"`
	RawInput  json.RawMessage `json:"raw_input,omitempty"`
	RawOutput json.RawMessage `json:"raw_output,omitempty"`
	// Text is a content block of text.
	Text string `json:"text,omitempty"`
	// Diff is a diff content.
	Diff *Diff `json:"diff,omitempty"`
}

// Diff is a tool call's diff content.
type Diff struct {
	Path    string  `json:"path"`
	OldText *string `json:"old_text,omitempty"`
	NewText string  `json:"new_text"`
}

// Request is a request the agent sends the client (session/request_permission,
// fs/*, terminal/*, elicitation/create, any method). Params is an object;
// the fake adds sessionId when it lacks one.
type Request struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
	// NoWait sends it and goes on: the answer is logged when it comes
	// (several requests open at once; a Sleep between two keeps their
	// order).
	NoWait bool `json:"no_wait,omitempty"`
}

// MCP starts the MCP server named Server ("koecode" when empty) of the
// session's mcpServers, as an agent does (a child of the fake, with the
// server's env added to its own), and speaks MCP over its stdio:
// initialize, tools/list, then one tools/call per Calls entry. Every
// exchange is logged (Received.MCP).
type MCP struct {
	Server string    `json:"server,omitempty"`
	Calls  []MCPCall `json:"calls,omitempty"`
}

// MCPCall is a tools/call.
type MCPCall struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// Received is one line of the log: a message the fake read from its
// stdin (Message, raw), the answer to one of its requests (Answer), an
// MCP exchange (MCP) or its own answer to a session/prompt (Reply).
type Received struct {
	// Time is when it came, in Unix nanoseconds.
	Time int64 `json:"time"`
	// PID is the process that logged it: the lines of an agent the client
	// restarted are told from the first process's.
	PID     int             `json:"pid"`
	Message json.RawMessage `json:"message,omitempty"`
	Answer  *AnswerGot      `json:"answer,omitempty"`
	MCP     *MCPExchange    `json:"mcp,omitempty"`
	Reply   *Reply          `json:"reply,omitempty"`
}

// Reply is the fake's answer to a request of the client, logged as it
// sends it: its id, its method and its result.
type Reply struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result,omitempty"`
}

// AnswerGot is the client's answer to a request of the fake.
type AnswerGot struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// MCPExchange is one request of an MCP step and its answer. Failure is
// set when the server could not be started or did not answer.
type MCPExchange struct {
	SessionID string          `json:"session_id"`
	Method    string          `json:"method"`
	Tool      string          `json:"tool,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     json.RawMessage `json:"error,omitempty"`
	Failure   string          `json:"failure,omitempty"`
}

// Message is a message the fake read, decoded.
type Message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// IsRequest tells whether m is a request (it has an id and a method).
func (m Message) IsRequest() bool { return len(m.ID) > 0 && m.Method != "" }

// Decode is the message read, decoded (the zero Message for an answer
// or exchange line, or a line that was not JSON).
func (r Received) Decode() Message {
	var m Message
	_ = json.Unmarshal(r.Message, &m)
	return m
}

// ReadLog is the lines logged to path so far.
func ReadLog(t testing.TB, path string) []Received {
	t.Helper()
	return testutil.ReadJSONLines[Received](t, path, "fakeacp log")
}

// Requests is the requests (and notifications) of method the fake read,
// in order.
func Requests(t testing.TB, path, method string) []Message {
	t.Helper()
	var out []Message
	for _, r := range ReadLog(t, path) {
		if m := r.Decode(); m.Method == method {
			out = append(out, m)
		}
	}
	return out
}

// Methods is the method of every request and notification the fake read,
// in order.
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

// Answers is the client's answers to the fake's requests of method, in
// order.
func Answers(t testing.TB, path, method string) []AnswerGot {
	t.Helper()
	var out []AnswerGot
	for _, r := range ReadLog(t, path) {
		if r.Answer != nil && r.Answer.Method == method {
			out = append(out, *r.Answer)
		}
	}
	return out
}

// Replied is the fake's answers to the client's requests of method, in
// order, each with the process that gave it (Received.PID).
func Replied(t testing.TB, path, method string) []Received {
	t.Helper()
	var out []Received
	for _, r := range ReadLog(t, path) {
		if r.Reply != nil && r.Reply.Method == method {
			out = append(out, r)
		}
	}
	return out
}

// MCPExchanges is every MCP exchange of the fake's MCP steps, in order.
func MCPExchanges(t testing.TB, path string) []MCPExchange {
	t.Helper()
	var out []MCPExchange
	for _, r := range ReadLog(t, path) {
		if r.MCP != nil {
			out = append(out, *r.MCP)
		}
	}
	return out
}

// Build compiles fakeacp once per test binary and returns its path (named
// fakeacp). The package's TestMain calls testbin.Main, which removes it
// when the tests end.
func Build(t testing.TB) string {
	t.Helper()
	return testbin.Build(t, "fakeacp", "fakeacp", "koecode.ai/engine/internal/testutil/fakeacp")
}

// Write writes s to dir/fakeacp-script.json and returns its path.
func Write(t testing.TB, dir string, s Script) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "fakeacp-script.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Env is the fake agent's environment for one test: its home
// (dir/fakeacp-home, where it keeps its sessions), the message log
// (returned) and s written to dir (Write), then env, which wins over all
// of them.
func Env(t testing.TB, dir string, s Script, env ...string) (out []string, log string) {
	t.Helper()
	log = filepath.Join(dir, "fakeacp.jsonl")
	return testutil.MergeEnv([]string{
		EnvHome + "=" + filepath.Join(dir, "fakeacp-home"),
		EnvLog + "=" + log,
		EnvScript + "=" + Write(t, dir, s),
	}, env...), log
}

// Int is a pointer to v, for Answer.Exit, Step.Exit and Turn.ExitAfter.
func Int(v int) *int { return &v }
