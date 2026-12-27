// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package script is the script language of fakeclaude, the test double of the
// Claude Code CLI, and the helpers tests use to build the binary and hand it
// a script.
//
// A script is a list of steps run in order. Strings in a step may use
// {{session_id}}, {{cwd}}, {{transcript_path}}, {{prompt}}, {{key}},
// {{turn}} and {{child_pid}}; they are replaced when the step runs.
//
// When the steps run out the fake stays alive, like the CLI's REPL, until
// it is signalled (SIGTERM/SIGHUP: it fires SessionEnd and exits 0) or a
// step exits.
package script

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/testbin"
)

// EnvScript names the environment variable with the script's path.
const EnvScript = "FAKECLAUDE_SCRIPT"

// EnvRecording names the environment variable with the recording to
// replay instead of a script (package recordings): an embedded one by
// name, or a file by path.
const EnvRecording = "FAKECLAUDE_RECORDING"

// EnvReplayPace names the environment variable with a duration (Go's
// syntax: "300ms") a replay waits after what the engine follows on its
// own, beside the hooks (a transcript line, a status line, a report to
// the terminal), before it plays a line of another kind or ends. The
// engine has read it by then, so which of its sources comes first no
// longer changes from run to run. Unset, the replay does not wait.
const EnvReplayPace = "FAKECLAUDE_REPLAY_PACE"

// EnvLog names the environment variable with a file where the fake appends
// what it did, one line per action (for test failures).
const EnvLog = "FAKECLAUDE_LOG"

// EnvMCPCalls names the environment variable with a file where `claude mcp`
// appends each call it gets, one JSON line (MCPCall) per call.
const EnvMCPCalls = "FAKECLAUDE_MCP_CALLS"

// EnvMCPFail names the environment variable that makes every `claude mcp`
// call fail: its value is printed to stderr and the fake exits 1.
const EnvMCPFail = "FAKECLAUDE_MCP_FAIL"

// MCPCall is one `claude mcp` call as the fake saw it.
type MCPCall struct {
	Args []string `json:"args"`
	Dir  string   `json:"dir"`
	Home string   `json:"home"`
}

// Script is what fakeclaude runs.
type Script struct {
	// Start runs first. When empty it is the CLI's own start: raw mode, the
	// SessionStart hook (source startup, or resume with --resume) and a
	// banner; with an initial prompt on the command line, it is submitted
	// as if typed.
	Start []Step `json:"start,omitempty"`
	// Turns run for every prompt typed (after UserPromptSubmit and the
	// prompt's user line in the transcript), in order; the last one repeats.
	// With no turns, every prompt gets DefaultTurn.
	Turns [][]Step `json:"turns,omitempty"`
	// Steps run after Start, before waiting for prompts; a script made only
	// of Steps never reads prompts by itself.
	Steps []Step `json:"steps,omitempty"`
	// Clear runs during each /clear, after its SessionEnd and before its
	// SessionStart: a CLI still clearing (keys typed meanwhile wait, as in
	// the CLI).
	Clear []Step `json:"clear,omitempty"`
	// EchoInput redraws the editor on each key for draft tests.
	EchoInput bool `json:"echo_input,omitempty"`
	// EntersPasted is how many of the first Enters typed at the prompt are
	// read as part of a paste, as the CLI reads one that reaches it together
	// with the text: a line break in the input box, which submits nothing.
	EntersPasted int `json:"enters_pasted,omitempty"`
	// PrintMode is what the fake does when run with -p, as a headless plan
	// agent (nil: an init line, a result "ok" and exit 0).
	PrintMode *PrintScript `json:"print_mode,omitempty"`
	// Control is what the fake does when run with -p and --input-format
	// stream-json (the model catalog): nil answers the control protocol's
	// initialize request with DefaultModels.
	Control *ControlScript `json:"control,omitempty"`
}

// ControlScript is a run of `claude -p --input-format stream-json
// --output-format stream-json` driven by control requests on stdin: the
// fake answers each initialize request with a control_response holding
// Models, then waits for stdin to end, as the CLI waits for a message.
type ControlScript struct {
	// Models is the answer's models list as the CLI writes it
	// (value, displayName, description, resolvedModel); nil is
	// DefaultModels.
	Models []map[string]any `json:"models,omitempty"`
	// Noise is written to stdout first (a login shell's profile).
	Noise string `json:"noise,omitempty"`
	// Fail exits 1 before answering; Hang never answers.
	Fail bool `json:"fail,omitempty"`
	Hang bool `json:"hang,omitempty"`
}

