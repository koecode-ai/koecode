// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package scriptedmodel is the scripted model (testutil/scriptedmodel) for
// the real `codex app-server`: the Responses API, Codex's tools and its
// config. The provider's tests against the real binary run the same
// commands, edits, approvals and subagents every time, with no model
// account and no network. Codex 0.167.2 only speaks
// the Responses API to a provider.
//
// Codex is pointed at it by its config.toml (ConfigTOML): a
// model_providers entry with base_url and wire_api = "responses", and a
// model name Codex does not know (Name), so it falls back to the classic
// function tools (exec_command, write_stdin, the multi_agent_v1 namespace)
// instead of the code-mode `exec` tool of its own models.
package scriptedmodel

import (
	"fmt"
	"strings"
	"testing"

	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

// Model is the scripted model.
type Model = sm.Model

// Call is one function call of a scripted answer.
type Call = sm.Call

// Name is the model's name in Codex's config: one Codex has no metadata
// for, so it uses the classic function tools.
const Name = "scripted"

// Provider is the model_providers entry's id.
const Provider = "scripted"

// New serves the model until the test ends. It returns the base URL for
// the provider's base_url.
//
// Markers (in the last user message of the request):
//
//	[text]           a text answer in several chunks
//	[slow]           a long text answer, one chunk every 300 ms
//	[bash]           runs `touch bash.txt && echo hi` (not a known-safe
//	                 command: asks permission under `untrusted`)
//	[bash2]          runs `touch one.txt` and `touch two.txt` in one answer
//	[escalate]       runs `touch escalated.txt` asking to leave the
//	                 sandbox (sandbox_permissions: require_escalated)
//	[write]          writes hello.txt with apply_patch (a file change)
//	[task]           spawns a subagent (multi_agent_v1.spawn_agent) whose
//	                 prompt is [child]
//	[collab-task]    with the feature multi_agent_v2 (the subagents of
//	                 Codex's own models): spawns a subagent
//	                 (collaboration.spawn_agent, task child) whose prompt
//	                 is [child], then waits for it (wait_agent)
//	[child]          the subagent's text answer
//	[fail]           answers HTTP 400
//	[index]          writes index.html with apply_patch
//	[run <command>]  runs <command> (the rest of the line)
//	[escalated <command>]
//	                 runs <command> asking to leave the sandbox
//	[escalated2]     runs `touch one.txt` and `touch two.txt` in one
//	                 answer, each asking to leave the sandbox
//	[write-to <path>]
//	                 writes <path> with apply_patch (a file change)
//	[command-edit]   one after another (scriptedmodel.Steps): the `echo`
//	                 tool of the koecode-test MCP server with text "hi",
//	                 `touch koe-marker.txt`, notes.txt written with
//	                 apply_patch
//	[permissions]    asks for network access with request_permissions (the
//	                 feature request_permissions_tool)
//
// After a tool's output it answers a short text ("Done."); a request with
// no marker gets a short text.
//
// A review of Codex's auto-review reviewer (Auto's escalations, its
// "guardian") gets the JSON its output schema asks for: deny when the
// action names a URL off this machine (not 127.0.0.1 or localhost),
// allow otherwise.
func New(t testing.TB) (*Model, string) {
	return sm.New(t, sm.Responses, script)
}

var script = sm.Script{
	Default: "Scripted answer.",
	Markers: []sm.Marker{
		{Marker: GuardianRequest, Answer: guardian},
		sm.Run(Exec),
		sm.RunAs("[escalated ", Escalated),
		sm.RunAs("[write-to ", func(path string) Call {
			return Exec("apply_patch <<'EOF'\n*** Begin Patch\n*** Add File: " + path + "\n+hello\n*** End Patch\nEOF\n")
		}),
		sm.Fixed("[escalated2]", sm.Calls(Escalated("touch one.txt"), Escalated("touch two.txt"))),
		sm.Fixed("[bash2]", sm.Calls(Exec("touch one.txt"), Exec("touch two.txt"))),
		sm.Fixed("[bash]", sm.Calls(Exec("touch bash.txt && echo hi"))),
		sm.Fixed("[escalate]", sm.Calls(Call{Name: "exec_command", Args: map[string]any{
			"cmd": "touch escalated.txt", "sandbox_permissions": "require_escalated",
			"justification": "Create escalated.txt outside the sandbox?",
		}})),
		sm.Fixed("[write]", sm.Calls(Exec("apply_patch <<'EOF'\n*** Begin Patch\n*** Add File: hello.txt\n+hello\n*** End Patch\nEOF\n"))),
		sm.Fixed("[index]", sm.Calls(Exec("apply_patch <<'EOF'\n*** Begin Patch\n*** Add File: index.html\n+<h1>KoeCode</h1>\n*** End Patch\nEOF\n"))),
		sm.Steps("[command-edit]",
			sm.Calls(Call{Namespace: "mcp__koecode_test", Name: "echo", Args: map[string]any{"text": "hi"}}),
			sm.Calls(Exec("touch koe-marker.txt")),
			sm.Calls(Exec("apply_patch <<'EOF'\n*** Begin Patch\n*** Add File: notes.txt\n+hello\n*** End Patch\nEOF\n")),
		),
		sm.Fixed("[permissions]", sm.Calls(Call{Name: "request_permissions", Args: map[string]any{
			"reason": "The prompt asks for network access.", "permissions": map[string]any{"network": map[string]any{"enabled": true}},
		}})),
		sm.Steps("[collab-task]",
			sm.Calls(Call{Namespace: "collaboration", Name: "spawn_agent", Args: map[string]any{"task_name": "child", "fork_turns": "none", "message": "[child] Say hi and stop."}}),
			sm.Calls(Call{Namespace: "collaboration", Name: "wait_agent", Args: map[string]any{"timeout_ms": 10000}}),
		),
		sm.Fixed("[task]", sm.Calls(Call{Namespace: "multi_agent_v1", Name: "spawn_agent", Args: map[string]any{
			"message": "[child] Say hi and stop.",
		}})),
	},
}

// GuardianRequest opens the action a review of Codex's auto-review
// reviewer assesses (Codex 0.167.2).
const GuardianRequest = ">>> APPROVAL REQUEST START"

// guardian answers a review: deny an action that reaches a URL off this
// machine.
func guardian(prompt string) sm.Answer {
	action := prompt[strings.Index(prompt, GuardianRequest):]
	for _, part := range strings.Split(action, "://")[1:] {
		if !strings.HasPrefix(part, "127.0.0.1") && !strings.HasPrefix(part, "localhost") {
			return sm.Text(`{"risk_level":"high","user_authorization":"unknown","outcome":"deny","rationale":"It leaves this machine."}`)
		}
	}
	return sm.Text(`{"risk_level":"low","user_authorization":"unknown","outcome":"allow","rationale":"Only this machine."}`)
}

// Exec is an exec_command call of cmd.
func Exec(cmd string) Call {
	return Call{Name: "exec_command", Args: map[string]any{"cmd": cmd}}
}

// Escalated is an exec_command call of cmd that asks to leave the sandbox
// (sandbox_permissions: require_escalated).
func Escalated(cmd string) Call {
	return Call{Name: "exec_command", Args: map[string]any{
		"cmd": cmd, "sandbox_permissions": "require_escalated", "justification": "Run " + cmd + " outside the sandbox?",
	}}
}

// ConfigTOML is a CODEX_HOME config.toml that makes the scripted model at
// baseURL the default model, with nothing else of a user's configuration.
func ConfigTOML(baseURL string) string {
	return fmt.Sprintf(`model = %q
model_provider = %q

[model_providers.%s]
name = "Scripted"
base_url = %q
wire_api = "responses"
request_max_retries = 0
stream_max_retries = 0
`, Name, Provider, Provider, baseURL)
}