// DefaultModels is the initialize answer's models when a script gives
// none: what Claude Code lists, its "default" entry first.
var DefaultModels = []map[string]any{
	{"value": "default", "displayName": "Default (recommended)", "description": "Use the default model"},
	{"value": "opus", "displayName": "Opus", "description": "Opus for complex work", "resolvedModel": "claude-opus-5-5"},
	{"value": "sonnet", "displayName": "Sonnet", "description": "Sonnet for everyday tasks", "resolvedModel": "claude-sonnet-5-5"},
	{"value": "claude-haiku-5-5", "displayName": "Haiku 5.5"},
}

// EnvArgs names the environment variable with a file where the fake, run
// with -p, writes its arguments as one JSON array line.
const EnvArgs = "FAKECLAUDE_ARGS"

// PrintScript is a headless run (`claude -p … --output-format stream-json`):
// a system/init line with the model (Model, else --model, else
// "claude-fake"), the steps, then a result line (unless NoResult) and Exit.
type PrintScript struct {
	Model string      `json:"model,omitempty"`
	Steps []PrintStep `json:"steps,omitempty"`
	// Result is the result line's text ("ok" when empty); IsError marks it
	// an error.
	Result  string `json:"result,omitempty"`
	IsError bool   `json:"is_error,omitempty"`
	// NoResult ends without a result line.
	NoResult bool `json:"no_result,omitempty"`
	// ResultFields are set on the result line over the others, as the CLI
	// writes an API error's: subtype success, terminal_reason api_error,
	// api_error_status (nil writes null).
	ResultFields map[string]any `json:"result_fields,omitempty"`
	// Usage is the result line's usage, CostUSD its total_cost_usd (absent
	// when zero), Turns its num_turns and DurationMS its duration_ms
	// (absent when zero).
	Usage      map[string]int `json:"usage,omitempty"`
	CostUSD    float64        `json:"cost_usd,omitempty"`
	Turns      int            `json:"turns,omitempty"`
	DurationMS int            `json:"duration_ms,omitempty"`
	// Stderr is written to stderr before exiting.
	Stderr string `json:"stderr,omitempty"`
	Exit   int    `json:"exit,omitempty"`
	// RejectOption is an option the CLI does not know: when its arguments
	// hold it, it writes commander's «error: unknown option '<option>'»
	// on stderr and exits 1 before anything else, as the real CLI does.
	RejectOption string `json:"reject_option,omitempty"`
	// NoInit leaves out the system/init line: with no Steps, NoResult and
	// an Exit, a CLI that exits before writing anything, for no reason
	// but its Stderr.
	NoInit bool `json:"no_init,omitempty"`
	// Cases script the plan's agents one by one: the first case whose When
	// strings all appear in the -p prompt replaces this script for the run
	// (its Model, Steps, Result… and not these Cases). With none matching,
	// the run plays this script.
	Cases []PrintCase `json:"cases,omitempty"`
}

// PrintCase is the run of the agents whose brief holds every string of
// When ("Build task #2 «", "Your block: 2 of 2"…).
type PrintCase struct {
	When   []string    `json:"when"`
	Script PrintScript `json:"script"`
}

// Pick is the script of a run whose -p prompt is prompt: the first matching
// case's, else s itself.
func (s *PrintScript) Pick(prompt string) *PrintScript {
	for i := range s.Cases {
		c := &s.Cases[i]
		match := true
		for _, w := range c.When {
			if !strings.Contains(prompt, w) {
				match = false
				break
			}
		}
		if match {
			return &c.Script
		}
	}
	return s
}

// PrintStep is one step of a headless run; one field is set.
type PrintStep struct {
	// Text is an assistant text line.
	Text string `json:"text,omitempty"`
	// Tool is an assistant tool_use line followed, unless Pending, by the
	// user tool_result line.
	Tool *PrintTool `json:"tool,omitempty"`
	// SleepMS waits.
	SleepMS int `json:"sleep_ms,omitempty"`
	// Spawn starts a child (argv) in a session of its own (setsid), so it
	// leaves the fake's group; with PIDFile its pid is written there.
	Spawn   []string `json:"spawn,omitempty"`
	PIDFile string   `json:"pid_file,omitempty"`
	// Raw writes this line to stdout as it is.
	Raw string `json:"raw,omitempty"`
	// Hang blocks forever; a script with a Hang step ignores SIGTERM
	// and SIGHUP from its start.
	Hang bool `json:"hang,omitempty"`
	// Write writes a file, as the agent's Write tool would.
	Write *PrintWrite `json:"write,omitempty"`
	// MCP talks to an MCP server of --mcp-config, as the CLI does for the
	// agent's mcp__ tools (a plan agent's finish_step).
	MCP *MCPSession `json:"mcp,omitempty"`
}

// PrintWrite is a file a headless run writes. Path and Text are expanded
// with the run's variables: {{prompt}} (-p), {{cwd}}, {{pid}} (the fake's own)
// and {{env:NAME}} for any variable of its environment.
type PrintWrite struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// PrintTool is a scripted tool call of a headless run.
type PrintTool struct {
	Name    string         `json:"name"`
	ID      string         `json:"id,omitempty"`
	Input   map[string]any `json:"input,omitempty"`
	Result  string         `json:"result,omitempty"`
	IsError bool           `json:"is_error,omitempty"`
	// Pending leaves the call without a result line.
	Pending bool `json:"pending,omitempty"`
}

// Step is one action; exactly one of its action fields is set.
type Step struct {
	// Hook POSTs (or runs the command hook of) this event, with Fields
	// added to session_id, cwd, hook_event_name and transcript_path.
	Hook   string         `json:"hook,omitempty"`
	Fields map[string]any `json:"fields,omitempty"`

	// StatusLine runs the statusLine command of --settings, as the CLI
	// refreshes its status line: these fields added to session_id and
	// cwd on its stdin; what it prints goes to the terminal.
	StatusLine map[string]any `json:"status_line,omitempty"`

	// Transcript appends this object as a line of the transcript.
	Transcript map[string]any `json:"transcript,omitempty"`
	// Say appends an assistant text line to the transcript.
	Say string `json:"say,omitempty"`
	// Print writes text to the terminal.
	Print string `json:"print,omitempty"`

	// Tool runs a whole tool call: PreToolUse, then (with Permission) a
	// PermissionRequest that waits for a key, then PostToolUse, or
	// PostToolUseFailure when refused.
	Tool *ToolCall `json:"tool,omitempty"`

	// AwaitKey reads one key ({{key}}); Cases run the steps of the key
	// read ("\u001b" is Escape), Default those of any other key.
	AwaitKey bool              `json:"await_key,omitempty"`
	Cases    map[string][]Step `json:"cases,omitempty"`
	Default  []Step            `json:"default,omitempty"`
	// PromptCases run the steps of the longest key the turn's prompt
	// starts with, Default those of any other prompt: sessions that share
	// a script tell their prompts apart.
	PromptCases map[string][]Step `json:"prompt_cases,omitempty"`
	// PromptContains are tried before PromptCases, in order: the steps of
	// the first whose strings all appear in the prompt (Koe's digests share
	// their prefix and differ in their lines).
	PromptContains []PromptCase `json:"prompt_contains,omitempty"`
	// Restore ends the turn as Claude Code does on an Escape before any
	// output: no Stop, and the turn's prompt goes back to the input box,
	// where what is typed next joins it (two Escapes in a row empty it).
	Restore bool `json:"restore,omitempty"`
	// AwaitPrompt reads a whole prompt typed (up to its Enter) and holds
	// it: the steps after it run, and the prompt is submitted once they
	// are over, as the CLI takes keys into its input box while it does
	// something else (restarting its renderer). A step after it that runs
	// once the engine typed a prompt, never before.
	AwaitPrompt bool `json:"await_prompt,omitempty"`

	// SleepMS waits.
	SleepMS int `json:"sleep_ms,omitempty"`
	// AwaitPipe reads the named pipe at this path (made by the test) until
	// its writer closes it: the turn runs, reading no key (keys typed
	// meanwhile wait for the next prompt, as in the CLI), until the test
	// lets it go on.
	AwaitPipe string `json:"await_pipe,omitempty"`
	// Spawn starts a child process (argv) in the fake's process group
	// ({{child_pid}}); with PIDFile its pid is written there.
	Spawn   []string `json:"spawn,omitempty"`
	PIDFile string   `json:"pid_file,omitempty"`
	// Exit ends the fake with this code (SessionEnd is not fired).
	Exit *int `json:"exit,omitempty"`
	// MCP talks to an MCP server of --mcp-config as the CLI does.
	MCP *MCPSession `json:"mcp,omitempty"`
}

// PromptCase is a turn's steps for the prompts that hold every string of
// When.
type PromptCase struct {
	When  []string `json:"when"`
	Steps []Step   `json:"steps"`
}

// MCPSession starts the --mcp-config server Server ("koecode" when empty)
// as the CLI does (a child of the fake, with the server's env added to its
// own) and speaks MCP over its stdio: initialize, tools/list, then one
// tools/call per Calls entry. Every exchange is appended to Out as a JSON
// line (MCPExchange). The server's stdin is closed at the end.
type MCPSession struct {
	Server string        `json:"server,omitempty"`
	Calls  []MCPToolCall `json:"calls,omitempty"`
	Out    string        `json:"out"`
}

// MCPToolCall is a tools/call; string arguments are expanded.
type MCPToolCall struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// MCPExchange is one request of an MCPSession and its answer. Failure is
// set when the server could not be started or did not answer.
type MCPExchange struct {
	SessionID string          `json:"session_id"`
	Prompt    string          `json:"prompt,omitempty"`
	Method    string          `json:"method"`
	Tool      string          `json:"tool,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     json.RawMessage `json:"error,omitempty"`
	Failure   string          `json:"failure,omitempty"`
}

// ToolCall is a scripted tool use.
type ToolCall struct {
	Name     string         `json:"name"`
	ID       string         `json:"id,omitempty"` // tool_use_id; one is made up when empty
	Input    map[string]any `json:"input,omitempty"`
	Response map[string]any `json:"response,omitempty"`
	// Permission asks before running it: keys 1 and 2 (2 then maybe
	// Enter) allow, 3 and Escape refuse. PermissionSuggestions makes
	// «always» available.
	Permission            bool  `json:"permission,omitempty"`
	PermissionSuggestions []any `json:"permission_suggestions,omitempty"`
	// Question makes it an AskUserQuestion: a key 1–9 picks an option,
	// Escape refuses. With several questions in Input («questions») it
	// takes one option per question and then, as the CLI's «Submit
	// answers» screen, «1» submits them ({{answer}} is the keys, comma
	// separated) and «2» cancels; any other key there is ignored.
	Question bool `json:"question,omitempty"`
	// After runs after the tool (allowed or refused), in the same turn.
	After []Step `json:"after,omitempty"`
}

// Hook is a hook step.
func Hook(name string, kv ...any) Step {
	s := Step{Hook: name, Fields: map[string]any{}}
	for i := 0; i+1 < len(kv); i += 2 {
		s.Fields[kv[i].(string)] = kv[i+1]
	}
	return s
}

// Say is an assistant reply step.
func Say(text string) Step { return Step{Say: text} }

// Print is a terminal output step.
func Print(text string) Step { return Step{Print: text} }

// Stop is the Stop hook step that ends a turn.
func Stop() Step { return Hook("Stop", "stop_hook_active", false) }

// AwaitPrompt is a step that holds the next prompt typed until the steps
// after it ran (Step.AwaitPrompt).
func AwaitPrompt() Step { return Step{AwaitPrompt: true} }

// Sleep is a pause step.
func Sleep(ms int) Step { return Step{SleepMS: ms} }

// Exit is a step that ends the fake.
func Exit(code int) Step { return Step{Exit: &code} }

// DefaultTurn answers a prompt with a reply and ends the turn.
func DefaultTurn() []Step {
	return []Step{Print("\r\n● ok\r\n"), Say("Received: {{prompt}}"), Stop()}
}

// Write saves the script as JSON at path.
func (s Script) Write(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// Load reads a script.
func Load(path string) (Script, error) {
	var s Script
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// Build compiles fakeclaude once per test binary and returns its path
// (named claude). The package's TestMain calls testbin.Main, which removes
// it when the tests end.
func Build(t testing.TB) string {
	t.Helper()
	return testbin.Build(t, "fakeclaude", "claude", "koecode.ai/engine/internal/testutil/fakeclaude")
}
